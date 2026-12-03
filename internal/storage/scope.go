// scope.go 实现授权边界（白名单/排除规则）的解析、持久化与目标校验。
//
// 优先级从高到低：命令行 --scope > 环境变量 PWNCAMERA_SCOPE >
// 本地配置文件 ~/.pwncamera/scope.yaml。三者均未设置时不启用边界限制，
// 保持既有单目标/局域网命令的开箱即用体验；一旦启用，任何越界目标
// 在发起网络请求之前就会被硬拦截。
package storage

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
)

// ErrOutOfScope 表示目标不在当前授权边界内。
var ErrOutOfScope = errors.New("目标超出授权范围")

// scopeRule 是一条解析后的授权规则（CIDR、单 IP 或主机名模式）。
type scopeRule struct {
	raw     string
	ip      net.IP
	network *net.IPNet
	host    string
	wild    bool
}

// ScopePolicy 是生效中的授权边界策略。
type ScopePolicy struct {
	Source  string
	Allowed []scopeRule
	Denied  []scopeRule
	Note    string
}

var (
	activeScopeMu sync.RWMutex
	activeScope   *ScopePolicy
)

// SetActiveScope 设置进程当前生效的授权边界；传 nil 表示解除限制。
func SetActiveScope(policy *ScopePolicy) {
	activeScopeMu.Lock()
	activeScope = policy
	activeScopeMu.Unlock()
}

// ActiveScope 返回当前生效的授权边界；未配置时返回 nil。
func ActiveScope() *ScopePolicy {
	activeScopeMu.RLock()
	defer activeScopeMu.RUnlock()

	return activeScope
}

// ResolveActiveScope 按「CLI > 环境变量 > 本地 scope.yaml」顺序加载授权边界。
func ResolveActiveScope(cliSpec string) (*ScopePolicy, error) {
	if trimmed := strings.TrimSpace(cliSpec); trimmed != "" {
		return ParseScopeSpec(trimmed, "命令行 --scope")
	}

	if envSpec := strings.TrimSpace(os.Getenv("PWNCAMERA_SCOPE")); envSpec != "" {
		return ParseScopeSpec(envSpec, "环境变量 PWNCAMERA_SCOPE")
	}

	config, err := LoadScopeConfig()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}

		return nil, fmt.Errorf("读取授权边界配置失败: %w", err)
	}

	if config == nil || (len(config.Allowed) == 0 && len(config.Denied) == 0) {
		return nil, nil
	}

	return BuildScopePolicy(config, ScopePath())
}

// ParseScopeSpec 解析逗号/分号分隔的边界表达式。
//
// 语法示例：
//   - "192.168.1.0/24"
//   - "192.168.1.0/24,10.0.0.10,!192.168.1.1"
//   - "cam01.local,*.lab.local"
//
// 以 "!" 开头的条目视为排除规则；排除规则始终优先于允许规则。
func ParseScopeSpec(spec string, source string) (*ScopePolicy, error) {
	tokens := splitScopeTokens(spec)
	if len(tokens) == 0 {
		return nil, errors.New("授权范围不能为空")
	}

	config := &model.ScopeConfig{}

	for _, token := range tokens {
		if strings.HasPrefix(token, "!") {
			body := strings.TrimSpace(strings.TrimPrefix(token, "!"))
			if body == "" {
				return nil, fmt.Errorf("非法的排除规则: %q", token)
			}

			config.Denied = append(config.Denied, body)
			continue
		}

		config.Allowed = append(config.Allowed, token)
	}

	return BuildScopePolicy(config, source)
}

// BuildScopePolicy 把 ScopeConfig 编译为可校验的 ScopePolicy。
func BuildScopePolicy(config *model.ScopeConfig, source string) (*ScopePolicy, error) {
	if config == nil {
		return nil, errors.New("授权范围配置为空")
	}

	if len(config.Allowed) == 0 {
		return nil, errors.New("授权范围至少需要一条允许规则（IP / CIDR / 主机名）")
	}

	policy := &ScopePolicy{
		Source: source,
		Note:   strings.TrimSpace(config.Note),
	}

	for _, raw := range config.Allowed {
		rule, err := parseScopeRule(raw)
		if err != nil {
			return nil, fmt.Errorf("允许规则无效 %q: %w", raw, err)
		}

		policy.Allowed = append(policy.Allowed, rule)
	}

	for _, raw := range config.Denied {
		rule, err := parseScopeRule(raw)
		if err != nil {
			return nil, fmt.Errorf("排除规则无效 %q: %w", raw, err)
		}

		policy.Denied = append(policy.Denied, rule)
	}

	return policy, nil
}

// AllowedSpecs 返回允许规则的原始文本列表。
func (p *ScopePolicy) AllowedSpecs() []string {
	if p == nil {
		return nil
	}

	out := make([]string, 0, len(p.Allowed))
	for _, rule := range p.Allowed {
		out = append(out, rule.raw)
	}

	return out
}

