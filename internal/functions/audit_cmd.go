// audit_cmd.go 实现 `pwncamera audit <目标>` 被动安全态势评估与 CVE 指纹匹配，
// 同时提供 `scan --audit` 复用的结果渲染函数 PrintPostureReport。
package functions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/audit"
	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/network/httpcam"
	"github.com/ctkqiang/pwncamera/internal/network/onvif"
	"github.com/ctkqiang/pwncamera/internal/network/rtsp"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

var defaultAuditHTTPPorts = []int{80, 443, 8000, 8080, 8443, 1984, 9997}
var defaultAuditTLSPorts = []int{443, 8443}

type auditOptions struct {
	Target        string
	Offline       bool
	JSON          bool
	NoCache       bool
	Vendor        string
	Model         string
	Firmware      string
	Banner        string
	OnvifPort     int
	OnvifUsername string
	OnvifPassword string
	RtspPort      int
	RtspUsername  string
	RtspPassword  string
	HTTPPorts     []int
	Timeout       time.Duration
}

// Audit 是 `pwncamera audit` 子命令的入口。
func Audit(arguments []string) error {
	options, done, err := parseAuditOptions(arguments)
	if err != nil {
		return err
	}
	if done {
		return nil
	}

	ctx, stop := InterruptContext()
	defer stop()

	report, runErr := runAudit(ctx, options)
	if runErr != nil {
		return runErr
	}

	if options.JSON {
		encoded, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}

		utilities.Println(string(encoded))
		return nil
	}

	PrintPostureReport(report)
	return nil
}

func parseAuditOptions(arguments []string) (auditOptions, bool, error) {
	options := auditOptions{
		HTTPPorts: append([]int(nil), defaultAuditHTTPPorts...),
		Timeout:   3 * time.Second,
	}

	flagSet := NewFlagSet("audit")

	flagSet.BoolVar(&options.Offline, "offline", false, "离线模式：只根据传入的厂商/型号/固件做被动 CVE 匹配，不发起网络请求")
	flagSet.BoolVar(&options.JSON, "json", false, "以 JSON 输出完整安全态势报告")
	flagSet.BoolVar(&options.NoCache, "no-cache", false, "不读取本地缓存")
	flagSet.StringVar(&options.Vendor, "vendor", "", "手工指定厂商（用于离线评估或补充指纹）")
	flagSet.StringVar(&options.Model, "model", "", "手工指定型号")
	flagSet.StringVar(&options.Firmware, "firmware", "", "手工指定固件版本（如 V5.4.5）")
	flagSet.StringVar(&options.Banner, "banner", "", "手工指定横幅文本")
	flagSet.IntVar(&options.OnvifPort, "onvif-port", 0, "ONVIF 端口")
	flagSet.IntVar(&options.OnvifPort, "oP", 0, "ONVIF 端口（简写）")
	flagSet.StringVar(&options.OnvifUsername, "onvif-username", "", "ONVIF 用户名")
	flagSet.StringVar(&options.OnvifUsername, "ou", "", "ONVIF 用户名（简写）")
	flagSet.StringVar(&options.OnvifPassword, "onvif-password", "", "ONVIF 口令")
	flagSet.StringVar(&options.OnvifPassword, "op", "", "ONVIF 口令（简写）")
	flagSet.IntVar(&options.RtspPort, "rtsp-port", 0, "RTSP 端口")
	flagSet.IntVar(&options.RtspPort, "P", 0, "RTSP 端口（简写）")
	flagSet.StringVar(&options.RtspUsername, "username", "", "RTSP 用户名")
	flagSet.StringVar(&options.RtspUsername, "u", "", "RTSP 用户名（简写）")
	flagSet.StringVar(&options.RtspPassword, "password", "", "RTSP 口令")
	flagSet.StringVar(&options.RtspPassword, "p", "", "RTSP 口令（简写）")
	httpPortSpec := flagSet.String("http-ports", "", "自定义 HTTP/HTTPS 检查端口（逗号分隔）")
	timeoutSec := flagSet.Int("timeout", 3, "单次只读探测超时（秒）")
	verbose := flagSet.Bool("verbose", false, "输出详细判定依据")
	flagSet.BoolVar(verbose, "v", false, "输出详细判定依据（简写）")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"--vendor": true, "--model": true, "--firmware": true, "--banner": true,
		"--onvif-port": true, "-oP": true, "--onvif-username": true, "-ou": true, "--onvif-password": true, "-op": true,
		"--rtsp-port": true, "-P": true, "--username": true, "-u": true, "--password": true, "-p": true,
		"--http-ports": true, "--timeout": true,
	})

	done, err := ParseFlagSet(flagSet, flags, auditUsage)
	if done {
		return options, true, err
	}
	if err != nil {
		return options, true, err
	}

	if *timeoutSec < 1 || *timeoutSec > 30 {
		return options, false, errors.New("--timeout 必须在 1 到 30 秒之间")
	}
	options.Timeout = time.Duration(*timeoutSec) * time.Second
	utilities.SetVerbose(*verbose)

	if strings.TrimSpace(*httpPortSpec) != "" {
		ports, portErr := PortList(*httpPortSpec)
		if portErr != nil {
			return options, false, fmt.Errorf("--http-ports 无效: %w", portErr)
		}
		options.HTTPPorts = ports
	}

	if len(positional) > 0 {
		validated, valErr := ValidateTarget(positional[0])
		if valErr != nil {
			return options, false, valErr
		}
		options.Target = validated
	} else if options.Offline {
		options.Target = "offline"
	} else {
		return options, false, errors.New("缺少目标（在线评估需提供 IP/主机名，离线匹配可加 --offline）。\n\n" + auditUsage)
	}

	if options.Offline && options.Vendor == "" && options.Model == "" && options.Firmware == "" && options.Banner == "" {
		return options, false, errors.New("离线模式至少需要提供 --vendor / --model / --firmware / --banner 之一")
	}

	return options, false, nil
}

