package model

// CredentialSet 是知识库里成对出现的用户名/口令清单。
type CredentialSet struct {
	Usernames []string `yaml:"usernames"`
	Passwords []string `yaml:"passwords"`
}

// VendorPaths 按传输协议分开存放候选路径：部分厂商的 UDP 路径与
// TCP 路径并不通用，混在一起会放大无效组合。
type VendorPaths struct {
	TCP []string `yaml:"tcp"`
	UDP []string `yaml:"udp"`
}

// RtspVendor 是 RTSP 知识库里的单个厂商档案。
// Banners 用于从 Server 头反推厂商，Paths 是连接串候选，
// Creds 是该厂商出厂常见的账号口令。
type RtspVendor struct {
	Name    string        `yaml:"name"`
	Banners []string      `yaml:"banners"`
	Paths   VendorPaths   `yaml:"paths"`
	Creds   CredentialSet `yaml:"creds"`
}

// RtspKnowledgeBase 对应 data/rtsp.yaml：端口表、通用路径、通用口令
// 以及 460+ 厂商档案。
type RtspKnowledgeBase struct {
	Ports       []int         `yaml:"ports"`
	CommonPaths []string      `yaml:"common_paths"`
	CommonCreds CredentialSet `yaml:"common_creds"`
	Vendors     []RtspVendor  `yaml:"vendors"`
}

// RtspAttempt 是一次具体的 RTSP 探测目标：把 host/port/path/凭据/
// 传输协议压平成可直接拨号的 URL，便于在并发池里传递与去重。
type RtspAttempt struct {
	Host     string
	Port     int
	Path     string
	Username string
	Password string
	Protocol string
	URL      string
}

// RtspProbeResult 是单次 DESCRIBE 的结论。四个布尔位分别对应
// 「凭据对不对」「路径存不存在」「流能不能播」，避免上层反复解析状态码。
type RtspProbeResult struct {
	URL              string
	StatusCode       int
	Reason           string
	AuthScheme       string
	CredentialsValid bool
	PathValid        bool
	StreamAvailable  bool
	Error            string
}

// RtspChannel 是某个通道号与对应探测目标的绑定关系。
type RtspChannel struct {
	Channel int
	Attempt RtspAttempt
}

// RtspBruteforceStats 汇总一轮爆破的分布，失败时能立刻区分
// 「口令全错」与「路径全错」——两者的下一步动作完全不同。
type RtspBruteforceStats struct {
	Attempted   int
	AuthFailed  int
	InvalidPath int
	Errors      int
}

// RtspBanner 记录端口上的 Server 头横幅。
type RtspBanner struct {
	Port  int
	Value string
}
