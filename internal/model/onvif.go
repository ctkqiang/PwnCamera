package model

// OnvifKnowledgeBase 是 ONVIF 弱口令知识库：端口、用户名、口令三张表。
// 与 data/onvif_common.yaml 的字段一一对应。
type OnvifKnowledgeBase struct {
	Ports     []int    `yaml:"ports"`
	Usernames []string `yaml:"usernames"`
	Passwords []string `yaml:"passwords"`
}

// OnvifAuth 是一次成功的 ONVIF 认证上下文。Port 决定后续 SOAP 请求
// 打向哪个端口——同一台设备常同时开 80 与 8000，只有认证通过的那个可用。
type OnvifAuth struct {
	Host     string
	Port     int
	Username string
	Password string
	UseHTTPS bool
}

// OnvifSession 是探测阶段的完整产物：命中的客户端凭据、响应端口集合，
// 以及从设备能力里取到的服务地址。
type OnvifSession struct {
	Auth            *OnvifAuth
	ResponsivePorts []int
	DeviceService   string
	MediaService    string
	PtzService      string
	ImagingService  string
}

// DeviceInformation 对应 ONVIF GetDeviceInformation 的返回体。
type DeviceInformation struct {
	Manufacturer string
	Model        string
	Firmware     string
	Serial       string
	HardwareId   string
}

// OnvifUser 对应 ONVIF GetUsers 的单个条目。部分固件会把口令
// 以明文返回——这正是该类漏洞的价值所在，原样保留不做遮蔽。
type OnvifUser struct {
	Username string
	Password string
	Level    string
}

// NetworkSettings 汇总 GetHostname/GetDNS/GetNTP 等零散调用，
// 每项都可能为空，用结构体而非 map 以免拼错键名。
type NetworkSettings struct {
	Hostname  string
	Gateway   string
	DNS       string
	NTP       string
	Protocols string
}

// MediaProfile 对应 ONVIF GetProfiles 的单条 profile。
type MediaProfile struct {
	Token      string
	Name       string
	Encoding   string
	Resolution string
}

// SnapshotURI 对应 GetSnapshotUri 的结果，按 profile 归组。
type SnapshotURI struct {
	Profile string
	Token   string
	URI     string
}

// OnvifInterface 对应 GetNetworkInterfaces 的单块网卡。
type OnvifInterface struct {
	Name string
	MAC  string
	IPv4 string
	Type string
}

// DiscoveryDevice 是 WS-Discovery 的解析结果。Scopes 保留原始字符串，
// 由上层按 onvif:// 前缀拆分——厂商字段命名在不同固件上并不统一。
type DiscoveryDevice struct {
	Host               string
	Port               int
	UseHTTPS           bool
	Types              []string
	Scopes             []string
	XAddrs             []string
	DiscoveryInterface string
	// SourceAddress 是应答报文的源 IP。WS-Discovery 的 XAddr 偶尔会写
	// 设备自己认为的地址（NAT/多网口场景下与真实源不一致），保留源 IP
	// 便于排障。
	SourceAddress string
}

// OnvifScopeInfo 是从 scopes 提取出的可读信息。
type OnvifScopeInfo struct {
	Manufacturer string
	Name         string
	Hardware     string
	MAC          string
	Country      string
	Profiles     string
	Capabilities string
	Other        string
}

// PtzMove 是 `--move DIRECTION,DURATION` 的解析结果。
type PtzMove struct {
	Direction string
	Duration  float64
}

// PtzPosition 是 PTZ GetStatus 读到的归一化坐标，缺失值为 nil。
type PtzPosition struct {
	Pan  *float64
	Tilt *float64
}

// OnvifCapabilities 描述设备暴露了哪些可滥用能力，
// 让「reboot 支持与否」在动手前就能判断，而不是等失败。
type OnvifCapabilities struct {
	Ptz          bool
	Osd          bool
	OsdDeface    bool
	Imaging      bool
	FactoryReset bool
}
