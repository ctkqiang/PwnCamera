package tests

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ctkqiang/pwncamera/internal/functions"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/storage"
)

func TestScopePolicyParsingAndMatching(t *testing.T) {
	policy, err := storage.ParseScopeSpec("192.168.1.0/24,10.0.0.5,*.lab.local,!192.168.1.1,!bad.lab.local", "测试规则")
	if err != nil {
		t.Fatalf("解析合法授权范围失败: %v", err)
	}

	// 允许范围内的 IP 与主机名应放行。
	for _, allowed := range []string{"192.168.1.10", "192.168.1.254", "10.0.0.5", "cam01.lab.local", "192.168.1.10:8000"} {
		if checkErr := policy.CheckHost(allowed); checkErr != nil {
			t.Errorf("目标 %s 应在授权范围内，却报错: %v", allowed, checkErr)
		}
	}

	// 排除规则与越界目标必须拦截，且错误需包裹 ErrOutOfScope。
	for _, denied := range []string{"192.168.1.1", "10.0.0.6", "172.16.0.1", "bad.lab.local", "lab.local", "other.example"} {
		checkErr := policy.CheckHost(denied)
		if checkErr == nil {
			t.Errorf("目标 %s 不在授权范围内，应被拦截", denied)
			continue
		}

		if !errors.Is(checkErr, storage.ErrOutOfScope) {
			t.Errorf("越界错误应包裹 ErrOutOfScope，实际: %v", checkErr)
		}
	}

	// 子网包含与排除重叠检查。
	if err := policy.CheckCIDR("192.168.1.128/25"); err != nil {
		t.Errorf("192.168.1.128/25 不含排除地址 192.168.1.1，应放行: %v", err)
	}

	if err := policy.CheckCIDR("192.168.1.0/24"); !errors.Is(err, storage.ErrOutOfScope) {
		t.Errorf("192.168.1.0/24 与排除规则 192.168.1.1 重叠，应被拦截，实际: %v", err)
	}

	if err := policy.CheckCIDR("192.168.0.0/16"); !errors.Is(err, storage.ErrOutOfScope) {
		t.Errorf("超出允许网段的 /16 应被拦截，实际: %v", err)
	}
}

func TestScopePolicyRejectsInvalidSpecs(t *testing.T) {
	invalid := []string{
		"",
		"   ",
		"!192.168.1.1",
		"192.168.1.0/99",
		"bad..host",
		"*.",
		"!",
	}

	for _, spec := range invalid {
		if _, err := storage.ParseScopeSpec(spec, "测试"); err == nil {
			t.Errorf("非法规则 %q 应报错", spec)
		}
	}
}

func TestScopeFilterHosts(t *testing.T) {
	policy, err := storage.ParseScopeSpec("192.168.1.0/24,!192.168.1.1", "测试")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	allowed, blocked := policy.FilterHosts([]string{
		"192.168.1.1",
		"192.168.1.10",
		"192.168.1.20",
		"10.0.0.1",
	})

	if len(allowed) != 2 || allowed[0] != "192.168.1.10" || allowed[1] != "192.168.1.20" {
		t.Errorf("允许列表异常: %v", allowed)
	}

	if len(blocked) != 2 || blocked[0] != "192.168.1.1" || blocked[1] != "10.0.0.1" {
		t.Errorf("拦截列表异常: %v", blocked)
	}
}

func TestScopeConfigRoundTripAndPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PWNCAMERA_HOME", home)
	t.Setenv("PWNCAMERA_SCOPE", "")

	config := &model.ScopeConfig{
		Allowed: []string{"192.168.10.0/24"},
		Denied:  []string{"192.168.10.1"},
		Note:    "测试现场",
	}

	if err := storage.SaveScopeConfig(config); err != nil {
		t.Fatalf("保存授权边界失败: %v", err)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(storage.ScopePath())
		if err != nil {
			t.Fatalf("边界文件不存在: %v", err)
		}

		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("边界文件权限 = %o，期望 600", mode)
		}
	}

	// 1. 仅配置文件生效。
	policy, err := storage.ResolveActiveScope("")
	if err != nil || policy == nil {
		t.Fatalf("应从 scope.yaml 加载边界: %v", err)
	}

	if policy.CheckHost("192.168.10.5") != nil {
		t.Error("scope.yaml 中的地址应放行")
	}

	// 2. 环境变量优先于配置文件。
	t.Setenv("PWNCAMERA_SCOPE", "10.20.0.0/24")
	policy, err = storage.ResolveActiveScope("")
	if err != nil || policy == nil {
		t.Fatalf("应从环境变量加载边界: %v", err)
	}

	if policy.CheckHost("10.20.0.8") != nil || policy.CheckHost("192.168.10.5") == nil {
		t.Error("PWNCAMERA_SCOPE 应覆盖 scope.yaml")
	}

	// 3. CLI 参数优先级最高。
	policy, err = storage.ResolveActiveScope("172.16.1.8")
	if err != nil || policy == nil {
		t.Fatalf("应从命令行加载边界: %v", err)
	}

	if policy.CheckHost("172.16.1.8") != nil || policy.CheckHost("10.20.0.8") == nil {
		t.Error("命令行 --scope 应覆盖环境变量")
	}

	// 清空配置文件。
	removed, err := storage.ClearScopeConfig()
	if err != nil || !removed {
		t.Fatalf("清空配置失败: removed=%v err=%v", removed, err)
	}
}

func TestAuditLogAppendAndGuardIntegration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PWNCAMERA_HOME", home)

	logFile := filepath.Join(home, "engagement.jsonl")

	policy, err := storage.ParseScopeSpec("192.168.50.0/24", "测试")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	previousScope := storage.ActiveScope()
	previousAudit := storage.ActiveAuditLogPath()
	previousSource := storage.AuditSource()
	defer func() {
		storage.SetActiveScope(previousScope)
		storage.SetActiveAuditLogPath(previousAudit)
		storage.SetAuditSource(previousSource)
	}()

	storage.SetActiveScope(policy)
	storage.SetActiveAuditLogPath(logFile)
	storage.SetAuditSource("cli")

	// 越界目标：GuardTarget 拦截并写一条 blocked 审计记录。
	guardErr := functions.GuardTarget("onvif", "reboot", "10.0.0.99", true)
	if !errors.Is(guardErr, storage.ErrOutOfScope) {
		t.Fatalf("越界目标应被 GuardTarget 拦截，实际: %v", guardErr)
	}

	// 合法目标：GuardTarget 放行，随后记录一条成功审计。
	if err := functions.GuardTarget("scan", "assess", "192.168.50.10", false); err != nil {
		t.Fatalf("合法目标应放行: %v", err)
	}

	functions.RecordCommandAudit("scan", "assess", "192.168.50.10", false, time.Now().Add(-5*time.Millisecond), nil, "完成评估")

	entries, err := storage.ReadAuditEntries(logFile, 0)
	if err != nil {
		t.Fatalf("读取审计日志失败: %v", err)
	}

	if len(entries) != 2 {
		t.Fatalf("应有 2 条审计记录，实际 %d: %+v", len(entries), entries)
	}

	if entries[0].Status != "blocked" || !entries[0].Destructive || entries[0].Target != "10.0.0.99" {
		t.Errorf("第 1 条越界审计异常: %+v", entries[0])
	}

	if entries[1].Status != "success" || entries[1].Command != "scan" || !strings.Contains(entries[1].Detail, "完成评估") {
		t.Errorf("第 2 条成功审计异常: %+v", entries[1])
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(logFile)
		if err != nil {
			t.Fatalf("审计日志文件不存在: %v", err)
		}

		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("审计日志权限 = %o，期望 600", mode)
		}
	}
}