// DeniedSpecs 返回排除规则的原始文本列表。
func (p *ScopePolicy) DeniedSpecs() []string {
	if p == nil {
		return nil
	}

	out := make([]string, 0, len(p.Denied))
	for _, rule := range p.Denied {
		out = append(out, rule.raw)
	}

	return out
}

// Summary 生成一行可读的边界摘要，供启动日志与提示复用。
func (p *ScopePolicy) Summary() string {
	if p == nil {
		return "未启用"
	}

	text := strings.Join(p.AllowedSpecs(), ", ")
	if denied := p.DeniedSpecs(); len(denied) > 0 {
		text += "（排除: " + strings.Join(denied, ", ") + "）"
	}

	return text
}

// CheckHost 校验单个主机（IP 或主机名）是否在授权边界内。
//
// 判定顺序：
//  1. 命中任何排除规则 → 立即拒绝；
//  2. IP 目标直接匹配允许规则中的 IP / CIDR；
//  3. 主机名目标先匹配主机名/通配符规则；若未直接命中但存在 IP/CIDR 允许规则，
//     则解析 DNS，要求解析出的所有地址都在允许范围内且不命中排除规则。
func (p *ScopePolicy) CheckHost(target string) error {
	if p == nil {
		return nil
	}

	cleaned := strings.TrimSpace(target)
	if cleaned == "" {
		return fmt.Errorf("%w: 目标为空", ErrOutOfScope)
	}

	// 允许传入 host:port 形式，自动剥离端口。
	if host, _, err := net.SplitHostPort(cleaned); err == nil && host != "" {
		cleaned = host
	}

	cleaned = strings.Trim(cleaned, "[]")

	if ip := net.ParseIP(cleaned); ip != nil {
		return p.checkIP(ip, cleaned)
	}

	lower := strings.ToLower(cleaned)

	for _, rule := range p.Denied {
		if rule.matchesHost(lower) {
			return fmt.Errorf("%w: %s 命中排除规则 %s", ErrOutOfScope, cleaned, rule.raw)
		}
	}

	for _, rule := range p.Allowed {
		if rule.matchesHost(lower) {
			return nil
		}
	}

	if !p.hasIPRules() {
		return fmt.Errorf("%w: %s 不在允许列表 [%s] 内",
			ErrOutOfScope, cleaned, strings.Join(p.AllowedSpecs(), ", "))
	}

	addresses, err := net.LookupIP(cleaned)
	if err != nil || len(addresses) == 0 {
		return fmt.Errorf("%w: 无法解析主机名 %s 以校验 IP 边界", ErrOutOfScope, cleaned)
	}

	for _, address := range addresses {
		if checkErr := p.checkIP(address, fmt.Sprintf("%s (%s)", cleaned, address.String())); checkErr != nil {
			return checkErr
		}
	}

	return nil
}

// CheckCIDR 校验单个 IP、主机名或 CIDR 网段是否完全落在授权边界内。
func (p *ScopePolicy) CheckCIDR(target string) error {
	if p == nil {
		return nil
	}

	cleaned := strings.TrimSpace(target)
	if cleaned == "" {
		return fmt.Errorf("%w: 目标为空", ErrOutOfScope)
	}

	if !strings.Contains(cleaned, "/") {
		return p.CheckHost(cleaned)
	}

	_, network, err := net.ParseCIDR(cleaned)
	if err != nil {
		return fmt.Errorf("非法的网段 %q: %w", cleaned, err)
	}

	for _, rule := range p.Denied {
		if rule.overlapsNetwork(network) {
			return fmt.Errorf("%w: 网段 %s 与排除规则 %s 重叠", ErrOutOfScope, cleaned, rule.raw)
		}
	}

	for _, rule := range p.Allowed {
		if rule.containsNetwork(network) {
			return nil
		}
	}

	return fmt.Errorf("%w: 网段 %s 未完全包含在允许列表 [%s] 内",
		ErrOutOfScope, cleaned, strings.Join(p.AllowedSpecs(), ", "))
}

// FilterHosts 按授权边界过滤主机清单，返回「允许扫描」与「被拦截」两组。
func (p *ScopePolicy) FilterHosts(hosts []string) (allowed []string, blocked []string) {
	if p == nil {
		return append([]string(nil), hosts...), nil
	}

	allowed = make([]string, 0, len(hosts))
	blocked = make([]string, 0)

	for _, host := range hosts {
		if p.CheckHost(host) == nil {
			allowed = append(allowed, host)
		} else {
			blocked = append(blocked, host)
		}
	}

	return allowed, blocked
}

func (p *ScopePolicy) checkIP(ip net.IP, label string) error {
	for _, rule := range p.Denied {
		if rule.matchesIP(ip) {
			return fmt.Errorf("%w: %s 命中排除规则 %s", ErrOutOfScope, label, rule.raw)
		}
	}

	for _, rule := range p.Allowed {
		if rule.matchesIP(ip) {
			return nil
		}
	}

	return fmt.Errorf("%w: %s 不在允许列表 [%s] 内",
		ErrOutOfScope, label, strings.Join(p.AllowedSpecs(), ", "))
}

