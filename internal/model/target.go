package model

// ExitCode 定义进程退出码语义：调用脚本靠它区分「没找到」（1）
// 与「用户中止」（2），不必去解析自然语言输出。
type ExitCode int

const (
	ExitSuccess ExitCode = 0
	ExitFailure ExitCode = 1
	ExitAbort   ExitCode = 2
)

// Result 承载一次工作流的结论，让调用方能先分支再决定退出码。
type Result struct {
	Ok       bool
	ExitCode ExitCode
}

// Target 是一个待测摄像头端点。Host 接受 IP、FQDN 或短主机名，
// Port 为 0 表示尚未确定（由探测阶段填充）。
type Target struct {
	Host     string
	Port     int
	Protocol string // tcp / udp，仅 RTSP 使用
}

// CredentialPair 是一条用户名/口令组合。空串是合法取值：
// 大量 IPC 出厂即允许匿名 RTSP 或 ONVIF 访问，因此空串是有效候选。
type CredentialPair struct {
	Username string
	Password string
}

// ScanOptions 汇总一次扫描的运行期开关，替代 Python 里到处传递的
// argparse.Namespace：Go 是静态类型，把 40 个散落的属性收进结构体
// 才能在编译期发现漏传，也让各函数签名可读。
type ScanOptions struct {
	Target string

	SkipOnvif bool
	SkipRtsp  bool
	OnvifPort int
	RtspPort  int

	OnvifUsername string
	OnvifPassword string
	Username      string
	Password      string

	ConnectionString string
	Protocol         string
	Timeout          int
	PortTimeout      int
	Vendor           string
	Threads          int
	RateLimit        float64
	Gentle           bool
	LockoutThreshold int

	Banner       bool
	MultiChannel bool
	Legacy       bool
	Record       string
	Snapshot     string
	NoVideo      bool

	NoCache    bool
	Fresh      bool
	ClearCache bool

	SkipReachability bool
	Audit            bool
	ListVendors      bool
	CheckUpdates     bool
	Update           bool

	// ONVIF 动作：同一时刻只允许一个，互斥校验在函数层完成。
	Reboot   bool
	Reset    bool
	Deface   string
	Undeface bool
	Shell    bool
	Move     []PtzMove
}

// HasOnvifAction 判定本次运行是否属于「只做 ONVIF 动作、不扫 RTSP」的模式。
// 收敛成单点判断，避免在多个调用处各写一遍长 or 表达式。
func (o *ScanOptions) HasOnvifAction() bool {
	return o.Reboot || o.Reset || o.Deface != "" || o.Undeface || o.Shell || len(o.Move) > 0
}
