// locate.go 实现 `pwncamera locate`：边走边看的 Wi-Fi 信号冷热定位表。
//
// 场景：hunt 告诉你「摄像头在 192.168.1.42」，但 IP 不会告诉你它在哪面
// 墙里。locate 反过来只读系统自带的 Wi-Fi 扫描结果（不向任何设备发包），
// 把附近接入点按信号强度排开，重点标出「像摄像头」的 SSID / MAC 前缀，
// 并用 ▲ 变热 / ▼ 变冷 提示你正在走近还是走远——拿着笔记本走一圈，
// 信号最强的位置就是设备所在的位置。
//
// 判定「像摄像头」的两条独立线索（best-effort，都可能被绕过）：
//   - SSID 形如 HDWIFICAM / IPCAM / wifi_cam：廉价摄像头配网时广播的
//     默认名，用户改名即失效；
//   - BSSID 的 OUI 命中离线摄像头厂商表：改不了 MAC 前缀，但随机化
//     MAC 会隐藏厂商，此时只剩 SSID 线索。
//
// 平台差异（三条读取路径都来自同类工具 camwho 的现场实践）：
//   - macOS  system_profiler SPAirPortDataType：只有 SSID 与 dBm，
//     拿不到 BSSID；且未开定位权限时 SSID 被系统写成 <redacted>；
//   - Linux  nmcli -t -f SSID,BSSID,SIGNAL：三元组齐全，BSSID 可查 OUI；
//   - Windows netsh wlan show networks mode=bssid：BSSID 用连字符分隔。
package functions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const (
	// locateDefaultInterval 是默认读数间隔：再密的话系统扫描还没跑完
	// 上一轮，读到的仍是缓存值，冷热提示会失真。
	locateDefaultInterval = 2 * time.Second
	// locateMinInterval / locateMaxInterval 是间隔的合法区间。
	locateMinInterval = 500 * time.Millisecond
	locateMaxInterval = 60 * time.Second
	// locateTrendThreshold 是「变热 / 变冷」的判定阈值（百分点）：
	// RSSI 本身有 ±3 的抖动，低于该阈值的变化不值得打扰用户。
	locateTrendThreshold = 3
	// LocateBarWidth 是信号条长度（ASCII 字符，避免 CJK 终端里块字符
	// 的宽度差异把行推歪）。
	LocateBarWidth = 24
	// locateTopNetworks 是默认展示上限；--all 时放宽到 locateAllNetworks。
	locateTopNetworks = 8
	locateAllNetworks = 20
	// locateTimeFormat 是读数时间戳：表盘上每 2 秒一跳，日期没有意义。
	locateTimeFormat = "15:04:05"
	// locateMaxSummaryRows 是收尾峰值表的行数上限。
	locateMaxSummaryRows = 8
)

// errLocateUnavailable 表示当前环境拿不到 Wi-Fi 扫描能力（平台不支持
// 或系统命令缺失）。这是硬错误：继续循环只会每 2 秒重复同一条报错。
var errLocateUnavailable = errors.New("Wi-Fi 信号读取不可用")

// locateCameraSSID 是廉价摄像头配网时广播的默认 SSID 特征。
// 与 camwho 同一正则：只是 best-effort，任何设备都能改名。
var locateCameraSSID = regexp.MustCompile(`(?i)(\bipc\b|ipcam|hdwificam|wifi[_-]?cam|\bcam\b|camera|spycam|\bmv\d|\bmini\b|\bdv[_-]?\d|\bwifi_?\d{3,}|\bp2p)`)

// locateProfilerSSID 匹配 macOS system_profiler 输出里的 SSID 块头：
// 12 空格缩进、以冒号结尾的行（更深缩进的键值行如 "PHY Mode:" 不会
// 被误判——\s{12} 是定数重复，第 13 个字符必须是非空白）。
var locateProfilerSSID = regexp.MustCompile(`^\s{12}(\S.*):\s*$`)

// locateProfilerSignal 匹配信号行，取第一个 dBm 数值。
var locateProfilerSignal = regexp.MustCompile(`Signal / Noise:\s*(-?\d+)\s*dBm`)

var (
	// locateNetshSSID 匹配 "SSID 1 : 名称"（BSSID 行以 B 开头，不会误配）。
	locateNetshSSID = regexp.MustCompile(`(?i)^SSID\s+\d+\s*:\s*(.*)$`)
	// locateNetshBSSID 匹配 "BSSID 1 : aa-bb-cc-dd-ee-ff"。
	locateNetshBSSID = regexp.MustCompile(`(?i)^BSSID\s+\d+\s*:\s*(.+)$`)
	// locateNetshSignal 命名标签：英文 / 西语 / 土语 / 简中 netsh 都覆盖。
	locateNetshSignal = regexp.MustCompile(`(?i)^(?:signal|signalqualit\w*|señal|sinyal|信号)\s*:\s*(\d+)\s*%`)
	// locateNetshPercent 是兜底：netsh 输出里带百分比的行几乎只有信号。
	locateNetshPercent = regexp.MustCompile(`(\d+)\s*%$`)
)

