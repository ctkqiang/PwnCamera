// Package lanscan 是移动端使用的结构化局域网扫描器。
//
// 它复用 CLI 的协议实现（ONVIF / RTSP / HTTP 指纹、mDNS / SSDP / miIO、
// ARP 邻居发现），但输出 []Service / []Host 这样的结构化结果，而不是
// 终端文本，方便 Fyne 移动应用直接渲染。
//
// 扫描范围刻意限制在本机 Wi-Fi 直连网段（最多 /22）：手机不适合扫描 /16，
// 也不应该在移动网络下产生跨网段流量。
package lanscan

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ctkqiang/pwncamera/internal/network/camproto"
	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/network/discovery"
	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
	"github.com/ctkqiang/pwncamera/internal/network/onvif"
	"github.com/ctkqiang/pwncamera/internal/network/rtsp"
	"github.com/ctkqiang/pwncamera/internal/storage"
)

const (
	// StageNeighbor / StageScan / StageFingerprint / StageBroadcast 是
	// 进度回调的阶段标识，UI 层负责翻译成用户语言。
	StageNeighbor    = "neighbor"
	StageScan        = "scan"
	StageFingerprint = "fingerprint"
	StageBroadcast   = "broadcast"
	StageDone        = "done"
)

// DefaultPorts 是手机端扫描的端口：覆盖常见摄像头 HTTP、RTSP、WebRTC 网关、
// 手机摄像头 App 与雄迈 / 大华私有端口。数量刻意小于 --deep，保证手机
// 上单次扫描在可接受时间内完成。
var DefaultPorts = []int{
	80, 81, 88, 443,
	554, 8554,
	1984, 4747,
	8000, 8001,
	8080, 8081, 8088,
	8443,
	8888, 8889, 8899, 9000, 9997,
	34567, 37777,
}

// Options 控制一次局域网扫描。
type Options struct {
	// Timeout 是单次 TCP / HTTP 探测超时；0 使用 450ms。
	Timeout time.Duration
	// BroadcastTimeout 是 WS-Discovery / mDNS / SSDP / miIO 监听窗口；
	// 0 使用 2 秒。
	BroadcastTimeout time.Duration
	// Ports 为空时使用 DefaultPorts。
	Ports []int
	// OnProgress 可为空；可能从多个 goroutine 调用，UI 必须自行切回主线程。
	OnProgress func(Progress)
}

// Progress 是一次进度事件。
type Progress struct {
	Stage string
	Done  int
	Total int
}

// Service 是一台设备上的一个服务。
type Service struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Protocol string   `json:"protocol"`
	Scheme   string   `json:"scheme,omitempty"`
	App      string   `json:"app,omitempty"`
	Title    string   `json:"title,omitempty"`
	Server   string   `json:"server,omitempty"`
	Auth     string   `json:"auth,omitempty"`
	Vendor   string   `json:"vendor,omitempty"`
	Kinds    []string `json:"kinds,omitempty"`
	Media    []string `json:"media,omitempty"`
	Evidence []string `json:"evidence,omitempty"`
	// Phone 表示该服务来自手机端摄像头应用（IP Webcam / DroidCam 等）。
	Phone bool `json:"phone,omitempty"`
}

// Host 是局域网设备清单里的一台主机。
type Host struct {
	Host     string   `json:"host"`
	MAC      string   `json:"mac,omitempty"`
	Vendor   string   `json:"vendor,omitempty"`
	Ports    []int    `json:"ports,omitempty"`
	Services []string `json:"services,omitempty"`
}

// Result 是一次扫描的完整结果。
type Result struct {
	Interface     string    `json:"interface"`
	Subnet        string    `json:"subnet"`
	LocalIP       string    `json:"local_ip"`
	Candidates    int       `json:"candidates"`
	Scanned       int       `json:"scanned"`
	Live          int       `json:"live"`
	Services      []Service `json:"services"`
	Hosts         []Host    `json:"hosts"`
	BroadcastErr  []string  `json:"broadcast_errors,omitempty"`
	Started       time.Time `json:"started"`
	Finished      time.Time `json:"finished"`
	ElapsedMillis int64     `json:"elapsed_ms"`
}

