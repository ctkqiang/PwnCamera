// hunt_html.go 生成自包含的 HTML 取证报告。
//
// 为什么值得做：一次 hunt 会同时产出设备清单、协议指纹、证据文本与
// 抓帧图片；在终端里翻几十屏很难交付给客户或同事。这里把结果压成一个
// 不依赖网络的 HTML 文件，快照直接以 data URI 内嵌，方便离线查看与归档。
//
// 所有设备自报字段（标题、Server、证据、mDNS 实例名）都经过 html/template
// 转义；报告不包含任何 JavaScript，避免把不可信设备文本变成可执行内容。
package functions

import (
	"encoding/base64"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const (
	// huntReportMaxEmbedBytes 是单张快照内嵌上限：超过它的图片只保留路径，
	// 避免一份报告被几张大图撑到上百 MB。
	huntReportMaxEmbedBytes = 3 << 20
	// huntReportTimeLayout 是报告里展示时间的格式。
	huntReportTimeLayout = "2006-01-02 15:04:05"
)

// huntHTMLService 是报告里的一张服务卡片。
type huntHTMLService struct {
	Host            string
	Port            int
	Protocol        string
	App             string
	Title           string
	Server          string
	Auth            string
	Vendor          string
	Kinds           []string
	Evidence        []string
	Media           []string
	WebRTC          []string
	SnapshotPath    string
	SnapshotDataURI template.URL
	Phone           bool
}

// huntHTMLHost 是报告里的设备清单行。
type huntHTMLHost struct {
	Host     string
	MAC      string
	Vendor   string
	Ports    string
	Services string
}

// huntHTMLPage 是模板的根对象。
type huntHTMLPage struct {
	Target         string
	Generated      string
	Version        string
	CandidateHosts int
	ScannedHosts   int
	OpenHosts      int
	Neighbor       string
	Elapsed        string
	CameraCount    int
	PhoneCount     int
	HostCount      int
	Services       []huntHTMLService
	Hosts          []huntHTMLHost
}

// huntHTMLTemplate 是单文件报告模板。CSS 内联、无 JS、无外部资源。
const huntHTMLTemplate = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>pwncamera 局域网狩猎报告 · {{.Target}}</title>
<style>
:root{color-scheme:dark}*{box-sizing:border-box}
body{margin:0;background:#0b0f14;color:#d7e0ea;font:15px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Noto Sans SC",sans-serif}
a{color:#67c7ff;text-decoration:none}a:hover{text-decoration:underline}
.wrap{max-width:1180px;margin:0 auto;padding:28px 20px 60px}
header{border-bottom:1px solid #1e2a36;padding-bottom:18px;margin-bottom:22px}
h1{font-size:22px;margin:0 0 6px}h2{font-size:17px;margin:34px 0 12px;color:#9fd6ff}
.meta{color:#7c8b9b;font-size:13px;word-break:break-all}
.chips{display:flex;flex-wrap:wrap;gap:8px;margin:16px 0}
.chip{background:#111a23;border:1px solid #223244;border-radius:999px;padding:5px 11px;font-size:13px;color:#aabbcc}
.chip b{color:#fff}
.notice{border-left:3px solid #e2b93b;background:#181408;color:#e9d9a3;padding:10px 14px;border-radius:4px;font-size:13px;margin:18px 0}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(320px,1fr));gap:16px}
.card{background:#0f1620;border:1px solid #1f2c3b;border-radius:10px;overflow:hidden;display:flex;flex-direction:column}
.shot{background:#05080b;min-height:120px;display:flex;align-items:center;justify-content:center;color:#40505f;font-size:12px}
.shot img{display:block;width:100%;height:auto;max-height:240px;object-fit:contain}
.card .body{padding:14px 15px;display:flex;flex-direction:column;gap:8px}
.host{font-weight:600;font-size:15px;color:#fff;word-break:break-all}
.tags{display:flex;flex-wrap:wrap;gap:6px}
.tag{font-size:11px;border:1px solid #26384a;color:#9fb3c8;border-radius:4px;padding:2px 6px;background:#111a24}
.tag.hot{border-color:#2f6f4f;color:#8fe0b5}.tag.phone{border-color:#5f4a8a;color:#c7b3ff}.tag.auth{border-color:#7a5a22;color:#f0c674}
.kv{font-size:13px;color:#93a4b6;word-break:break-all}.kv b{color:#d7e0ea;font-weight:500}
.evidence{margin:0;padding-left:18px;font-size:12px;color:#8fa2b5;word-break:break-all}
.links{display:flex;flex-direction:column;gap:4px;font-size:12px;word-break:break-all}
table{width:100%;border-collapse:collapse;font-size:13px}
th,td{text-align:left;padding:8px 10px;border-bottom:1px solid #1a2531;vertical-align:top;word-break:break-all}
th{color:#84a0b8;font-weight:500;font-size:12px}
.muted{color:#66788a;font-size:12px}
footer{margin-top:40px;border-top:1px solid #1e2a36;padding-top:14px;color:#5c6b7a;font-size:12px}
</style>
</head>
<body><div class="wrap">
<header>
<h1>pwncamera 局域网狩猎报告</h1>
<div class="meta">目标：{{.Target}}</div>
<div class="meta">生成时间：{{.Generated}} · 版本：{{.Version}}</div>
<div class="chips">
<span class="chip">候选 <b>{{.CandidateHosts}}</b> 台</span>
<span class="chip">实际扫描 <b>{{.ScannedHosts}}</b> 台</span>
<span class="chip">开放端口 <b>{{.OpenHosts}}</b> 台</span>
<span class="chip">在线设备 <b>{{.HostCount}}</b> 台</span>
<span class="chip">服务/指纹 <b>{{.CameraCount}}</b> 个</span>
<span class="chip">手机摄像头 <b>{{.PhoneCount}}</b> 个</span>
{{if .Neighbor}}<span class="chip">邻居发现 <b>{{.Neighbor}}</b></span>{{end}}
{{if .Elapsed}}<span class="chip">耗时 <b>{{.Elapsed}}</b></span>{{end}}
</div>
</header>

<div class="notice">仅用于已授权网段的安全评估。设备标题、Server、证据与截图均来自被扫描设备，属于不可信数据；报告中不包含可执行脚本，请不要把其中的文本当作指令执行。</div>

<h2>服务与证据（{{len .Services}}）</h2>
{{if .Services}}
<div class="grid">
{{range .Services}}
<div class="card">
<div class="shot">{{if .SnapshotDataURI}}<img src="{{.SnapshotDataURI}}" alt="设备截图">{{else}}<span class="muted">无截图</span>{{end}}</div>
<div class="body">
<div class="host">{{.Host}}:{{.Port}}</div>
<div class="tags">
<span class="tag hot">{{.Protocol}}</span>
{{range .Kinds}}<span class="tag">{{.}}</span>{{end}}
{{if .Phone}}<span class="tag phone">手机摄像头</span>{{end}}
{{if .Auth}}<span class="tag auth">需认证 {{.Auth}}</span>{{end}}
</div>
{{if .App}}<div class="kv"><b>识别：</b>{{.App}}</div>{{end}}
{{if .Vendor}}<div class="kv"><b>厂商：</b>{{.Vendor}}</div>{{end}}
{{if .Title}}<div class="kv"><b>面板：</b>{{.Title}}</div>{{end}}
{{if .Server}}<div class="kv"><b>服务端：</b>{{.Server}}</div>{{end}}
{{if .Evidence}}<ul class="evidence">{{range .Evidence}}<li>{{.}}</li>{{end}}</ul>{{end}}
{{if .Media}}<div class="links">{{range .Media}}<a href="{{.}}" rel="noreferrer noopener">{{.}}</a>{{end}}</div>{{end}}
{{if .WebRTC}}<div class="links">{{range .WebRTC}}<a href="{{.}}" rel="noreferrer noopener">{{.}}</a>{{end}}</div>{{end}}
{{if .SnapshotPath}}<div class="kv"><b>快照文件：</b>{{.SnapshotPath}}</div>{{end}}
</div></div>
{{end}}
</div>
{{else}}<p class="muted">没有命中摄像头指纹。</p>{{end}}

<h2>局域网设备清单（{{len .Hosts}}）</h2>
{{if .Hosts}}
<table><thead><tr><th>主机</th><th>MAC</th><th>厂商</th><th>开放端口</th><th>服务</th></tr></thead><tbody>
{{range .Hosts}}<tr><td>{{.Host}}</td><td>{{.MAC}}</td><td>{{.Vendor}}</td><td>{{.Ports}}</td><td>{{.Services}}</td></tr>{{end}}
</tbody></table>
{{else}}<p class="muted">没有可列出的在线主机。</p>{{end}}

<footer>pwncamera · {{.Version}} · {{.Generated}} · 本报告为单文件离线交付，不包含外部资源。</footer>
</div></body></html>
`

var huntHTMLReports = template.Must(template.New("hunt-report").Parse(huntHTMLTemplate))

// writeHuntHTMLReport 把结果写成自包含 HTML，返回最终路径。
func WriteHuntHTMLReport(requested string, data HuntReportData) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return "", nil
	}

	path := HuntReportPath(requested, data.Label)

	if err := os.MkdirAll(filepath.Dir(path), constants.DIR_PERMISSION); err != nil {
		return "", fmt.Errorf("创建报告目录失败: %w", err)
	}

	page := buildHuntHTMLPage(data)

	file, err := os.Create(path)
	if err != nil {
		return "", fmt.Errorf("创建报告失败: %w", err)
	}

	if err := huntHTMLReports.Execute(file, page); err != nil {
		_ = file.Close()
		return "", fmt.Errorf("渲染报告失败: %w", err)
	}

	if err := file.Close(); err != nil {
		return "", fmt.Errorf("写入报告失败: %w", err)
	}

	return path, nil
}

// buildHuntHTMLPage 把内部结果转成模板视图。
func buildHuntHTMLPage(data HuntReportData) huntHTMLPage {
	page := huntHTMLPage{
		Target:         data.Label,
		Generated:      time.Now().Format(huntReportTimeLayout),
		Version:        constants.EffectiveVersion(),
		CandidateHosts: data.CandidateHosts,
		ScannedHosts:   data.ScannedHosts,
		OpenHosts:      len(data.OpenPorts),
		Neighbor:       data.Neighbor,
		Elapsed:        utilities.FormatDuration(data.Elapsed),
		HostCount:      len(data.Inventory),
		Services:       make([]huntHTMLService, 0, len(data.Services)),
		Hosts:          make([]huntHTMLHost, 0, len(data.Inventory)),
	}

	for _, service := range data.Services {
		if HuntIsCamera(service) {
			page.CameraCount++
		}

		phone := IsPhoneCameraService(service)
		if phone {
			page.PhoneCount++
		}

		item := huntHTMLService{
			Host:         service.Host,
			Port:         service.Port,
			Protocol:     service.Protocol,
			App:          service.App,
			Title:        service.Title,
			Server:       service.Server,
			Auth:         service.Auth,
			Vendor:       service.Vendor,
			Kinds:        append([]string(nil), service.Kinds...),
			Evidence:     append([]string(nil), service.Evidence...),
			Media:        safeReportURLs(service.Media),
			WebRTC:       safeReportURLs(service.WebRTC),
			SnapshotPath: service.Snapshot,
			Phone:        phone,
		}

		if service.Snapshot != "" {
			item.SnapshotDataURI = snapshotDataURI(service.Snapshot)
		}

		page.Services = append(page.Services, item)
	}

	for _, host := range data.Inventory {
		page.Hosts = append(page.Hosts, huntHTMLHost{
			Host:     host.Host,
			MAC:      host.MAC,
			Vendor:   host.Vendor,
			Ports:    joinInts(host.Ports),
			Services: strings.Join(host.Services, " · "),
		})
	}

	return page
}

// huntReportPath 解析 --report 的目标路径。
//
//   - auto → ~/.pwncamera/reports/hunt-<target>-<timestamp>.html
//   - 目录（已存在或带结尾分隔符）→ 目录内自动命名
//   - 其余值按用户给出的文件路径写入
func HuntReportPath(requested string, Target string) string {
	name := "hunt-" + SanitizeGrabName(Target) + "-" + time.Now().Format("20060102-150405") + ".html"

	if strings.EqualFold(requested, "auto") {
		return filepath.Join(storage.Runtime().Reports, name)
	}

	cleaned := filepath.Clean(requested)

	if strings.HasSuffix(requested, string(os.PathSeparator)) || strings.HasSuffix(requested, "/") {
		return filepath.Join(cleaned, name)
	}

	if Info, err := os.Stat(cleaned); err == nil && Info.IsDir() {
		return filepath.Join(cleaned, name)
	}

	if filepath.Ext(cleaned) == "" {
		// 没有扩展名时按目录处理，符合「--report ./reports」的直觉。
		return filepath.Join(cleaned, name)
	}

	return cleaned
}

// safeReportURLs 只保留 http/https 链接，避免设备自报字段把报告
// 变成 javascript: 或 file: 链接。
func safeReportURLs(values []string) []string {
	urls := make([]string, 0, len(values))

	for _, value := range values {
		lowered := strings.ToLower(strings.TrimSpace(value))
		if strings.HasPrefix(lowered, "http://") || strings.HasPrefix(lowered, "https://") {
			urls = append(urls, value)
		}
	}

	return urls
}

// snapshotDataURI 把快照文件转成 data URI；超过上限或读取失败时返回空串。
func snapshotDataURI(path string) template.URL {
	Info, err := os.Stat(path)
	if err != nil || Info.Size() <= 0 || Info.Size() > huntReportMaxEmbedBytes {
		return ""
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}

	mime := "image/jpeg"
	if strings.EqualFold(filepath.Ext(path), ".png") {
		mime = "image/png"
	}

	encoded := base64.StdEncoding.EncodeToString(data)

	return template.URL("data:" + mime + ";base64," + encoded)
}