// LocateOptions 是 locate 子命令的运行参数。
type LocateOptions struct {
	// Focus 是 --ssid：只跟踪一个网络（名称子串或 BSSID）。
	Focus string
	// Interval 是读数间隔。
	Interval time.Duration
	// Once 只读一次就退出；All 列出全部网络；JSON 走机器可读输出。
	Once    bool
	All     bool
	JSON    bool
	Verbose bool
}

// WifiNetwork 是一个附近 Wi-Fi 接入点的一次读数。
//
// Vendor / Camera / Trend 是展示层加工出来的字段（见 BuildLocateReading），
// 解析函数只负责填 SSID / BSSID / Signal，保证三个平台的解析结果可直接对比。
type WifiNetwork struct {
	SSID   string `json:"ssid"`
	BSSID  string `json:"bssid,omitempty"`
	Signal int    `json:"signal"` // 0-100；macOS 由 dBm 换算
	Vendor string `json:"vendor,omitempty"`
	Camera bool   `json:"camera_like"`
	Trend  string `json:"trend,omitempty"` // warmer / colder / same
}

// LocateReading 是一轮读数的完整快照：--json 每行输出一个。
type LocateReading struct {
	Time       string        `json:"time"`
	Total      int           `json:"total"`
	CameraLike int           `json:"camera_like"`
	Networks   []WifiNetwork `json:"networks"`
}

// LocatePeak 是某个网络在整趟走动里出现过的最强信号。
//
// Camera 标出「像摄像头」的那些：收尾时先给它们，--all 才会把普通网络
// 也记进来看全程最强的信号。
type LocatePeak struct {
	SSID   string
	BSSID  string
	Vendor string
	Signal int
	At     time.Time
	Camera bool

	// Label 是表里显示的名字：SSID 被藏起来时补上序号，否则收尾表会是
	// 一列一模一样的 <redacted>，没法对应回实时表里的某一行。
	Label string

	// Index 是网络在原始扫描结果里的位置，用于同强度时的稳定排序。
	Index int
}

// Locate 是 locate 子命令的实现。
func Locate(arguments []string) error {
	options, done, err := ParseLocateOptions(arguments)
	if err != nil {
		return err
	}

	// 帮助已打印：直接返回，避免 `locate --help` 真的开始扫 Wi-Fi。
	if done {
		return nil
	}

	ctx, cancel := InterruptContext()
	defer cancel()

	target := "附近 Wi-Fi"
	if options.Focus != "" {
		target = options.Focus
	}

	started := time.Now()
	runError := runLocate(ctx, options)

	if runError != nil {
		RecordCommandAudit("locate", "wifi-signal", target, false, started, runError, "")
		return runError
	}

	if ctx.Err() != nil {
		RecordCommandAudit("locate", "wifi-signal", target, false, started, utilities.ErrInterrupted, "")
		return utilities.ErrInterrupted
	}

	RecordCommandAudit("locate", "wifi-signal", target, false, started, nil, "")

	return nil
}

// ParseLocateOptions 解析参数。
func ParseLocateOptions(arguments []string) (LocateOptions, bool, error) {
	options := LocateOptions{Interval: locateDefaultInterval}

	flagSet := NewFlagSet("locate")

	focus := flagSet.String("ssid", "", "只跟踪一个网络（名称子串或 BSSID）")
	interval := flagSet.Float64("interval", locateDefaultInterval.Seconds(), "读数间隔（秒）")
	once := flagSet.Bool("once", false, "只读一次就退出（没有 --ssid 时默认列出全部网络）")
	all := flagSet.Bool("all", false, "列出全部附近网络，而不只列像摄像头的")
	jsonOutput := flagSet.Bool("json", false, "以 JSON 输出（每次读数一行）")

	verbose := flagSet.Bool("verbose", false, "输出判定依据")
	flagSet.BoolVar(verbose, "v", false, "输出判定依据（简写）")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"--ssid": true, "--interval": true,
	})

	done, err := ParseFlagSet(flagSet, flags, locateUsage)
	if done {
		return options, true, err
	}

	if err != nil {
		return options, true, err
	}

	if len(positional) > 0 {
		return options, false, fmt.Errorf("locate 不接受位置参数（收到 %d 个：%s）；要跟踪某个网络用 --ssid",
			len(positional), strings.Join(positional, " "))
	}

	if *interval < locateMinInterval.Seconds() || *interval > locateMaxInterval.Seconds() {
		return options, false, fmt.Errorf("--interval 必须在 %g 到 %g 秒之间",
			locateMinInterval.Seconds(), locateMaxInterval.Seconds())
	}

	options.Focus = strings.TrimSpace(*focus)
	options.Interval = time.Duration(*interval * float64(time.Second))
	options.Once = *once
	options.All = *all
	options.JSON = *jsonOutput
	options.Verbose = *verbose

	utilities.SetVerbose(options.Verbose)

	return options, false, nil
}

