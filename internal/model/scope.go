package model

// 授权边界与审计日志的数据结构定义。
//
// 授权边界落盘到 ~/.pwncamera/scope.yaml，审计日志按 JSONL 追加写入
// 指定的日志文件（默认 ~/.pwncamera/audit.jsonl），用于授权评估现场的
// 合规留痕与防误扫护栏。

// ScopeConfig 是本地持久化的授权边界配置（~/.pwncamera/scope.yaml）。
type ScopeConfig struct {
	Allowed   []string `yaml:"allowed"`
	Denied    []string `yaml:"denied,omitempty"`
	Note      string   `yaml:"note,omitempty"`
	UpdatedAt string   `yaml:"updated_at,omitempty"`
}

// AuditEntry 是一条 JSONL 审计日志记录。
//
// 每条记录对应一次目标校验、扫描/控制动作或 MCP 工具调用；
// 只记动作元数据与结果摘要，不记录明文口令，避免日志文件放大凭据泄露面。
type AuditEntry struct {
	Timestamp   string `json:"timestamp"`
	Source      string `json:"source"`
	Command     string `json:"command"`
	Action      string `json:"action,omitempty"`
	Target      string `json:"target,omitempty"`
	Status      string `json:"status"`
	Destructive bool   `json:"destructive,omitempty"`
	DurationMs  int64  `json:"duration_ms,omitempty"`
	Detail      string `json:"detail,omitempty"`
}
