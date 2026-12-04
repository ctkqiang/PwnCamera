// signatures.go 存放 HTTP(S) 摄像头指纹表：已知端点、应用特征与端口提示。
//
// 这些表是启发式的，不是协议规范：手机端 IP 摄像头 App、MJPEG 网页流、
// ESP32 摄像头、WebRTC 网关都没有统一的发现协议，只能按「面板特征 +
// 已知端点 + 应答形态」猜。猜错时宁可少报，也不要把普通路由器当成摄像头。
package httpcam

// 服务类型。hunt 输出、JSON 字段与文档共用这些字符串，新增时同步
// README / man hunt / 文档站。
const (
	// KindPanel 是能打开的网页面板（可能是摄像头，也可能只是登录页）。
	KindPanel = "panel"
	// KindMJPEG 是多部分 MJPEG 视频流。
	KindMJPEG = "mjpeg"
	// KindSnapshot 是返回单帧图片的抓拍端点。
	KindSnapshot = "snapshot"
	// KindTelemetry 是 JSON 遥测/设备信息端点。
	KindTelemetry = "telemetry"
	// KindONVIF 是 ONVIF 服务入口。
	KindONVIF = "onvif"
	// KindWebRTC 是 WebRTC 信令端点（WHEP/WHIP 或网关 API）。
	KindWebRTC = "webrtc"
)

// endpoint 是一条待探测的已知路径。
type endpoint struct {
	path string
	kind string
	note string
	// jsonApp 表示这个端点返回 JSON 时可确认的应用。
	jsonApp string
}

// endpoints 按「代价从低到高」排序：先问 JSON / 信令 / ONVIF，
// 最后才碰 MJPEG 与抓拍——流式端点即使只读几 KB 也可能占用
// 一个完整的请求超时，不能排在最前面拖慢整轮扫描。
var endpoints = []endpoint{
	{path: "/onvif/device_service", kind: KindONVIF, note: "ONVIF 服务入口"},
	{path: "/janus/info", kind: KindWebRTC, note: "Janus WebRTC 服务", jsonApp: "Janus（WebRTC 网关）"},
	{path: "/api/streams", kind: KindWebRTC, note: "go2rtc 流列表", jsonApp: "go2rtc（WebRTC 网关）"},
	{path: "/v3/paths/list", kind: KindWebRTC, note: "MediaMTX 路径列表", jsonApp: "MediaMTX（WebRTC 网关）"},
	{path: "/whep", kind: KindWebRTC, note: "WHEP 信令"},
	{path: "/whip", kind: KindWebRTC, note: "WHIP 信令"},
	{path: "/sensors.json", kind: KindTelemetry, note: "传感器遥测", jsonApp: "IP Webcam（Android 摄像头应用）"},
	{path: "/info.json", kind: KindTelemetry, note: "设备信息 JSON"},
	{path: "/status.json", kind: KindTelemetry, note: "设备状态 JSON"},
	{path: "/settings.json", kind: KindTelemetry, note: "设备设置 JSON"},
	{path: "/video", kind: KindMJPEG, note: "MJPEG 流"},
	{path: "/mjpeg", kind: KindMJPEG, note: "MJPEG 流"},
	{path: "/stream", kind: KindMJPEG, note: "MJPEG 流"},
	{path: "/videostream.cgi", kind: KindMJPEG, note: "MJPEG 流"},
	{path: "/cgi-bin/mjpeg", kind: KindMJPEG, note: "MJPEG 流"},
	{path: "/axis-cgi/mjpg/video.cgi", kind: KindMJPEG, note: "MJPEG 流"},
	{path: "/shot.jpg", kind: KindSnapshot, note: "单帧抓拍"},
	{path: "/snapshot.jpg", kind: KindSnapshot, note: "单帧抓拍"},
	{path: "/image.jpg", kind: KindSnapshot, note: "单帧抓拍"},
	{path: "/capture", kind: KindSnapshot, note: "单帧抓拍"},
	{path: "/tmpfs/auto.jpg", kind: KindSnapshot, note: "单帧抓拍"},
}