// runLocate 是定位主流程：读数 → 判定 → 展示 → 收尾峰值。
func runLocate(ctx context.Context, options LocateOptions) error {
	// 只有交互终端才做清屏滚动表：管道 / 测试里逐帧清屏会把日志刷没。
	interactive := !options.JSON && utilities.InteractiveOutput()

	previous := make(map[string]int, locateTopNetworks)
	peaks := make(map[string]LocatePeak, locateTopNetworks)
	readings := 0
	lastWarning := ""
	redactedWarned := false

	for {
		networks, readError := ReadWifiNetworks(ctx)

		if ctx.Err() != nil {
			break
		}

		if readError != nil {
			if errors.Is(readError, errLocateUnavailable) || options.Once {
				return readError
			}

			// Wi-Fi 关闭 / 定位权限未授权属于可恢复状态：提示一次，
			// 等用户处理后下一轮自动恢复，不直接退出。
			if message := readError.Error(); message != lastWarning {
				lastWarning = message
				locateWarn(options.JSON, "%v", readError)
			}

			if interactive {
				printLocateMeter(LocateReading{Time: time.Now().Format(locateTimeFormat)}, nil, options, "")
			}
		} else {
			lastWarning = ""
			readings++

			// SSID 全被系统藏起来时判定必然全落空，提前说清楚原因，
			// 免得用户拿着一张空表以为附近没信号。
			if !redactedWarned && LocateAllRedacted(networks) {
				redactedWarned = true
				locateWarn(options.JSON, "SSID 被系统写成 %s：允许定位服务后才有真实名称（系统设置 → 隐私与安全性 → 定位服务），否则判定会一直落空",
					locateRedactedSSID)
			}

			reading := BuildLocateReading(networks, options, previous, peaks)

			// --once 没有 --ssid 时默认列全部：一次性读数若只滤「像摄像头」
			// 而恰好一个都没命中，脚本只会拿到一行表头，等于没读到东西。
			showAll := options.All || (options.Once && options.Focus == "")

			limit := locateTopNetworks
			if showAll {
				limit = locateAllNetworks
			}
			shown := SelectLocateNetworks(reading.Networks, showAll, limit)

			switch {
			case options.JSON:
				printLocateJSON(reading)
			case interactive && !options.Once:
				printLocateMeter(reading, shown, options, "")
			default:
				printLocateLines(reading, shown)
			}

			if options.Once {
				break
			}
		}

		select {
		case <-ctx.Done():
		case <-time.After(options.Interval):
		}
	}

	// 收尾：整趟走动的峰值比单轮读数更能回答「它在哪面墙」。
	if !options.JSON && !options.Once && readings > 0 {
		printLocateSummary(peaks, options)
	}

	return nil
}

// BuildLocateReading 把一次原始扫描加工成可展示的读数：补厂商、判定
// 「像摄像头」、与上一轮比较冷热、记录峰值。
func BuildLocateReading(networks []WifiNetwork, options LocateOptions, previous map[string]int, peaks map[string]LocatePeak) LocateReading {
	now := time.Now()

	reading := LocateReading{
		Time:     now.Format(locateTimeFormat),
		Total:    len(networks),
		Networks: make([]WifiNetwork, 0, len(networks)),
	}

	for index, network := range networks {
		key := locateKey(network, index)

		if network.BSSID != "" {
			if entry, ok := storage.LookupOUI(network.BSSID); ok {
				network.Vendor = entry.Display
				if network.Vendor == "" {
					network.Vendor = entry.Vendor
				}
			}
		}

		network.Camera = LocateCameraLike(network.SSID, network.BSSID, options.Focus)

		if prior, exists := previous[key]; exists {
			network.Trend = LocateTrend(prior, network.Signal)
		}

		// 基线就地更新：本轮的 ▲/▼ 已经算完，下一轮比的是本轮。
		// 调用方（CLI 与移动端）不必再自己维护这张表。
		previous[key] = network.Signal

		if network.Camera {
			reading.CameraLike++
		}

		// 像摄像头的一定记峰值；--all 时普通网络也记——否则「开着 --all
		// 走一圈」收尾会一句提示都没有，等于白走。
		if network.Camera || options.All {
			peak, exists := peaks[key]
			if !exists || network.Signal > peak.Signal {
				peaks[key] = LocatePeak{
					SSID:   network.SSID,
					BSSID:  network.BSSID,
					Vendor: network.Vendor,
					Signal: network.Signal,
					At:     now,
					Camera: network.Camera,
					Label:  LocatePeakLabel(network, index),
					Index:  index,
				}
			}
		}

		reading.Networks = append(reading.Networks, network)
	}

	return reading
}