// LocalNetwork 返回当前移动设备可扫描的接口与网段，不产生扫描流量。
func LocalNetwork() (interfaceName, subnet, localIP string, err error) {
	selection := common.GetLANInterface()
	if selection.IPv4 == "" {
		return "", "", "", errors.New("未找到可用的 Wi-Fi / 局域网地址，请先连接 Wi-Fi")
	}

	subnet = scanSubnet(selection)
	if subnet == "" {
		return "", "", "", errors.New("无法确定局域网网段")
	}

	return selection.Name, subnet, selection.IPv4, nil
}

// scanSubnet 根据接口掩码选择实际扫描网段。
//
// 手机端只扫本机 /24：即使 Wi-Fi 掩码是 /16 或 /22，逐台 × 21 端口的
// TCP 扫描在手机上也会变成几分钟。需要更大范围时用桌面版 hunt --wide。
func scanSubnet(selection common.InterfaceSelection) string {
	subnet := common.FormatInterfaceSubnet(selection)
	if subnet == "" {
		return common.Network24(selection.IPv4)
	}

	prefix := common.SubnetPrefixLen(subnet)
	if prefix < 24 {
		return common.Network24(selection.IPv4)
	}

	return subnet
}

// Scan 扫描本机 Wi-Fi 网段。返回的 Result 在 ctx 取消时可能包含部分结果。
func Scan(ctx context.Context, options Options) (*Result, error) {
	if options.Timeout <= 0 {
		options.Timeout = 450 * time.Millisecond
	}

	if options.BroadcastTimeout <= 0 {
		options.BroadcastTimeout = 2 * time.Second
	}

	ports := options.Ports
	if len(ports) == 0 {
		ports = DefaultPorts
	}

	selection := common.GetLANInterface()
	if selection.IPv4 == "" {
		return nil, errors.New("未找到 Wi-Fi 局域网地址")
	}

	subnet := scanSubnet(selection)
	hosts, label, err := common.IPv4SubnetHosts(subnet, 1024)
	if err != nil {
		return nil, err
	}

	result := &Result{
		Interface:  selection.Name,
		Subnet:     label,
		LocalIP:    selection.IPv4,
		Candidates: len(hosts),
		Started:    time.Now(),
		Services:   []Service{},
		Hosts:      []Host{},
	}

	notify(options, Progress{Stage: StageNeighbor, Done: 0, Total: len(hosts)})

	scanHosts := hosts
	live, neighbors, neighborErr := discovery.SweepNeighbors(ctx, hosts, discovery.NeighborSweepOptions{
		InterfaceIP: selection.IPv4,
		PollTimeout: 700 * time.Millisecond,
	})
	if neighborErr == nil && len(live) > 0 {
		scanHosts = live
		result.Live = len(live)
	}

	if ctx.Err() != nil {
		result.finish()
		return result, ctx.Err()
	}

	// 广播发现与 TCP 扫描并行：手机上多等三个 3 秒窗口是不可接受的。
	broadcastChannel := make(chan broadcastResult, 4)
	broadcastCount := 0

	startBroadcast := func(runner func() ([]Service, error)) {
		broadcastCount++
		go func() {
			services, runErr := runner()
			broadcastChannel <- broadcastResult{services: services, err: runErr}
		}()
	}

	startBroadcast(func() ([]Service, error) {
		devices, discoverErr := onvif.Discover(ctx, selection.IPv4, options.BroadcastTimeout)
		services := make([]Service, 0, len(devices))

		for _, device := range devices {
			service := Service{
				Host:     device.Host,
				Port:     device.Port,
				Protocol: "onvif",
				Kinds:    []string{httpcam.KindONVIF},
				App:      "ONVIF 设备",
				Evidence: []string{"WS-Discovery ProbeMatches"},
			}

			scope := onvif.ParseScopes(device.Scopes)
			if scope.Manufacturer != "" {
				service.Vendor = scope.Manufacturer
			}

			if scope.Name != "" {
				service.Title = scope.Name
			}

			if len(device.XAddrs) > 0 {
				service.Evidence = append(service.Evidence, device.XAddrs[0])
			}

			services = append(services, service)
		}

		return services, discoverErr
	})

	startBroadcast(func() ([]Service, error) {
		found, discoverErr := discovery.DiscoverMDNS(ctx, selection.IPv4, options.BroadcastTimeout)
		return discoveryServices(found), discoverErr
	})

	startBroadcast(func() ([]Service, error) {
		found, discoverErr := discovery.DiscoverSSDP(ctx, selection.IPv4, options.BroadcastTimeout)
		return discoveryServices(found), discoverErr
	})

	startBroadcast(func() ([]Service, error) {
		broadcasts := make([]string, 0, 2)
		if address := common.SubnetBroadcast(selection.IPv4, selection.PrefixLen); address != "" {
			broadcasts = append(broadcasts, net.JoinHostPort(address, fmt.Sprintf("%d", discovery.MiIODefaultPort)))
		}

		broadcasts = append(broadcasts, net.JoinHostPort("255.255.255.255", fmt.Sprintf("%d", discovery.MiIODefaultPort)))

		found, discoverErr := discovery.DiscoverMiIO(ctx, discovery.MiIODiscoveryOptions{
			InterfaceIP: selection.IPv4,
			Broadcasts:  broadcasts,
			Hosts:       hosts,
			Timeout:     options.BroadcastTimeout,
		})

		services := make([]Service, 0, len(found))
		for _, item := range found {
			services = append(services, Service{
				Host:     item.Host,
				Port:     item.Port,
				Protocol: "miio",
				Kinds:    []string{"miio"},
				App:      item.App,
				Vendor:   "Xiaomi",
				Phone:    true,
				Evidence: append([]string(nil), item.Evidence...),
			})
		}

		return services, discoverErr
	})

	notify(options, Progress{Stage: StageScan, Done: 0, Total: len(scanHosts)})

	openPorts := scanPorts(ctx, scanHosts, ports, options, func(done int) {
		notify(options, Progress{Stage: StageScan, Done: done, Total: len(scanHosts)})
	})

	totalPairs := 0
	for _, found := range openPorts {
		totalPairs += len(found)
	}

	notify(options, Progress{Stage: StageFingerprint, Done: 0, Total: totalPairs})

	services := fingerprintPorts(ctx, openPorts, options.Timeout, func(done int) {
		notify(options, Progress{Stage: StageFingerprint, Done: done, Total: totalPairs})
	})

	// 收集并行广播结果。
	for index := 0; index < broadcastCount; index++ {
		broadcast := <-broadcastChannel
		if broadcast.err != nil {
			if ctx.Err() == nil {
				result.BroadcastErr = append(result.BroadcastErr, broadcast.err.Error())
			}

			continue
		}

		services = append(services, broadcast.services...)
	}

	services = mergeServices(services)
	result.Services = services
	result.Scanned = len(scanHosts)
	result.Hosts = buildHosts(neighbors, openPorts, services)
	result.finish()

	notify(options, Progress{Stage: StageDone, Done: 1, Total: 1})

	if ctx.Err() != nil {
		return result, ctx.Err()
	}

	return result, nil
}