func (p *ScopePolicy) hasIPRules() bool {
	for _, rule := range p.Allowed {
		if rule.ip != nil || rule.network != nil {
			return true
		}
	}

	return false
}

// LoadScopeConfig 读取 ~/.pwncamera/scope.yaml。
func LoadScopeConfig() (*model.ScopeConfig, error) {
	raw, err := os.ReadFile(ScopePath())
	if err != nil {
		return nil, err
	}

	var config model.ScopeConfig
	if err := yaml.Unmarshal(raw, &config); err != nil {
		return nil, err
	}

	return &config, nil
}

// SaveScopeConfig 以原子写方式保存 ~/.pwncamera/scope.yaml（权限 0600）。
func SaveScopeConfig(config *model.ScopeConfig) error {
	if config == nil {
		return errors.New("授权边界配置为空")
	}

	if _, err := BuildScopePolicy(config, ScopePath()); err != nil {
		return err
	}

	copyConfig := *config
	copyConfig.UpdatedAt = utcNow()

	path := ScopePath()
	if err := os.MkdirAll(filepath.Dir(path), constants.DIR_PERMISSION); err != nil {
		return err
	}

	encoded, err := yaml.Marshal(&copyConfig)
	if err != nil {
		return err
	}

	temporary, err := os.CreateTemp(filepath.Dir(path), ".scope-*.yaml")
	if err != nil {
		return err
	}

	temporaryPath := temporary.Name()
	defer func() { _ = os.Remove(temporaryPath) }()

	if _, err := temporary.Write(encoded); err != nil {
		_ = temporary.Close()
		return err
	}

	if err := temporary.Chmod(constants.FILE_PERMISSION); err != nil {
		_ = temporary.Close()
		return err
	}

	if err := temporary.Close(); err != nil {
		return err
	}

	return os.Rename(temporaryPath, path)
}

// ClearScopeConfig 删除本地 ~/.pwncamera/scope.yaml；不存在时返回 false。
func ClearScopeConfig() (bool, error) {
	err := os.Remove(ScopePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}

		return false, err
	}

	return true, nil
}

// parseScopeRule 解析单条规则：支持 CIDR、单 IP、主机名与 *.suffix 通配符。
func parseScopeRule(raw string) (scopeRule, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return scopeRule{}, errors.New("规则为空")
	}

	if strings.Contains(trimmed, "/") {
		_, network, err := net.ParseCIDR(trimmed)
		if err != nil {
			return scopeRule{}, fmt.Errorf("不是合法的 CIDR: %w", err)
		}

		return scopeRule{raw: network.String(), network: network}, nil
	}

	if ip := net.ParseIP(trimmed); ip != nil {
		return scopeRule{raw: ip.String(), ip: ip}, nil
	}

	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "*.") {
		suffix := strings.TrimPrefix(lower, "*.")
		if !isValidScopeHostname(suffix) {
			return scopeRule{}, errors.New("通配符域名格式非法（示例：*.lab.local）")
		}

		return scopeRule{raw: lower, host: "." + suffix, wild: true}, nil
	}

	if !isValidScopeHostname(lower) {
		return scopeRule{}, errors.New("必须是合法的 IP、CIDR 或主机名")
	}

	return scopeRule{raw: lower, host: lower}, nil
}

func (r scopeRule) matchesIP(ip net.IP) bool {
	if ip == nil {
		return false
	}

	if r.ip != nil {
		return r.ip.Equal(ip)
	}

	if r.network != nil {
		return r.network.Contains(ip)
	}

	return false
}

func (r scopeRule) matchesHost(host string) bool {
	if r.host == "" {
		return false
	}

	if r.wild {
		return strings.HasSuffix(host, r.host) && len(host) > len(r.host)
	}

	return host == r.host
}

func (r scopeRule) containsNetwork(target *net.IPNet) bool {
	if target == nil || r.network == nil {
		return false
	}

	ruleOnes, ruleBits := r.network.Mask.Size()
	targetOnes, targetBits := target.Mask.Size()
	if ruleBits != targetBits || ruleOnes > targetOnes {
		return false
	}

	return r.network.Contains(target.IP)
}

func (r scopeRule) overlapsNetwork(target *net.IPNet) bool {
	if target == nil {
		return false
	}

	if r.ip != nil {
		return target.Contains(r.ip)
	}

	if r.network != nil {
		return r.network.Contains(target.IP) || target.Contains(r.network.IP)
	}

	return false
}

func splitScopeTokens(spec string) []string {
	fields := strings.FieldsFunc(spec, func(char rune) bool {
		return char == ',' || char == ';' || char == '\n' || char == '\r'
	})

	out := make([]string, 0, len(fields))
	for _, field := range fields {
		trimmed := strings.TrimSpace(field)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}

	return out
}

func isValidScopeHostname(value string) bool {
	if value == "" || len(value) > 253 || strings.HasPrefix(value, ".") || strings.HasSuffix(value, ".") {
		return false
	}

	labels := strings.Split(value, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}

		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}

		for index := 0; index < len(label); index++ {
			char := label[index]
			if !((char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-') {
				return false
			}
		}
	}

	return true
}