// SelectLocateNetworks 选出要展示的网络：像摄像头的优先，同档按信号
// 降序——越强的越可能就是你要找的那台。
func SelectLocateNetworks(networks []WifiNetwork, all bool, limit int) []WifiNetwork {
	selected := make([]WifiNetwork, 0, len(networks))

	for _, network := range networks {
		if network.Camera || all {
			selected = append(selected, network)
		}
	}

	sort.SliceStable(selected, func(left, right int) bool {
		if selected[left].Camera != selected[right].Camera {
			return selected[left].Camera
		}

		if selected[left].Signal != selected[right].Signal {
			return selected[left].Signal > selected[right].Signal
		}

		return selected[left].SSID < selected[right].SSID
	})

	if len(selected) > limit {
		selected = selected[:limit]
	}

	return selected
}

// locateKey 给接入点生成趋势跟踪键：优先 BSSID；macOS 拿不到 BSSID
// 时退回「SSID + 序号」，避免 <redacted> 这类同名条目互相覆盖。
func locateKey(network WifiNetwork, index int) string {
	if network.BSSID != "" {
		return network.BSSID
	}

	return fmt.Sprintf("%s#%d", network.SSID, index)
}

// LocatePeakLabel 是收尾表里显示的名字。
//
// macOS 拿不到 BSSID，SSID 又常被写成同一个 <redacted>：不补序号的话
// 收尾表就是一列重复行，用户没法把某一行对回实时表里的网络。
func LocatePeakLabel(network WifiNetwork, index int) string {
	label := strings.TrimSpace(network.SSID)

	switch {
	case label == "":
		return fmt.Sprintf("(隐藏 SSID)#%d", index)

	case label == locateRedactedSSID && network.BSSID == "":
		return fmt.Sprintf("%s#%d", label, index)
	}

	return label
}

// LocateTrend 比较两次读数：超过阈值才算变热 / 变冷。
func LocateTrend(previous int, current int) string {
	switch {
	case current > previous+locateTrendThreshold:
		return "warmer"
	case current < previous-locateTrendThreshold:
		return "colder"
	default:
		return "same"
	}
}

// locateTrendLabel 把趋势令牌翻成现场可读的箭头。
func locateTrendLabel(trend string) string {
	switch trend {
	case "warmer":
		return "▲ 变热"
	case "colder":
		return "▼ 变冷"
	case "same":
		return "— 持平"
	default:
		return ""
	}
}

// locateTrendColor 给趋势上色：变热用红（走近），变冷用青（走远）。
func locateTrendColor(trend string) func(string) string {
	switch trend {
	case "warmer":
		return utilities.Red
	case "colder":
		return utilities.Cyan
	default:
		return utilities.Dim
	}
}

// locateSignalColor 按强度上色：强信号（大概率离得近）最显眼。
func locateSignalColor(signal int) func(string) string {
	switch {
	case signal >= 70:
		return utilities.Red
	case signal >= 40:
		return utilities.Yellow
	default:
		return utilities.Cyan
	}
}

// LocateBar 画一条 ASCII 信号条。刻意不用 █/░：CJK 终端对块字符的
// 宽度处理不一致，整行会对不齐。
func LocateBar(signal int) string {
	filled := signal * LocateBarWidth / 100

	switch {
	case filled > LocateBarWidth:
		filled = LocateBarWidth
	case filled < 0:
		filled = 0
	}

	return "[" + strings.Repeat("#", filled) + strings.Repeat("-", LocateBarWidth-filled) + "]"
}

// formatLocateRow 拼一行读数：信号条 + 强度 + 名称 + BSSID + 厂商 + 趋势。
func formatLocateRow(network WifiNetwork) string {
	label := network.SSID
	if label == "" {
		label = "(隐藏 SSID)"
	}

	parts := []string{
		"  " + locateSignalColor(network.Signal)(LocateBar(network.Signal)),
		fmt.Sprintf("%3d%%", network.Signal),
		utilities.Ellipsis(label, 24),
	}

	if network.BSSID != "" {
		parts = append(parts, utilities.Dim(network.BSSID))
	}

	if network.Vendor != "" {
		parts = append(parts, utilities.Dim(network.Vendor))
	}

	if trend := locateTrendLabel(network.Trend); trend != "" {
		parts = append(parts, locateTrendColor(network.Trend)(trend))
	}

	return strings.Join(parts, "  ")
}

