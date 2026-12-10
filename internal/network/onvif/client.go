// client.go 负责「这个端口是不是 ONVIF」「这对口令能不能进去」
// 两件事。两者都是多端口多凭据的组合问题，因此都实现为带并发池的
// 搜索，并在首个命中时立刻取消其余任务（stop-on-first）。
package onvif

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/common"
)

// probeEnvelope 用 GetSystemDateAndTime 做存活探测。
// 选它的原因：该调用在 ONVIF 规范里允许未认证访问（用于对时），
// 所以 200/401/400 都能证明「这是 ONVIF 设备」而不是普通 HTTP 服务。
const probeEnvelope = `<tds:GetSystemDateAndTime/>`

// ProbeService 判断端口是否暴露 ONVIF Device 服务。
//
// 判定必须看「正文」，不能只看状态码：路由器、NAS、打印机的管理页面
// 对任意 POST 都可能回 200 / 401，旧实现只看状态码，于是把
// 192.168.1.1:80 这类设备误报成 ONVIF 摄像头。
//
// 规则：
//   - 200：正文必须出现 SOAP/ONVIF 标记（Envelope、onvif、GetSystemDateAndTime）；
//   - 400/405/415/500：正文带 onvif/soap/fault 才算（路径存在但请求不被接受）；
//   - 401/403：有 WWW-Authenticate 或正文带 SOAP 标记才算。
func ProbeService(ctx context.Context, host string, port int, timeout time.Duration) bool {
	client := NewClient(model.OnvifAuth{Host: host, Port: port, UseHTTPS: port == 443 || port == 8443})

	paths := []string{constants.ONVIF_DEVICE_PATH, "/device_service"}
	for _, path := range paths {
		probeContext, cancel := context.WithTimeout(ctx, timeout)

		status, header, body, err := client.post(
			probeContext,
			serviceURL(client.Auth, path),
			"http://www.onvif.org/ver10/device/wsdl/GetSystemDateAndTime",
			probeEnvelope,
		)

		cancel()

		if err != nil {
			continue
		}

		if LooksLikeONVIF(status, header, body) {
			return true
		}
	}

	return false
}

// looksLikeONVIF 根据状态码 + 正文 + 响应头判断是否是 ONVIF 端点。
func LooksLikeONVIF(status int, header http.Header, body []byte) bool {
	lowered := strings.ToLower(string(body))

	hasMarker := false
	for _, marker := range []string{"onvif", "soap", "<s:envelope", "<env:envelope", "getsystemdateandtime"} {
		if strings.Contains(lowered, marker) {
			hasMarker = true
			break
		}
	}

	switch {
	case status == http.StatusOK:
		return hasMarker
	case status == http.StatusBadRequest,
		status == http.StatusMethodNotAllowed,
		status == http.StatusUnsupportedMediaType,
		status == http.StatusInternalServerError:
		return hasMarker || strings.Contains(lowered, "fault")
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return header.Get("WWW-Authenticate") != "" || hasMarker
	default:
		return false
	}
}

// Authenticate 尝试一对凭据，成功时返回可用客户端并补齐服务地址。
func Authenticate(ctx context.Context, host string, port int, username string, password string, timeout time.Duration) (*Client, error) {
	client := NewClient(model.OnvifAuth{
		Host:     host,
		Port:     port,
		Username: username,
		Password: password,
		UseHTTPS: port == 443 || port == 8443,
	})

	attemptContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// GetDeviceInformation 是需要认证的最轻调用，用它验证凭据。
	if _, err := client.call(attemptContext, client.deviceEndpoint(), "http://www.onvif.org/ver10/device/wsdl/GetDeviceInformation", `<tds:GetDeviceInformation/>`); err != nil {
		return nil, err
	}

	client.Enabled = true

	// 服务地址协商失败不算认证失败：默认路径在多数设备上可用。
	_ = client.resolveCapabilities(ctx)

	return client, nil
}

// DetectResult 是一次 ONVIF 检测的产物。
type DetectResult struct {
	Client          *Client
	Port            int
	Username        string
	Password        string
	ResponsivePorts []int
}

// DetectOptions 控制检测规模与进度回调。
type DetectOptions struct {
	Ports            []int
	Usernames        []string
	Passwords        []string
	Threads          int
	Timeout          time.Duration
	RateLimit        float64
	LockoutThreshold int

	// OnPortCheck 在每次端口探测前调用，用于打印实时进度。
	OnPortCheck func(port int)
	// OnAttempt 在每次凭据尝试前调用。
	OnAttempt func(port int, username string, password string)
	// OnProgress 汇报已完成/总数，驱动百分比输出。
	OnProgress func(completed int, total int)
	// OnLockout 在触发连续异常或限流保护熔断时回调。
	OnLockout func(reason string)
}