// broadcastResult 是并行广播发现的一路结果。
type broadcastResult struct {
	services []Service
	err      error
}

// scanPorts 以固定并发扫描 host × port，返回有开放端口的主机。
func scanPorts(
	ctx context.Context,
	hosts []string,
	ports []int,
	options Options,
	onHostDone func(int),
) map[string][]int {
	openPorts := make(map[string][]int, len(hosts))
	if len(hosts) == 0 || len(ports) == 0 {
		return openPorts
	}

	type pair struct {
		host string
		port int
	}

	tasks := make(chan pair)
	openByHost := make(map[string][]int, len(hosts))
	remaining := make(map[string]int, len(hosts))

	for _, host := range hosts {
		remaining[host] = len(ports)
	}

	workers := 96
	if workers > len(hosts)*len(ports) {
		workers = len(hosts) * len(ports)
	}

	var (
		waitGroup     sync.WaitGroup
		stateLock     sync.Mutex
		completedHost int
	)

	waitGroup.Add(workers)

	for worker := 0; worker < workers; worker++ {
		go func() {
			defer waitGroup.Done()

			for task := range tasks {
				if ctx.Err() != nil {
					return
				}

				if common.IsTCPPortOpen(task.host, task.port, options.Timeout) {
					stateLock.Lock()
					openByHost[task.host] = append(openByHost[task.host], task.port)
					stateLock.Unlock()
				}

				stateLock.Lock()
				remaining[task.host]--

				if remaining[task.host] == 0 {
					completedHost++
					if onHostDone != nil {
						onHostDone(completedHost)
					}
				}

				stateLock.Unlock()
			}
		}()
	}

feed:
	for _, host := range hosts {
		for _, port := range ports {
			select {
			case <-ctx.Done():
				break feed
			case tasks <- pair{host: host, port: port}:
			}
		}
	}

	close(tasks)
	waitGroup.Wait()

	stateLock.Lock()
	defer stateLock.Unlock()

	for host, found := range openByHost {
		sort.Ints(found)
		openPorts[host] = found
	}

	return openPorts
}