// printLocateMeter 输出一帧滚动表（交互终端）：整屏重画，读数像仪表盘
// 一样原地刷新，而不是每 2 秒往下滚一屏。
func printLocateMeter(reading LocateReading, shown []WifiNetwork, options LocateOptions, warning string) {
	if !options.Once {
		utilities.ClearScreen()
	}

	utilities.Printf("%s %s\n",
		utilities.Bold("Wi-Fi 信号定位"),
		utilities.Dim(fmt.Sprintf("%s · 附近 %d 个信号 · 像摄像头 %d 个",
			reading.Time, reading.Total, reading.CameraLike)))

	if warning != "" {
		utilities.Warn("%s", warning)
	}

	utilities.Println(utilities.Dim("信号变强说明你正在走近；只读系统扫描、不向任何设备发包；CTRL-C 停止"))
	utilities.Println()

	if len(shown) == 0 {
		if options.Focus != "" {
			utilities.Println(utilities.Dim("  没有匹配 --ssid 的网络；核对名称/BSSID，或去掉 --ssid 看全部"))
		} else {
			utilities.Println(utilities.Dim("  还没有像摄像头的信号……继续走，或加 --all 看全部网络"))
		}

		return
	}

	for _, network := range shown {
		utilities.Println(formatLocateRow(network))
	}
}

// printLocateLines 是非交互输出（管道 / 重定向）：每轮追加一组读数，
// 落盘后仍是一份可回放的走动记录。
func printLocateLines(reading LocateReading, shown []WifiNetwork) {
	utilities.Printf("%s  附近 %d 个信号 · 像摄像头 %d 个\n",
		reading.Time, reading.Total, reading.CameraLike)

	if len(shown) == 0 {
		utilities.Println(utilities.Dim("  没有匹配的网络；核对名称/BSSID，或去掉 --ssid / 加 --all"))
		return
	}

	for _, network := range shown {
		utilities.Println(formatLocateRow(network))
	}
}

// printLocateJSON 输出一行 JSON（NDJSON）：脚本逐行解析即可跟完整趟走动。
func printLocateJSON(reading LocateReading) {
	encoded, err := json.Marshal(reading)
	if err != nil {
		locateWarn(true, "JSON 编码失败: %v", err)
		return
	}

	utilities.Println(string(encoded))
}

// printLocateSummary 收尾：列出整趟走动里各网络的峰值信号。
//
// 为什么要收尾：走动过程中用户盯着实时表，停下来的那一刻真正需要的
// 是「刚才哪个网络最强」——信号最强的位置，设备多半就在附近。
//
// 优先给「像摄像头」的峰值；开着 --all 却一个都没命中时退回全程最强
// 的信号，让这趟走动至少留下一张表。提示都走 Info：Note 是 verbose
// 专属，收尾结论不能只在 -v 下才看得见。
func printLocateSummary(peaks map[string]LocatePeak, options LocateOptions) {
	cameraPeaks := make([]LocatePeak, 0, len(peaks))
	otherPeaks := make([]LocatePeak, 0, len(peaks))

	for _, peak := range peaks {
		if peak.Camera {
			cameraPeaks = append(cameraPeaks, peak)
		} else {
			otherPeaks = append(otherPeaks, peak)
		}
	}

	sortPeaks := func(items []LocatePeak) {
		sort.Slice(items, func(left, right int) bool {
			if items[left].Signal != items[right].Signal {
				return items[left].Signal > items[right].Signal
			}

			// 同强度按扫描序号、再按名字兜底：peaks 是 map，不然每次
			// 退出表格行序都在变。
			if items[left].Index != items[right].Index {
				return items[left].Index < items[right].Index
			}

			return items[left].Label < items[right].Label
		})
	}

	switch {
	case len(cameraPeaks) > 0:
		sortPeaks(cameraPeaks)
		utilities.Table("峰值信号", []string{"网络", "峰值", "BSSID", "厂商"}, locatePeakRows(cameraPeaks))
		utilities.Info("走到信号最强的位置，设备多半就在附近；再用 pwncamera hunt <网段> 定位它的 IP")

	case len(otherPeaks) > 0:
		sortPeaks(otherPeaks)
		utilities.Table("峰值信号（全程，均未判定为摄像头）", []string{"网络", "峰值", "BSSID", "厂商"}, locatePeakRows(otherPeaks))
		utilities.Info("这趟没有出现像摄像头的 SSID / MAC；上表是全程最强的信号，只作走动参考")

	case options.Focus != "":
		utilities.Info("全程没有跟踪到 %s；核对名称/BSSID，或去掉 --ssid", options.Focus)

	default:
		utilities.Info("全程没有出现像摄像头的 SSID / MAC；加 --all 看全部网络，或确认 Wi-Fi 已开")
	}
}