func runAudit(ctx context.Context, options auditOptions) (model.PostureReport, error) {
	input := audit.Input{
		Target:       options.Target,
		Offline:      options.Offline,
		Manufacturer: options.Vendor,
		Model:        options.Model,
		Firmware:     options.Firmware,
		RtspBanner:   options.Banner,
	}

	if options.Offline {
		return audit.Evaluate(input), nil
	}

	if !options.JSON {
		utilities.Heading("安全态势评估", options.Target)
		utilities.Info("仅执行只读、非破坏性检查（未认证暴露面 / 认证强度 / TLS 配置 / 被动 CVE 匹配）")
	}

	// 1. 复用缓存中的历史画像与凭据线索。
	var cached *model.CacheDocument
	if !options.NoCache {
		cached = storage.LoadTarget(options.Target)
		if cached != nil && input.Manufacturer == "" {
			input.Manufacturer = storage.CachedOnvifManufacturer(cached)
		}
		if cached != nil && input.RtspBanner == "" {
			if b := storage.CachedRtspBanner(cached); b != nil {
				input.RtspBanner = b.Value
			}
		}
	}

	// 2. ONVIF 只读态势检查（匿名测试 + 缓存/显式凭据枚举设备信息与账号）。
	onvifPort := options.OnvifPort
	if onvifPort == 0 && cached != nil && cached.Onvif.Port > 0 {
		onvifPort = cached.Onvif.Port
	}
	if onvifPort == 0 {
		for _, candidate := range []int{80, 8000, 8080, 8899, 443} {
			if ctx.Err() != nil {
				break
			}
			if common.IsTCPPortOpen(options.Target, candidate, options.Timeout) &&
				onvif.ProbeService(ctx, options.Target, candidate, options.Timeout) {
				onvifPort = candidate
				break
			}
		}
	}

	if onvifPort > 0 {
		input.OnvifPort = onvifPort
		input.OnvifAnonymous = audit.ProbeAnonymousONVIF(ctx, options.Target, onvifPort, options.Timeout)

		user := options.OnvifUsername
		pass := options.OnvifPassword
		if user == "" && pass == "" && cached != nil {
			if cAuth := storage.CachedOnvifAuth(cached); cAuth != nil {
				user = cAuth.Username
				pass = cAuth.Password
			}
		}

		if user != "" || pass != "" || input.OnvifAnonymous {
			if client, err := onvif.Authenticate(ctx, options.Target, onvifPort, user, pass, options.Timeout); err == nil && client != nil {
				input.OnvifAuth = &model.OnvifAuth{
					Host:     options.Target,
					Port:     onvifPort,
					Username: user,
					Password: pass,
				}
				if Info, infoErr := client.DeviceInformation(ctx); infoErr == nil && Info != nil {
					if input.Manufacturer == "" {
						input.Manufacturer = Info.Manufacturer
					}
					if input.Model == "" {
						input.Model = Info.Model
					}
					if input.Firmware == "" {
						input.Firmware = Info.Firmware
					}
				}
				if users, uErr := client.Users(ctx); uErr == nil {
					input.OnvifUsers = users
				}
			}
		}
	}

	// 3. RTSP 只读态势检查（横幅、认证方案与匿名流检测）。
	rtspPort := options.RtspPort
	if rtspPort == 0 && cached != nil && cached.Rtsp.Port > 0 {
		rtspPort = cached.Rtsp.Port
	}
	if rtspPort == 0 {
		for _, candidate := range []int{554, 8554} {
			if ctx.Err() != nil {
				break
			}
			if common.IsTCPPortOpen(options.Target, candidate, options.Timeout) &&
				rtsp.IsPort(ctx, options.Target, candidate, options.Timeout) {
				rtspPort = candidate
				break
			}
		}
	}

	if rtspPort > 0 {
		input.RtspPort = rtspPort
		if input.RtspBanner == "" {
			if banner, err := rtsp.DetectBanner(ctx, options.Target, rtspPort, options.Timeout); err == nil && banner != "" {
				input.RtspBanner = banner
			}
		}

		probePath := "/"
		if cached != nil && cached.Rtsp.Path != "" {
			probePath = cached.Rtsp.Path
		}

		anonURL := fmt.Sprintf("rtsp://%s:%d%s", options.Target, rtspPort, probePath)
		anonResult := rtsp.Probe(ctx, anonURL, options.Timeout)
		if anonResult.AuthScheme != "" {
			input.RtspAuthScheme = anonResult.AuthScheme
		}
		if anonResult.StreamAvailable {
			input.RtspAnonymous = true
			input.RtspAttempt = &model.RtspAttempt{
				Host:     options.Target,
				Port:     rtspPort,
				Path:     probePath,
				Protocol: "tcp",
				URL:      anonURL,
			}
		} else if cached != nil {
			if cachedRtsp := storage.CachedRtspAuth(cached); cachedRtsp != nil {
				input.RtspAttempt = cachedRtsp
			}
		}
	}

	// 4. HTTP(S) 暴露面与 TLS 协议/证书检查。
	input.HTTPProbes, input.TLSChecks = runPassiveHTTPAndTLSChecks(ctx, options.Target, options.HTTPPorts, options.Timeout)

	return audit.Evaluate(input), nil
}