// fingerprintPorts 对开放端口做协议确认，返回结构化服务。
func fingerprintPorts(
	ctx context.Context,
	openPorts map[string][]int,
	timeout time.Duration,
	onDone func(int),
) []Service {
	type pair struct {
		host string
		port int
	}

	pairs := make([]pair, 0, len(openPorts))
	for host, ports := range openPorts {
		for _, port := range ports {
			pairs = append(pairs, pair{host: host, port: port})
		}
	}

	sort.Slice(pairs, func(left, right int) bool {
		if pairs[left].host != pairs[right].host {
			return hostLess(pairs[left].host, pairs[right].host)
		}

		return pairs[left].port < pairs[right].port
	})

	services := make([]Service, 0, len(pairs))
	results := make(chan *Service, len(pairs))

	workers := 16
	if workers > len(pairs) {
		workers = len(pairs)
	}

	tasks := make(chan pair)
	var waitGroup sync.WaitGroup

	waitGroup.Add(workers)

	for worker := 0; worker < workers; worker++ {
		go func() {
			defer waitGroup.Done()

			for task := range tasks {
				if ctx.Err() != nil {
					return
				}

				if service := fingerprintPort(ctx, task.host, task.port, timeout); service != nil {
					results <- service
				}
			}
		}()
	}

	go func() {
		for _, item := range pairs {
			select {
			case <-ctx.Done():
				close(tasks)
				return
			case tasks <- item:
			}
		}

		close(tasks)
	}()

	waitGroup.Wait()
	close(results)

	done := 0
	for service := range results {
		services = append(services, *service)
		done++

		if onDone != nil {
			onDone(done)
		}
	}

	return services
}