// locatePeakRows 把峰值截成表格行（上限 locateMaxSummaryRows，按信号降序）。
func locatePeakRows(peaks []LocatePeak) [][]string {
	rows := make([][]string, 0, locateMaxSummaryRows)

	for _, peak := range peaks {
		if len(rows) >= locateMaxSummaryRows {
			break
		}

		bssid := peak.BSSID
		if bssid == "" {
			bssid = "—"
		}

		vendor := peak.Vendor
		if vendor == "" {
			vendor = "—"
		}

		label := peak.Label
		if label == "" {
			label = peak.SSID
		}

		if label == "" {
			label = "(隐藏 SSID)"
		}

		rows = append(rows, []string{label, fmt.Sprintf("%d%%", peak.Signal), bssid, vendor})
	}

	return rows
}

// locateWarn 输出警告：--json 模式下 stdout 只走数据，警告改道 stderr。
func locateWarn(jsonMode bool, format string, args ...any) {
	if jsonMode {
		fmt.Fprintf(os.Stderr, "[!] "+format+"\n", args...)
		return
	}

	utilities.Warn(format, args...)
}

// locateRedactedSSID 是 macOS 未授权定位服务时，系统给出的占位 SSID。
const locateRedactedSSID = "<redacted>"

// LocateAllRedacted 报告这次读数里的 SSID 是否全被系统隐藏。
//
// 这种情况下 SSID 正则和厂商 MAC 都判不出「像摄像头」，走动表会一直
// 是空的——调用方据此提示用户去开定位服务，而不是让人以为没信号。
func LocateAllRedacted(networks []WifiNetwork) bool {
	if len(networks) == 0 {
		return false
	}

	for _, network := range networks {
		if strings.TrimSpace(network.SSID) != locateRedactedSSID {
			return false
		}
	}

	return true
}

// LocateUnavailable 返回当前平台读不到 Wi-Fi 信号的原因；可用时返回 nil。
//
// 移动端在进入「信号定位」页前先问一次，免得用户点了开始才看到一行报错。
// 判定只看「系统扫描命令是否存在」：iOS 没有 system_profiler、Android
// 没有 NetworkManager 的 nmcli，都会在这里被拦下。
func LocateUnavailable() error {
	switch runtime.GOOS {
	case "darwin":
		return locateMissingCommand("system_profiler")
	case "windows":
		return locateMissingCommand("netsh")
	case "linux":
		return locateMissingCommand("nmcli")
	}

	return fmt.Errorf("%w: 平台 %s 暂不支持（需要 macOS / Linux / Windows 桌面系统）",
		errLocateUnavailable, runtime.GOOS)
}

// locateMissingCommand 在 PATH 里找不到系统扫描命令时给出可执行的修复建议。
func locateMissingCommand(name string) error {
	if _, err := exec.LookPath(name); err != nil {
		return fmt.Errorf("%w: 找不到 %s（Linux 需要 NetworkManager 的 nmcli，或检查 PATH）",
			errLocateUnavailable, name)
	}

	return nil
}

// ReadWifiNetworks 读取附近 Wi-Fi 接入点。
//
// 只读系统自带的扫描结果，不向任何设备发包——locate 是「拿着笔记本走
// 一圈」的辅助表，不是又一次网络扫描。
func ReadWifiNetworks(ctx context.Context) ([]WifiNetwork, error) {
	if err := LocateUnavailable(); err != nil {
		return nil, err
	}

	switch runtime.GOOS {
	case "darwin":
		output, err := runLocateCommand(ctx, 30*time.Second, "system_profiler", "SPAirPortDataType")
		if err != nil {
			return nil, err
		}

		return ParseSystemProfilerWifi(output), nil

	case "linux":
		output, err := runLocateCommand(ctx, 25*time.Second,
			"nmcli", "-t", "-e", "yes", "-f", "SSID,BSSID,SIGNAL",
			"dev", "wifi", "list", "--rescan", "yes")
		if err != nil {
			return nil, err
		}

		return ParseNmcliWifi(output), nil

	case "windows":
		output, err := runLocateCommand(ctx, 15*time.Second,
			"netsh", "wlan", "show", "networks", "mode=bssid")
		if err != nil {
			return nil, err
		}

		return ParseNetshWifi(output), nil
	}

	return nil, fmt.Errorf("%w: 平台 %s 暂不支持（仅 macOS / Linux / Windows）",
		errLocateUnavailable, runtime.GOOS)
}

