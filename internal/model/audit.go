package model

// 安全态势评估与已知 CVE 被动匹配的数据结构。
//
// 所有评估均为非破坏性、只读检测：根据已枚举的厂商/型号/固件版本、
// 认证方式、匿名暴露面与 TLS 证书状态输出结构化风险清单，不执行任何漏洞利用。

// AuditSeverity 表示安全风险等级。
type AuditSeverity string

const (
	SeverityCritical AuditSeverity = "critical"
	SeverityHigh     AuditSeverity = "high"
	SeverityMedium   AuditSeverity = "medium"
	SeverityLow      AuditSeverity = "low"
	SeverityInfo     AuditSeverity = "info"
)

// SeverityLabel 返回风险等级的中文展示标签。
func SeverityLabel(severity AuditSeverity) string {
	switch severity {
	case SeverityCritical:
		return "严重"
	case SeverityHigh:
		return "高危"
	case SeverityMedium:
		return "中危"
	case SeverityLow:
		return "低危"
	case SeverityInfo:
		return "提示"
	default:
		return string(severity)
	}
}

// SeverityRank 返回用于排序的严重度权重（数值越大越严重）。
func SeverityRank(severity AuditSeverity) int {
	switch severity {
	case SeverityCritical:
		return 5
	case SeverityHigh:
		return 4
	case SeverityMedium:
		return 3
	case SeverityLow:
		return 2
	case SeverityInfo:
		return 1
	default:
		return 0
	}
}

// AuditFinding 是一条具体的安全风险发现。
type AuditFinding struct {
	ID          string        `json:"id"`
	Category    string        `json:"category"`
	Severity    AuditSeverity `json:"severity"`
	Title       string        `json:"title"`
	Evidence    string        `json:"evidence"`
	Remediation string        `json:"remediation"`
	CVE         string        `json:"cve,omitempty"`
	Confidence  string        `json:"confidence,omitempty"`
}

// TLSInspection 记录单个 HTTPS 端口的只读 TLS 握手检查结果。
type TLSInspection struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Enabled      bool   `json:"enabled"`
	Version      string `json:"version,omitempty"`
	WeakProtocol bool   `json:"weak_protocol,omitempty"`
	SelfSigned   bool   `json:"self_signed,omitempty"`
	Expired      bool   `json:"expired,omitempty"`
	NotYetValid  bool   `json:"not_yet_valid,omitempty"`
	NotAfter     string `json:"not_after,omitempty"`
	Subject      string `json:"subject,omitempty"`
	Issuer       string `json:"issuer,omitempty"`
	Error        string `json:"error,omitempty"`
}

// CveAdvisory 对应 internal/data/cve_advisories.yaml 中的单条漏洞情报。
type CveAdvisory struct {
	ID            string        `yaml:"id" json:"id"`
	Vendor        string        `yaml:"vendor" json:"vendor"`
	VendorAliases []string      `yaml:"vendor_aliases" json:"vendor_aliases,omitempty"`
	Models        []string      `yaml:"models" json:"models,omitempty"`
	AffectedMin   string        `yaml:"affected_min" json:"affected_min,omitempty"`
	AffectedMax   string        `yaml:"affected_max" json:"affected_max,omitempty"`
	VersionNote   string        `yaml:"version_note" json:"version_note,omitempty"`
	Severity      AuditSeverity `yaml:"severity" json:"severity"`
	CVSS          float64       `yaml:"cvss" json:"cvss"`
	Title         string        `yaml:"title" json:"title"`
	Summary       string        `yaml:"summary" json:"summary"`
	Remediation   string        `yaml:"remediation" json:"remediation"`
	Reference     string        `yaml:"reference" json:"reference,omitempty"`
}

// CveMatch 是一条命中目标指纹的被动 CVE 关联结论。
type CveMatch struct {
	Advisory   CveAdvisory `json:"advisory"`
	Confidence string      `json:"confidence"` // 已确认 / 潜在匹配
	Reason     string      `json:"reason"`
}

// PostureSummary 汇总各风险等级计数与综合评级。
type PostureSummary struct {
	Critical  int    `json:"critical"`
	High      int    `json:"high"`
	Medium    int    `json:"medium"`
	Low       int    `json:"low"`
	Info      int    `json:"info"`
	Total     int    `json:"total"`
	RiskLevel string `json:"risk_level"`
}

// PostureReport 是单目标的完整被动安全态势评估报告。
type PostureReport struct {
	Target       string          `json:"target"`
	ScannedAt    string          `json:"scanned_at"`
	Offline      bool            `json:"offline,omitempty"`
	Manufacturer string          `json:"manufacturer,omitempty"`
	Model        string          `json:"model,omitempty"`
	Firmware     string          `json:"firmware,omitempty"`
	Banner       string          `json:"banner,omitempty"`
	TLS          []TLSInspection `json:"tls,omitempty"`
	Findings     []AuditFinding  `json:"findings"`
	CVEMatches   []CveMatch      `json:"cve_matches"`
	Summary      PostureSummary  `json:"summary"`
}