// fingerprintPort 复用 CLI 的协议探针识别一个 host:port。
func fingerprintPort(ctx context.Context, host string, port int, timeout time.Duration) *Service {
	service := &Service{Host: host, Port: port}

	// DroidCam 的端口本身就是特征，自定义协议不尝试 HTTP。
	if port == 4747 {
		service.Protocol = "tcp"
		service.Kinds = []string{"droidcam"}
		service.App = "DroidCam（手机摄像头应用）"
		service.Phone = true
		service.Evidence = []string{"TCP 4747 开放（DroidCam 默认端口）"}

		return service
	}

	if camproto.IsXMEyePort(port) {
		if result := camproto.ProbeXMEye(ctx, host, port, timeout); result != nil {
			service.Protocol = result.Protocol
			service.Kinds = []string{result.Kind}
			service.App = result.App
			service.Vendor = result.Vendor
			service.Evidence = append(service.Evidence, result.Evidence...)

			if result.AuthRequired {
				service.Auth = "dvrip"
			}

			return service
		}
	}

	if camproto.IsDahuaPort(port) {
		if result := camproto.ProbeDahua(ctx, host, port, timeout); result != nil {
			service.Protocol = result.Protocol
			service.Kinds = []string{result.Kind}
			service.App = result.App
			service.Vendor = result.Vendor
			service.Evidence = append(service.Evidence, result.Evidence...)

			if result.AuthRequired {
				service.Auth = "dhip"
			}

			return service
		}
	}

	if httpcam.IsRTSPPortHint(port) && rtsp.IsPort(ctx, host, port, timeout) {
		service.Protocol = "rtsp"
		service.Kinds = []string{"rtsp"}
		service.App = "RTSP 摄像头"
		service.Evidence = []string{"OPTIONS 返回 RTSP/1.0"}

		if banner, err := rtsp.DetectBanner(ctx, host, port, timeout); err == nil && banner != "" {
			service.Server = banner
			service.Evidence = append(service.Evidence, "RTSP Server: "+banner)
		}

		return service
	}

	probe := httpcam.ProbePort(ctx, host, port, httpcam.Options{Timeout: timeout})
	if probe == nil || (!probe.Camera() && probe.Auth == "") {
		return nil
	}

	service.Scheme = probe.Scheme
	service.App = probe.App
	service.Title = probe.Title
	service.Server = probe.Server
	service.Auth = probe.Auth
	service.Kinds = append(service.Kinds, probe.Kinds...)
	service.Media = append(service.Media, probe.Media...)
	service.Evidence = append(service.Evidence, probe.Evidence...)
	service.Protocol = "http"

	for _, kind := range probe.Kinds {
		if kind == httpcam.KindONVIF {
			service.Protocol = "onvif"
		}
	}

	service.Phone = isPhoneCamera(service.App + " " + service.Title)

	return service
}

// discoveryServices 把 discovery.Service 转成移动端 Service。
func discoveryServices(found []discovery.Service) []Service {
	services := make([]Service, 0, len(found))

	for _, item := range found {
		service := Service{
			Host:     item.Host,
			Port:     item.Port,
			Protocol: item.Protocol,
			App:      item.App,
			Title:    item.Instance,
			Server:   item.Server,
			Vendor:   item.Manufacturer,
			Kinds:    []string{item.Source},
			Evidence: append([]string(nil), item.Evidence...),
			Phone:    isPhoneCamera(item.App + " " + item.Instance),
		}

		switch item.Protocol {
		case "rtsp":
			service.Kinds = append(service.Kinds, "rtsp")
		case "onvif":
			service.Kinds = append(service.Kinds, httpcam.KindONVIF)
			service.Protocol = "onvif"
		}

		services = append(services, service)
	}

	return services
}

// mergeServices 按 host|port 合并重复结果并排序。
func mergeServices(services []Service) []Service {
	index := make(map[string]int, len(services))
	merged := make([]Service, 0, len(services))

	for _, service := range services {
		key := fmt.Sprintf("%s|%d", service.Host, service.Port)

		if position, exists := index[key]; exists {
			existing := &merged[position]
			existing.Kinds = appendUnique(existing.Kinds, service.Kinds...)
			existing.Media = appendUnique(existing.Media, service.Media...)
			existing.Evidence = appendUnique(existing.Evidence, service.Evidence...)
			existing.Phone = existing.Phone || service.Phone

			if existing.App == "" {
				existing.App = service.App
			}

			if existing.Title == "" {
				existing.Title = service.Title
			}

			if existing.Server == "" {
				existing.Server = service.Server
			}

			if existing.Auth == "" {
				existing.Auth = service.Auth
			}

			if existing.Vendor == "" {
				existing.Vendor = service.Vendor
			}

			continue
		}

		index[key] = len(merged)
		merged = append(merged, service)
	}

	sort.Slice(merged, func(left, right int) bool {
		if merged[left].Host != merged[right].Host {
			return hostLess(merged[left].Host, merged[right].Host)
		}

		return merged[left].Port < merged[right].Port
	})

	return merged
}