// runLocateCommand 跑一次系统扫描命令并取回输出。
//
// 命令缺失是硬错误（errLocateUnavailable）；其余失败（Wi-Fi 关闭、
// 权限不足）按可恢复处理，交给调用方提示后继续等待。
func runLocateCommand(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	if _, lookErr := exec.LookPath(name); lookErr != nil {
		return "", fmt.Errorf("%w: 找不到 %s（安装 NetworkManager 或检查 PATH）", errLocateUnavailable, name)
	}

	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	output, commandErr := exec.CommandContext(commandCtx, name, args...).CombinedOutput()
	if commandErr != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}

		detail := strings.TrimSpace(string(output))
		if detail == "" {
			return "", fmt.Errorf("%s 执行失败: %w", name, commandErr)
		}

		return "", fmt.Errorf("%s 执行失败: %w（%s）", name, commandErr, utilities.Ellipsis(detail, 120))
	}

	return string(output), nil
}

// ParseSystemProfilerWifi 解析 `system_profiler SPAirPortDataType` 输出。
//
// 结构（macOS 实测）：
//
//	Current Network Information:
//	  <redacted>:
//	    PHY Mode: 802.11ax
//	    Signal / Noise: -61 dBm / -91 dBm
//	Other Local Wi-Fi Networks:
//	  <redacted>:
//	    Signal / Noise: -85 dBm / -93 dBm
//
// SSID 块头是 12 空格缩进、以冒号结尾的行；未开定位权限时 SSID 由系统
// 写成 <redacted>（调用方据此提示用户去开定位服务）。另外兜一层老版本
// 的 `SSID:` 键 + 下一行缩进更深的名字。
func ParseSystemProfilerWifi(output string) []WifiNetwork {
	networks := make([]WifiNetwork, 0, 16)

	ssid := ""
	expectSSIDValue := false

	for _, line := range strings.Split(output, "\n") {
		if expectSSIDValue {
			expectSSIDValue = false

			if value := strings.TrimSpace(line); value != "" && !strings.HasSuffix(value, ":") {
				ssid = value
			}

			continue
		}

		if strings.TrimSpace(line) == "SSID:" {
			expectSSIDValue = true
			continue
		}

		if match := locateProfilerSSID.FindStringSubmatch(line); match != nil {
			ssid = strings.TrimSpace(match[1])
			continue
		}

		if match := locateProfilerSignal.FindStringSubmatch(line); match != nil && ssid != "" {
			if dbm, err := strconv.Atoi(match[1]); err == nil {
				networks = append(networks, WifiNetwork{SSID: ssid, Signal: LocateSignalFromDBM(dbm)})
			}

			// 一个块只取一次信号，避免后续行重复追加同一网络。
			ssid = ""
		}
	}

	return networks
}

// ParseNmcliWifi 解析 `nmcli -t -e yes -f SSID,BSSID,SIGNAL ...` 输出。
//
// terse 模式下字段按冒号分隔，两种现实形态都要接住：
//   - BSSID 冒号未转义 → 8 段：SSID + BSSID 6 段 + 信号；
//   - BSSID 冒号被转义 → 3 段：SSID + 完整 BSSID + 信号。
//
// SSID 里被转义的冒号 / 反斜杠由 splitUnescaped 还原。
func ParseNmcliWifi(output string) []WifiNetwork {
	networks := make([]WifiNetwork, 0, 16)

	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}

		fields := splitUnescaped(line, ':')

		var ssid string
		var bssid string
		signal := -1

		switch {
		case len(fields) >= 8:
			ssid = fields[0]
			bssid = NormalizeWifiBSSID(strings.Join(fields[1:7], ":"))
			signal = locateAtoI(fields[7], -1)

		case len(fields) == 3:
			ssid = fields[0]
			bssid = NormalizeWifiBSSID(fields[1])
			signal = locateAtoI(fields[2], -1)

		default:
			// 兜底：整行里直接找 MAC 与数值，兼容 nmcli 版本差异。
			mac := locateMACPattern.FindString(line)
			if mac == "" {
				continue
			}

			bssid = NormalizeWifiBSSID(mac)
			signal = lastPercentValue(line)
			ssid = strings.TrimSpace(strings.TrimSuffix(line[:strings.Index(line, mac)], ":"))
		}

		if bssid == "" {
			continue
		}

		if signal < 0 {
			signal = 0
		}

		networks = append(networks, WifiNetwork{SSID: ssid, BSSID: bssid, Signal: signal})
	}

	return networks
}

