package constants

import (
	"github.com/ctkqiang/pwncamera/internal/model"
	"log/slog"
)

// 程序身份信息。仓库地址是发布通道的一部分（update 依赖它查询
// GitHub Releases），二进制名 pwncamera 与仓库 PwnCamera 对齐。
const (
	TOOL_NAME = "pwncamera"
	REPO      = "https://github.com/ctkqiang/PwnCamera"

	// MODULE_PATH 是 go install 用的模块路径（不带协议前缀）。
	MODULE_PATH = "github.com/ctkqiang/pwncamera"
)

const (
	// PID 文件与运行期目录：rc 脚本与 `pwncamera cache` 共用同一路径，
	// 避免把缓存散落在当前工作目录（安全工具常被 cd 到任意目录运行）。
	CONFIG_DIR_NAME     = ".pwncamera"
	CACHE_DIR_NAME      = "cache"
	RECORD_DIR_NAME     = "recordings"
	SNAP_DIR_NAME       = "snapshots"
	REPORT_DIR_NAME     = "reports"
	SCOPE_FILE_NAME     = "scope.yaml"
	AUDIT_LOG_FILE_NAME = "audit.jsonl"

	// 缓存与配置文件权限：凭据属于敏感数据，0750/0600 只留属主可读，
	// 避免同机其他用户翻到摄像头口令。
	DIR_PERMISSION  = 0o750
	FILE_PERMISSION = 0o600
)

// ANSI 颜色。与 wifisec 同一套取值，输出风格保持一致。
const (
	ColorReset   = "\033[0m"
	ColorBold    = "\033[1m"
	ColorDim     = "\033[2m"
	ColorGray    = "\033[90m"
	ColorBlue    = "\033[34m"
	ColorCyan    = "\033[36m"
	ColorGreen   = "\033[32m"
	ColorYellow  = "\033[33m"
	ColorRed     = "\033[31m"
	ColorMagenta = "\033[35m"
	ColorWhite   = "\033[37m"
	// ColorInverse 反显前景与背景，用于高亮状态行。
	ColorInverse = "\033[7m"
)

const (
	LevelVerbose = slog.LevelDebug - 4
	LevelDebug   = slog.LevelDebug
	LevelInfo    = slog.LevelInfo
	LevelWarn    = slog.LevelWarn
	LevelError   = slog.LevelError
)

// 网络默认参数：ONVIF 单次尝试 3.5s 足够内网家用摄像头应答，
// RTSP 端口探测 5s、流探测 10s 兼顾 NAT 后的目标。
const (
	ONVIF_ATTEMPT_TIMEOUT = 3.5 // 秒
	ONVIF_PROBE_TIMEOUT   = 1.5 // 秒
	// ONVIF_DISCOVERY_TIMEOUT 是单轮组播监听窗口（秒）。
	// 绝大多数设备在收到探针后 1 秒内回应，3 秒足够覆盖慢设备，
	// 又不至于让「没有设备」的现场等太久。
	ONVIF_DISCOVERY_TIMEOUT = 3

	RTSP_PORT_TIMEOUT   = 5   // 秒
	RTSP_STREAM_TIMEOUT = 10  // 秒
	RTSP_SOCKET_POLL    = 200 // 毫秒，协作取消的轮询粒度

	PORT_DIAL_TIMEOUT = 1 // 秒，TCP 端口存活判定

	DEFAULT_THREADS = 1
)

// ONVIF 常量。路径表按现场设备覆盖率从高到低排列：绝大多数 IPC 把
// device_service 挂在 /onvif/device_service，少量老固件直接在 /device_service。
const (
	ONVIF_DISCOVERY_ADDR = "239.255.255.250:3702"
	ONVIF_DEVICE_PATH    = "/onvif/device_service"
	ONVIF_MEDIA_PATH     = "/onvif/media_service"
	ONVIF_PTZ_PATH       = "/onvif/ptz_service"
	ONVIF_IMAGING_PATH   = "/onvif/imaging_service"
	ONVIF_SCOPE_PREFIX   = "onvif://www.onvif.org/"

	ONVIF_SOAP_ENVELOPE_NS = "http://www.w3.org/2003/05/soap-envelope"
	ONVIF_DEVICE_NS        = "http://www.onvif.org/ver10/device/wsdl"
	ONVIF_MEDIA_NS         = "http://www.onvif.org/ver10/media/wsdl"
	ONVIF_PTZ_NS           = "http://www.onvif.org/ver20/ptz/wsdl"
	ONVIF_SCHEMA_NS        = "http://www.onvif.org/ver10/schema"
)

// RTSP 常量。端口优先级：先试 554/8554 这类事实标准端口，再扫知识库
// 其余端口，能把最常见的成功路径提前到前几秒。
var (
	RTSP_PRIORITY_PORTS    = []int{554, 8554, 5544, 8555, 10554, 5554, 1554, 7070, 1935}
	RTSP_CHANNEL_PROBES    = []int{1, 2, 101, 102}
	RTSP_SENTINEL_CHANNELS = []int{1337, 31337, 65535}
)

var DeveloperMetadata = model.Developer{
	Id:           nil,
	Name:         "钟智强",
	Organisation: "哪吒网络安全",
	Email:        "johnmelodymel@qq.com",
	Weixin:       "ctkqiang",
	Version:      EffectiveVersion(),
	ProjectUrl:   "https://github.com/ctkqiang/PwnCamera.git",
}
