package mcp

import (
	"strings"
	"testing"
)

// TestProbeTargetScopeAllowsLocal 私网 / 回环 / 链路本地 / 本地域名默认允许。
func TestProbeTargetScopeAllowsLocal(t *testing.T) {
	t.Setenv("PWNCAMERA_MCP_ALLOWED_TARGETS", "")
	t.Setenv("PWNCAMERA_MCP_ALLOW_PUBLIC", "")

	for _, target := range []string{
		"127.0.0.1",
		"192.168.1.10",
		"10.0.0.5",
		"172.16.3.4",
		"169.254.10.2",
		"::1",
		"fc00::1",
		"localhost",
	} {
		if err := validateProbeTarget(target); err != nil {
			t.Errorf("目标 %q 应允许探测: %v", target, err)
		}
	}
}

// TestProbeTargetScopeRejectsPublic 公网 IP 与解析不到的普通域名默认拒绝。
func TestProbeTargetScopeRejectsPublic(t *testing.T) {
	t.Setenv("PWNCAMERA_MCP_ALLOWED_TARGETS", "")
	t.Setenv("PWNCAMERA_MCP_ALLOW_PUBLIC", "")

	// .local / .lan 不能因为后缀直接放行：解析失败或解析到公网都必须拒绝。
	for _, target := range []string{"8.8.8.8", "1.1.1.1", "203.0.113.10", "public.example", "camera.local", "cam.lan"} {
		err := validateProbeTarget(target)
		if err == nil {
			t.Errorf("目标 %q 应被拒绝", target)
			continue
		}

		if !strings.Contains(err.Error(), "允许的探测范围") {
			t.Errorf("拒绝信息应说明允许范围: %v", err)
		}
	}
}

// TestProbeURLScope 校验 URL 协议与主机范围。
func TestProbeURLScope(t *testing.T) {
	t.Setenv("PWNCAMERA_MCP_ALLOWED_TARGETS", "")
	t.Setenv("PWNCAMERA_MCP_ALLOW_PUBLIC", "")

	allowed := []string{
		"rtsp://192.168.1.10:554/stream",
		"rtsps://10.0.0.2/live",
	}
	for _, raw := range allowed {
		if err := validateProbeURL(raw); err != nil {
			t.Errorf("%q 应允许: %v", raw, err)
		}
	}

	rejected := []string{
		"rtsp://8.8.8.8/live",
		"rtsp://camera.local/stream",
		"http://192.168.1.10/live",
		"rtsp:///no-host",
	}
	for _, raw := range rejected {
		if err := validateProbeURL(raw); err == nil {
			t.Errorf("%q 应被拒绝", raw)
		}
	}
}

// TestProbeScopeAllowlist 管理员 allowlist 可精确放行公网目标。
func TestProbeScopeAllowlist(t *testing.T) {
	t.Setenv("PWNCAMERA_MCP_ALLOWED_TARGETS", "203.0.113.10,10.9.0.0/16")
	t.Setenv("PWNCAMERA_MCP_ALLOW_PUBLIC", "")

	if err := validateProbeTarget("203.0.113.10"); err != nil {
		t.Errorf("allowlist 中的公网 IP 应允许: %v", err)
	}

	if err := validateProbeTarget("10.9.1.2"); err != nil {
		t.Errorf("allowlist CIDR 内的 IP 应允许: %v", err)
	}

	if err := validateProbeTarget("203.0.113.11"); err == nil {
		t.Errorf("allowlist 之外的公网 IP 应被拒绝")
	}
}

// TestProbeScopeAllowlistLocalHostname 无法解析的 mDNS 主机名可由管理员显式放行。
func TestProbeScopeAllowlistLocalHostname(t *testing.T) {
	t.Setenv("PWNCAMERA_MCP_ALLOWED_TARGETS", "camera.local")
	t.Setenv("PWNCAMERA_MCP_ALLOW_PUBLIC", "")

	if err := validateProbeTarget("camera.local"); err != nil {
		t.Errorf("allowlist 中的本地域名应允许: %v", err)
	}
}

// TestProbeScopeAllowPublic 管理员显式打开公网探测开关后允许公网目标。
func TestProbeScopeAllowPublic(t *testing.T) {
	t.Setenv("PWNCAMERA_MCP_ALLOWED_TARGETS", "")
	t.Setenv("PWNCAMERA_MCP_ALLOW_PUBLIC", "1")

	if err := validateProbeTarget("8.8.8.8"); err != nil {
		t.Errorf("显式放开公网后应允许: %v", err)
	}
}

// TestRtspInspectRejectsPublicTarget 回归测试：
// 只有 confirm=true 不足以探测公网目标，必须再过独立的目标范围策略。
func TestRtspInspectRejectsPublicTarget(t *testing.T) {
	t.Setenv("PWNCAMERA_MCP_ALLOWED_TARGETS", "")
	t.Setenv("PWNCAMERA_MCP_ALLOW_PUBLIC", "")

	output, err := handleRtspInspect(map[string]any{
		"confirm": true,
		"target":  "8.8.8.8",
	})

	if err == nil {
		t.Fatalf("confirm=true 也不应允许探测公网 IP")
	}

	if !strings.Contains(err.Error(), "允许的探测范围") {
		t.Errorf("错误信息应说明目标范围策略: %v", err)
	}

	if output != "" {
		t.Errorf("被范围策略拒绝时不应有输出: %q", output)
	}
}