// buildHosts 合并邻居表、开放端口与服务，生成设备清单。
func buildHosts(neighbors []discovery.Neighbor, openPorts map[string][]int, services []Service) []Host {
	index := make(map[string]*Host, len(neighbors)+len(openPorts))

	ensure := func(host string) *Host {
		if existing, ok := index[host]; ok {
			return existing
		}

		created := &Host{Host: host}
		index[host] = created

		return created
	}

	for _, neighbor := range neighbors {
		if !neighbor.Complete || neighbor.MAC == "" {
			continue
		}

		entry := ensure(neighbor.IP)
		entry.MAC = neighbor.MAC

		if oui, ok := storage.LookupOUI(neighbor.MAC); ok {
			entry.Vendor = oui.Display
			if entry.Vendor == "" {
				entry.Vendor = oui.Vendor
			}
		}
	}

	for host, ports := range openPorts {
		entry := ensure(host)
		entry.Ports = appendUniqueInts(entry.Ports, ports...)
	}

	for _, service := range services {
		entry := ensure(service.Host)

		if entry.Vendor == "" && service.Vendor != "" {
			entry.Vendor = service.Vendor
		}

		if service.Port > 0 {
			entry.Ports = appendUniqueInts(entry.Ports, service.Port)
		}

		label := service.App
		if label == "" {
			label = service.Protocol
		}

		if label != "" {
			entry.Services = appendUnique(entry.Services, label)
		}
	}

	hosts := make([]Host, 0, len(index))

	for _, host := range index {
		sort.Ints(host.Ports)
		sort.Strings(host.Services)
		hosts = append(hosts, *host)
	}

	sort.Slice(hosts, func(left, right int) bool {
		return hostLess(hosts[left].Host, hosts[right].Host)
	})

	return hosts
}

// isPhoneCamera 判断应用名/标题是否来自手机端摄像头应用。
func isPhoneCamera(value string) bool {
	lowered := strings.ToLower(value)

	for _, marker := range []string{
		"ip webcam", "droidcam", "iriun", "epoccam", "reincubate",
		"camo studio", "camerafi", "usb camera", "手机摄像头",
	} {
		if strings.Contains(lowered, marker) {
			return true
		}
	}

	return false
}

// hostLess 按 IPv4 / IPv6 / 主机名字节序排序，避免 10 排在 9 前面。
func hostLess(left, right string) bool {
	leftIP := net.ParseIP(left)
	rightIP := net.ParseIP(right)

	if leftIP != nil && rightIP != nil {
		left4, right4 := leftIP.To4(), rightIP.To4()

		if left4 != nil && right4 != nil {
			return bytesCompare(left4, right4) < 0
		}

		return bytesCompare(leftIP.To16(), rightIP.To16()) < 0
	}

	if leftIP != nil {
		return true
	}

	if rightIP != nil {
		return false
	}

	return left < right
}

func bytesCompare(left, right []byte) int {
	for index := 0; index < len(left) && index < len(right); index++ {
		if left[index] != right[index] {
			if left[index] < right[index] {
				return -1
			}

			return 1
		}
	}

	switch {
	case len(left) < len(right):
		return -1
	case len(left) > len(right):
		return 1
	}

	return 0
}

// appendUnique 追加去重后的字符串。
func appendUnique(existing []string, extra ...string) []string {
	for _, value := range extra {
		if value == "" {
			continue
		}

		found := false
		for _, current := range existing {
			if current == value {
				found = true
				break
			}
		}

		if !found {
			existing = append(existing, value)
		}
	}

	return existing
}

// appendUniqueInts 追加去重后的整数。
func appendUniqueInts(existing []int, extra ...int) []int {
	for _, value := range extra {
		if value <= 0 {
			continue
		}

		found := false
		for _, current := range existing {
			if current == value {
				found = true
				break
			}
		}

		if !found {
			existing = append(existing, value)
		}
	}

	return existing
}

// finish 收尾统计。
func (result *Result) finish() {
	result.Finished = time.Now()
	result.ElapsedMillis = result.Finished.Sub(result.Started).Milliseconds()
}

// notify 安全地调用进度回调。
func notify(options Options, progress Progress) {
	if options.OnProgress != nil {
		options.OnProgress(progress)
	}
}