// ParseNetshWifi 解析 `netsh wlan show networks mode=bssid` 输出。
//
// 形态（英文与简中 netsh 各一行样例）：
//
//	SSID 1 : MyCam
//	    BSSID 1 : aa-bb-cc-dd-ee-ff
//	        信号 : 88%
//
// 信号标签随系统语言变化，先按已知标签匹配，再用「行尾百分比」兜底
// （netsh 输出里带 % 的几乎只有信号一行）。
func ParseNetshWifi(output string) []WifiNetwork {
	networks := make([]WifiNetwork, 0, 16)

	currentSSID := ""

	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
		if trimmed == "" {
			continue
		}

		switch {
		case locateNetshSSID.MatchString(trimmed):
			currentSSID = strings.TrimSpace(locateNetshSSID.FindStringSubmatch(trimmed)[1])

		case locateNetshBSSID.MatchString(trimmed):
			bssid := NormalizeWifiBSSID(locateNetshBSSID.FindStringSubmatch(trimmed)[1])
			if bssid == "" {
				continue
			}

			networks = append(networks, WifiNetwork{SSID: currentSSID, BSSID: bssid})

		case len(networks) > 0:
			if match := locateNetshSignal.FindStringSubmatch(trimmed); match != nil {
				networks[len(networks)-1].Signal = locateAtoI(match[1], 0)
				continue
			}

			// 兜底：本地化标签没匹配上时，认「最后一个字段是百分比」。
			if networks[len(networks)-1].Signal == 0 {
				if match := locateNetshPercent.FindStringSubmatch(trimmed); match != nil && strings.Contains(trimmed, ":") {
					networks[len(networks)-1].Signal = locateAtoI(match[1], 0)
				}
			}
		}
	}

	return networks
}

// locateMACPattern 匹配任意分隔符的 48 位 MAC（冒号 / 连字符 / 点号）。
var locateMACPattern = regexp.MustCompile(`(?i)([0-9a-f]{2}(?::[0-9a-f]{2}|-[0-9a-f]{2}|\.[0-9a-f]{2}){5})`)

// splitUnescaped 按分隔符切分，跳过反斜杠转义的分隔符（nmcli -t 约定）。
func splitUnescaped(line string, separator byte) []string {
	fields := make([]string, 0, 8)
	current := strings.Builder{}
	escaped := false

	for index := 0; index < len(line); index++ {
		char := line[index]

		switch {
		case escaped:
			current.WriteByte(char)
			escaped = false
		case char == '\\':
			escaped = true
		case char == separator:
			fields = append(fields, current.String())
			current.Reset()
		default:
			current.WriteByte(char)
		}
	}

	return append(fields, current.String())
}

// NormalizeWifiBSSID 把 BSSID 归一化成小写冒号分隔；非法输入返回空串。
func NormalizeWifiBSSID(raw string) string {
	digits := make([]byte, 0, 12)

	for index := 0; index < len(raw); index++ {
		char := raw[index]

		switch {
		case char >= '0' && char <= '9':
			digits = append(digits, char)
		case char >= 'a' && char <= 'f':
			digits = append(digits, char)
		case char >= 'A' && char <= 'F':
			digits = append(digits, char-'A'+'a')
		case char == ':' || char == '-' || char == '.' || char == ' ' || char == '\t':
			// 跳过分隔符
		default:
			return ""
		}
	}

	if len(digits) != 12 {
		return ""
	}

	pairs := make([]string, 0, 6)
	for index := 0; index < 12; index += 2 {
		pairs = append(pairs, string(digits[index:index+2]))
	}

	return strings.Join(pairs, ":")
}

// LocateSignalFromDBM 把 dBm 换算成 0-100：-100 → 0，-50 → 100。
// 与 camwho 同一口径（2*(dBm+100)），跨平台数值可直接比较。
func LocateSignalFromDBM(dbm int) int {
	signal := 2 * (dbm + 100)

	switch {
	case signal < 0:
		return 0
	case signal > 100:
		return 100
	default:
		return signal
	}
}

// LocateCameraLike 判断一个接入点是否「像摄像头」。
//
// 给了 --ssid 时只回答「是不是我要跟的那个」（名称子串或 BSSID 一致）；
// 否则用两条独立线索：SSID 特征词、BSSID 命中离线摄像头 OUI 表。
func LocateCameraLike(ssid string, bssid string, focus string) bool {
	if focus != "" {
		if ssid != "" && strings.Contains(strings.ToLower(ssid), strings.ToLower(focus)) {
			return true
		}

		if normalized := NormalizeWifiBSSID(focus); normalized != "" && normalized == NormalizeWifiBSSID(bssid) {
			return true
		}

		return false
	}

	if locateCameraSSID.MatchString(ssid) {
		return true
	}

	if bssid != "" {
		if _, ok := storage.LookupOUI(bssid); ok {
			return true
		}
	}

	return false
}

// locateAtoI 是带默认值的整数解析，避免到处写 err 分支。
func locateAtoI(raw string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}

	return value
}

// lastPercentValue 取一行里最后一个百分比数值（netsh 的信号行）。
func lastPercentValue(line string) int {
	index := strings.LastIndex(line, "%")
	if index < 0 {
		return -1
	}

	start := index - 1
	for start >= 0 && line[start] >= '0' && line[start] <= '9' {
		start--
	}

	return locateAtoI(line[start+1:index], -1)
}
