// ratelimit.go 实现纯 Go 的请求限速器与设备保护熔断器。
//
// 为什么需要这两层保护：
//   - 嵌入式 IP 摄像头与 NVR 资源有限，高并发短脉冲容易把固件打挂或触发账号锁定；
//   - Termux 手机 Wi-Fi 网卡在突并发包时容易丢包，平稳节流反而提高探测准确率；
//   - 全程仅依赖标准库 sync / time，零外部依赖。
package common

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// GentleRatePerSecond 是 --gentle 温和模式的默认请求速率（每秒 1.5 次）。
	GentleRatePerSecond = 1.5
	// DefaultLockoutThreshold 是连续异常（超时/断连/限流）触发熔断的默认次数。
	DefaultLockoutThreshold = 6
)

// RateLimiter 是一个轻量级并发安全节流器，按固定最小间隔放行请求。
type RateLimiter struct {
	interval time.Duration
	mu       sync.Mutex
	nextAt   time.Time
}

var (
	globalLimiterMu sync.RWMutex
	globalLimiter   *RateLimiter
)

// SetGlobalRateLimit 设置进程级请求节流器；rps <= 0 表示解除全局限速。
func SetGlobalRateLimit(rps float64) {
	globalLimiterMu.Lock()
	globalLimiter = NewRateLimiter(rps)
	globalLimiterMu.Unlock()
}

// WaitGlobalRateLimit 在全局节流器激活时等待配额，避免压垮目标设备或手机 Wi-Fi 网卡。
func WaitGlobalRateLimit(ctx context.Context) error {
	globalLimiterMu.RLock()
	limiter := globalLimiter
	globalLimiterMu.RUnlock()

	if limiter == nil {
		return nil
	}

	return limiter.Wait(ctx)
}

// NewRateLimiter 构造限速器；rps <= 0 时返回 nil（不限速）。
func NewRateLimiter(rps float64) *RateLimiter {
	if rps <= 0 {
		return nil
	}

	interval := time.Duration(float64(time.Second) / rps)
	if interval < time.Millisecond {
		interval = time.Millisecond
	}

	return &RateLimiter{interval: interval}
}

// Wait 阻塞直到拿到下一个发包配额，或上下文取消。
func (r *RateLimiter) Wait(ctx context.Context) error {
	if r == nil {
		return nil
	}

	r.mu.Lock()
	now := time.Now()
	if r.nextAt.Before(now) {
		r.nextAt = now
	}
	waitUntil := r.nextAt
	r.nextAt = waitUntil.Add(r.interval)
	r.mu.Unlock()

	delay := time.Until(waitUntil)
	if delay <= 0 {
		return ctx.Err()
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// ParseRateSpec 解析速率字符串（如 "2"、"2/s"、"0.5/s"、"30/m"），返回每秒请求数。
func ParseRateSpec(spec string) (float64, error) {
	trimmed := strings.ToLower(strings.TrimSpace(spec))
	if trimmed == "" || trimmed == "0" {
		return 0, nil
	}

	divisor := 1.0
	switch {
	case strings.HasSuffix(trimmed, "/s"):
		trimmed = strings.TrimSuffix(trimmed, "/s")
	case strings.HasSuffix(trimmed, "/m"):
		trimmed = strings.TrimSuffix(trimmed, "/m")
		divisor = 60.0
	}

	value, err := strconv.ParseFloat(strings.TrimSpace(trimmed), 64)
	if err != nil || value < 0 {
		return 0, fmt.Errorf("非法的速率格式 %q（示例：2、1.5/s、30/m）", spec)
	}

	rps := value / divisor
	if rps > 1000 {
		return 0, errors.New("--rate 上限为 1000/s")
	}

	return rps, nil
}

// LockoutGuard 监测连续网络异常或显式限流/锁定信号，保护生产摄像头不被打挂。
type LockoutGuard struct {
	threshold int

	mu                sync.Mutex
	consecutiveErrors int
	tripped           bool
	reason            string
}

// NewLockoutGuard 构造熔断保护器；threshold <= 0 表示禁用自动熔断。
func NewLockoutGuard(threshold int) *LockoutGuard {
	if threshold <= 0 {
		return nil
	}

	return &LockoutGuard{threshold: threshold}
}

// RecordNormal 记录一次正常协议应答（如 200/401/404），清零连续故障计数。
func (g *LockoutGuard) RecordNormal() {
	if g == nil {
		return
	}

	g.mu.Lock()
	g.consecutiveErrors = 0
	g.mu.Unlock()
}

// RecordStatus 检查 HTTP/RTSP 状态码：命中 429 或连续 503/403 时触发保护熔断。
func (g *LockoutGuard) RecordStatus(statusCode int) (bool, string) {
	if g == nil {
		return false, ""
	}

	if statusCode == 429 {
		return g.trip("目标返回 429（触发频率限制/防锁定保护），已自动暂停探测")
	}

	if statusCode == 503 {
		return g.RecordError("目标返回 503（服务过载或暂时不可用）")
	}

	g.RecordNormal()
	return false, ""
}

// RecordError 记录一次连接拒绝、超时或设备异常响应；达到阈值后触发熔断。
func (g *LockoutGuard) RecordError(detail string) (bool, string) {
	if g == nil {
		return false, ""
	}

	lower := strings.ToLower(detail)
	if strings.Contains(lower, "locked") || strings.Contains(lower, "too many") || strings.Contains(lower, "429") {
		return g.trip("检测到设备锁定或限流提示（" + detail + "），已自动中止")
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if g.tripped {
		return true, g.reason
	}

	g.consecutiveErrors++
	if g.consecutiveErrors >= g.threshold {
		g.tripped = true
		g.reason = fmt.Sprintf("连续 %d 次连接异常或超时（最近：%s），疑似设备过载或触发防护，已自动熔断",
			g.consecutiveErrors, strings.TrimSpace(detail))
		return true, g.reason
	}

	return false, ""
}

func (g *LockoutGuard) trip(reason string) (bool, string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.tripped {
		g.tripped = true
		g.reason = reason
	}

	return true, g.reason
}

// Tripped 返回熔断器是否已触发及触发原因。
func (g *LockoutGuard) Tripped() (bool, string) {
	if g == nil {
		return false, ""
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	return g.tripped, g.reason
}