// Detect 在给定端口与凭据笛卡儿积上搜索可用的 ONVIF 会话。
//
// 两阶段执行：先找出真正响应 ONVIF 的端口（阶段一命中即停），
// 再对这些端口做凭据组合。没有可用端口时直接返回 nil，避免
// 无意义的凭据尝试。
func Detect(ctx context.Context, host string, options DetectOptions) *DetectResult {
	if options.Threads < 1 {
		options.Threads = constants.DEFAULT_THREADS
	}

	if options.Timeout <= 0 {
		options.Timeout = time.Duration(constants.ONVIF_PROBE_TIMEOUT * float64(time.Second))
	}

	responsivePorts := make([]int, 0, len(options.Ports))

	for _, port := range options.Ports {
		if options.OnPortCheck != nil {
			options.OnPortCheck(port)
		}

		if !isPortOpen(ctx, host, port, time.Second) {
			continue
		}

		if ProbeService(ctx, host, port, options.Timeout) {
			responsivePorts = append(responsivePorts, port)
			break
		}
	}

	if len(responsivePorts) == 0 {
		return nil
	}

	type attempt struct {
		port     int
		username string
		password string
	}

	attempts := make([]attempt, 0, len(responsivePorts)*len(options.Usernames)*len(options.Passwords))
	for _, port := range responsivePorts {
		for _, username := range options.Usernames {
			for _, password := range options.Passwords {
				attempts = append(attempts, attempt{port: port, username: username, password: password})
			}
		}
	}

	if len(attempts) == 0 {
		return &DetectResult{ResponsivePorts: responsivePorts}
	}

	searchContext, cancel := context.WithCancel(ctx)
	defer cancel()

	limiter := common.NewRateLimiter(options.RateLimit)
	guard := common.NewLockoutGuard(options.LockoutThreshold)

	var (
		stateLock    sync.Mutex
		found        *DetectResult
		completed    int
		lockNotified bool
	)

	tasks := make(chan attempt)
	workers := options.Threads
	if workers > len(attempts) {
		workers = len(attempts)
	}

	var waitGroup sync.WaitGroup
	waitGroup.Add(workers)

	for worker := 0; worker < workers; worker++ {
		go func() {
			defer waitGroup.Done()

			for task := range tasks {
				stateLock.Lock()
				if found != nil {
					stateLock.Unlock()
					return
				}
				stateLock.Unlock()

				if limiter != nil {
					if waitErr := limiter.Wait(searchContext); waitErr != nil {
						return
					}
				}

				if options.OnAttempt != nil {
					options.OnAttempt(task.port, task.username, task.password)
				}

				client, err := Authenticate(searchContext, host, task.port, task.username, task.password, options.Timeout)

				stateLock.Lock()
				if err == nil && found == nil {
					guard.RecordNormal()
					found = &DetectResult{
						Client:          client,
						Port:            task.port,
						Username:        task.username,
						Password:        task.password,
						ResponsivePorts: append([]int(nil), responsivePorts...),
					}
					cancel()
				} else if err != nil && guard != nil && searchContext.Err() == nil {
					errText := err.Error()
					lowerErr := strings.ToLower(errText)
					// 区分正常认证拒绝（401/Fault）与传输层过载/锁定。
					if strings.Contains(lowerErr, "timeout") ||
						strings.Contains(lowerErr, "refused") ||
						strings.Contains(lowerErr, "reset") ||
						strings.Contains(lowerErr, "429") ||
						strings.Contains(lowerErr, "503") ||
						strings.Contains(lowerErr, "locked") {
						if tripped, reason := guard.RecordError(errText); tripped && !lockNotified {
							lockNotified = true
							if options.OnLockout != nil {
								options.OnLockout(reason)
							}
							cancel()
						}
					} else {
						guard.RecordNormal()
					}
				}

				completed++
				if options.OnProgress != nil {
					options.OnProgress(completed, len(attempts))
				}
				stateLock.Unlock()
			}
		}()
	}

	go func() {
		defer close(tasks)

		for _, task := range attempts {
			select {
			case <-searchContext.Done():
				return
			case tasks <- task:
			}
		}
	}()

	waitGroup.Wait()

	if found != nil {
		return found
	}

	if ctx.Err() != nil {
		return nil
	}

	return &DetectResult{ResponsivePorts: responsivePorts}
}

// isPortOpen 做一次 TCP 存活判定，避免对关闭端口发 SOAP。
func isPortOpen(ctx context.Context, host string, port int, timeout time.Duration) bool {
	checkContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	connection, err := dialTCP(checkContext, host, port)
	if err != nil {
		return false
	}

	_ = connection.Close()
	return true
}

// resolveCapabilities 读取 GetCapabilities 并保存服务地址。
// 失败时保持默认路径——部分老固件不支持 GetCapabilities，
// 但默认路径仍能工作，没必要因此中断认证流程。
func (c *Client) resolveCapabilities(ctx context.Context) error {
	callContext, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	body, err := c.call(callContext, c.deviceEndpoint(), "http://www.onvif.org/ver10/device/wsdl/GetCapabilities", `<tds:GetCapabilities/>`)
	if err != nil {
		return err
	}

	var capabilities struct {
		XMLName      xml.Name
		Capabilities struct {
			Device struct {
				XAddr string `xml:"XAddr"`
			} `xml:"Device"`
			Media struct {
				XAddr string `xml:"XAddr"`
			} `xml:"Media"`
			PTZ struct {
				XAddr string `xml:"XAddr"`
			} `xml:"PTZ"`
			Imaging struct {
				XAddr string `xml:"XAddr"`
			} `xml:"Imaging"`
		} `xml:"Capabilities"`
	}

	if err := xml.Unmarshal(body, &capabilities); err != nil {
		return err
	}

	if address := strings.TrimSpace(capabilities.Capabilities.Device.XAddr); address != "" {
		c.DeviceServiceURL = address
	}
	if address := strings.TrimSpace(capabilities.Capabilities.Media.XAddr); address != "" {
		c.MediaServiceURL = address
	}
	if address := strings.TrimSpace(capabilities.Capabilities.PTZ.XAddr); address != "" {
		c.PtzServiceURL = address
	}
	if address := strings.TrimSpace(capabilities.Capabilities.Imaging.XAddr); address != "" {
		c.ImagingServiceURL = address
	}

	return nil
}

// String 输出会话摘要，便于日志定位。
func (c *Client) String() string {
	scheme := "http"
	if c.Auth.UseHTTPS {
		scheme = "https"
	}

	return fmt.Sprintf("%s://%s:%d (user=%s)", scheme, c.Auth.Host, c.Auth.Port, c.Auth.Username)
}