// runPassiveHTTPAndTLSChecks 对开放的 HTTP/HTTPS 端口执行只读指纹与 TLS 证书检查。
func runPassiveHTTPAndTLSChecks(ctx context.Context, host string, httpPorts []int, timeout time.Duration) ([]*httpcam.Probe, []model.TLSInspection) {
	probes := make([]*httpcam.Probe, 0, len(httpPorts))
	tlsPorts := make(map[int]bool)

	for _, port := range defaultAuditTLSPorts {
		tlsPorts[port] = true
	}

	for _, port := range httpPorts {
		if ctx.Err() != nil {
			break
		}

		if !common.IsTCPPortOpen(host, port, timeout) {
			continue
		}

		probe := httpcam.ProbePort(ctx, host, port, httpcam.Options{Timeout: timeout})
		if probe != nil {
			probes = append(probes, probe)
			if strings.EqualFold(probe.Scheme, "https") {
				tlsPorts[port] = true
			}
		}
	}

	tlsChecks := make([]model.TLSInspection, 0, len(tlsPorts))
	for port := range tlsPorts {
		if ctx.Err() != nil {
			break
		}

		if !common.IsTCPPortOpen(host, port, timeout) {
			continue
		}

		inspection := audit.InspectTLS(ctx, host, port, timeout)
		if inspection.Enabled {
			tlsChecks = append(tlsChecks, inspection)
		}
	}

	return probes, tlsChecks
}

// PrintPostureReport 以统一排版输出安全态势评估结果（供 audit 与 scan --audit 共用）。
func PrintPostureReport(report model.PostureReport) {
	utilities.Heading("安全态势摘要", report.Target)

	profilePairs := []utilities.KeyValue{
		{Key: "综合评级", Value: report.Summary.RiskLevel},
		{Key: "风险统计", Value: fmt.Sprintf("严重 %d · 高危 %d · 中危 %d · 低危 %d（共 %d 项）",
			report.Summary.Critical, report.Summary.High, report.Summary.Medium, report.Summary.Low, report.Summary.Total)},
	}

	if report.Manufacturer != "" {
		profilePairs = append(profilePairs, utilities.KeyValue{Key: "厂商", Value: report.Manufacturer})
	}
	if report.Model != "" {
		profilePairs = append(profilePairs, utilities.KeyValue{Key: "型号", Value: report.Model})
	}
	if report.Firmware != "" {
		profilePairs = append(profilePairs, utilities.KeyValue{Key: "固件", Value: report.Firmware})
	}
	if report.Banner != "" {
		profilePairs = append(profilePairs, utilities.KeyValue{Key: "横幅", Value: report.Banner})
	}

	utilities.Block(profilePairs, 2)

	if len(report.Findings) == 0 {
		utilities.Success("未检测到明显的配置缺陷或已收录高危 CVE 指纹")
		return
	}

	rows := make([][]string, 0, len(report.Findings))
	for _, finding := range report.Findings {
		rows = append(rows, []string{
			model.SeverityLabel(finding.Severity),
			finding.Category,
			finding.ID,
			finding.Title,
			utilities.Ellipsis(finding.Evidence, 52),
		})
	}

	utilities.Table("风险发现", []string{"等级", "分类", "编号", "标题", "依据"}, rows)

	if len(report.CVEMatches) > 0 {
		cveRows := make([][]string, 0, len(report.CVEMatches))
		for _, match := range report.CVEMatches {
			cveRows = append(cveRows, []string{
				match.Advisory.ID,
				model.SeverityLabel(match.Advisory.Severity),
				fmt.Sprintf("%.1f", match.Advisory.CVSS),
				match.Confidence,
				match.Advisory.Title,
			})
		}

		utilities.Table("被动 CVE 匹配（需核实补丁状态）", []string{"CVE", "等级", "CVSS", "置信度", "说明"}, cveRows)
	}

	utilities.Heading("修复建议", "")
	for index, finding := range report.Findings {
		utilities.Printf("  %d. [%s] %s：%s\n",
			index+1, model.SeverityLabel(finding.Severity), finding.ID, finding.Remediation)
	}
}
