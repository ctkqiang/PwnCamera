package tests

import (
	"context"
	. "github.com/ctkqiang/pwncamera/internal/network/common"
	"strings"
	"testing"
	"time"
)

func TestParseRateSpec(t *testing.T) {
	cases := []struct {
		spec string
		want float64
	}{
		{"", 0},
		{"0", 0},
		{"2", 2},
		{"1.5/s", 1.5},
		{"60/m", 1.0},
	}

	for _, tc := range cases {
		got, err := ParseRateSpec(tc.spec)
		if err != nil {
			t.Fatalf("ParseRateSpec(%q) 失败: %v", tc.spec, err)
		}
		if got != tc.want {
			t.Errorf("ParseRateSpec(%q) = %v，期望 %v", tc.spec, got, tc.want)
		}
	}

	for _, invalid := range []string{"-1", "abc", "2000/s"} {
		if _, err := ParseRateSpec(invalid); err == nil {
			t.Errorf("非法速率 %q 应报错", invalid)
		}
	}
}

func TestRateLimiterSpacingAndCancel(t *testing.T) {
	limiter := NewRateLimiter(10) // 每次间隔 100ms（避免 Windows 15.6ms 时钟粒度抖动）
	started := time.Now()

	for index := 0; index < 3; index++ {
		if err := limiter.Wait(context.Background()); err != nil {
			t.Fatalf("Wait 失败: %v", err)
		}
	}

	if elapsed := time.Since(started); elapsed < 150*time.Millisecond {
		t.Errorf("3 次 10/s 限速请求耗时过短: %s", elapsed)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	slow := NewRateLimiter(0.1)
	_ = slow.Wait(context.Background())
	if err := slow.Wait(ctx); err == nil {
		t.Error("上下文取消后 Wait 应立刻返回错误")
	}
}

func TestLockoutGuardTripsAndResets(t *testing.T) {
	guard := NewLockoutGuard(3)

	if tripped, _ := guard.RecordError("timeout"); tripped {
		t.Fatal("第 1 次超时不应提前熔断")
	}
	guard.RecordNormal() // 正常响应应重置计数
	if tripped, _ := guard.RecordError("timeout"); tripped {
		t.Fatal("重置后第 1 次超时不应熔断")
	}
	if tripped, _ := guard.RecordError("timeout"); tripped {
		t.Fatal("第 2 次超时不应熔断")
	}

	tripped, reason := guard.RecordError("connection refused")
	if !tripped || !strings.Contains(reason, "已自动熔断") {
		t.Fatalf("第 3 次连续异常应触发熔断，实际 tripped=%v reason=%q", tripped, reason)
	}

	// 429 应立即触发熔断。
	guard429 := NewLockoutGuard(10)
	if tripped, reason := guard429.RecordStatus(429); !tripped || !strings.Contains(reason, "429") {
		t.Fatalf("收到 429 应立即熔断，实际 tripped=%v reason=%q", tripped, reason)
	}
}