// appPattern 把面板特征映射到具体应用/服务端。
type appPattern struct {
	// needle 是全部小写化的匹配串。
	needle string
	app    string
}

// appPatterns 只匹配「足够具体」的名字：通用词（camera、摄像）留给
// genericTitleMarkers，避免把提到摄像头的路由器管理页当成摄像头。
var appPatterns = []appPattern{
	{needle: "ip webcam", app: "IP Webcam（Android 摄像头应用）"},
	{needle: "droidcam", app: "DroidCam（Android 摄像头应用）"},
	{needle: "iriun", app: "Iriun Webcam（手机摄像头应用）"},
	{needle: "epoccam", app: "EpocCam（手机摄像头应用）"},
	{needle: "reincubate", app: "Camo（手机摄像头应用）"},
	{needle: "camo studio", app: "Camo（手机摄像头应用）"},
	{needle: "camerafi", app: "CameraFi（手机摄像头应用）"},
	{needle: "usb camera", app: "USB Camera（手机端摄像头应用）"},
	{needle: "go2rtc", app: "go2rtc（WebRTC 网关）"},
	{needle: "mediamtx", app: "MediaMTX（WebRTC 网关）"},
	{needle: "rtsp-simple-server", app: "MediaMTX（WebRTC 网关）"},
	{needle: "janus", app: "Janus（WebRTC 网关）"},
	{needle: "esp32", app: "ESP32 摄像头"},
	{needle: "esp8266", app: "ESP8266 摄像头"},
	{needle: "webcamxp", app: "webcamXP（摄像头服务端）"},
	{needle: "yawcam", app: "Yawcam（摄像头服务端）"},
	{needle: "blueiris", app: "Blue Iris（NVR）"},
	{needle: "blue iris", app: "Blue Iris（NVR）"},
	{needle: "agent dvr", app: "Agent DVR（NVR）"},
}

// genericTitleMarkers 是「标题里出现就值得看一眼」的通用词。
// 只用于面板标题（不含响应正文），并统一标注为「通用面板」——
// 它只能说明「可能」，真正的结论要落在端点证据上。
var genericTitleMarkers = []string{
	"ip camera",
	"network camera",
	"camera server",
	"webcam",
	"phone camera",
	"mobile camera",
	"摄像头",
	"摄像机",
	"监控",
}

// rtspPortHints 是值得发 RTSP OPTIONS 的端口：除标准 554 外，
// 常见变体集中在这个集合里，避免对每个开放端口都做 RTSP 探测。
var rtspPortHints = map[int]bool{
	554:   true,
	555:   true,
	1554:  true,
	5554:  true,
	8554:  true,
	8555:  true,
	10554: true,
}

// IsRTSPPortHint 报告端口是否值得做 RTSP 探测（供 hunt 层调用）。
func IsRTSPPortHint(port int) bool {
	return rtspPortHints[port]
}

// IsMediaMTXWebRTCPort 返回 MediaMTX 默认的 WebRTC 监听端口。
// MediaMTX 的 API 在 9997，WebRTC/WHEP 在 8889，两个端口是分开的。
func IsMediaMTXWebRTCPort(port int) bool {
	return port == 8889
}

// IsDroidCamPort 判断端口是否为 DroidCam 的默认控制端口。
// DroidCam 走自定义 TCP 协议，不是 HTTP，因此单独识别。
func IsDroidCamPort(port int) bool {
	return port == 4747
}

// IsONVIFPort 判断端口是否属于 ONVIF 知识库的常见端口集合。
// 由 hunt 层把知识库端口传进来，这里只做集合查询。
func IsONVIFPort(port int, known []int) bool {
	for _, candidate := range known {
		if candidate == port {
			return true
		}
	}

	return false
}
