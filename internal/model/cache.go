package model

// 缓存文档结构，序列化到 ~/.pwncamera/cache/<host>.yaml。
// 用带 tag 的结构体而不是通用 map：字段名拼写受编译器约束，
// 读取端不必反复断言类型。

// CacheDocument 是单目标缓存文件的根节点。
type CacheDocument struct {
	Target CacheTarget `yaml:"target"`
	Onvif  CacheOnvif  `yaml:"onvif"`
	Rtsp   CacheRtsp   `yaml:"rtsp"`
}

// CacheTarget 记录目标的首次/最近出现时间，用于判断缓存是否过期。
type CacheTarget struct {
	Host      string `yaml:"host"`
	FirstSeen string `yaml:"first_seen"`
	LastSeen  string `yaml:"last_seen"`
}

// CacheOnvif 记录 ONVIF 认证结论与从中提取的流地址。
type CacheOnvif struct {
	Supported    bool       `yaml:"supported,omitempty"`
	Port         int        `yaml:"port,omitempty"`
	Auth         *CacheAuth `yaml:"auth,omitempty"`
	Manufacturer string     `yaml:"manufacturer,omitempty"`
	Streams      []string   `yaml:"streams,omitempty"`
}

// CacheRtsp 记录 RTSP 认证结论、通过验证的路径与通道枚举结果。
type CacheRtsp struct {
	Supported bool           `yaml:"supported,omitempty"`
	Port      int            `yaml:"port,omitempty"`
	Auth      *CacheAuth     `yaml:"auth,omitempty"`
	Path      string         `yaml:"path,omitempty"`
	Protocol  string         `yaml:"protocol,omitempty"`
	URL       string         `yaml:"url,omitempty"`
	Banner    *CacheBanner   `yaml:"banner,omitempty"`
	Channels  []CacheChannel `yaml:"channels,omitempty"`
}

// CacheAuth 是缓存里的凭据二元组。
type CacheAuth struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// CacheBanner 是缓存的 RTSP 横幅。
type CacheBanner struct {
	Port  int    `yaml:"port"`
	Value string `yaml:"value"`
}

// CacheChannel 是缓存里的一条通道记录。
type CacheChannel struct {
	Channel  int    `yaml:"channel"`
	Port     int    `yaml:"port,omitempty"`
	Path     string `yaml:"path,omitempty"`
	Protocol string `yaml:"protocol,omitempty"`
	URL      string `yaml:"url"`
}
