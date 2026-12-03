// guard.go 汇总所有子命令共用的「授权边界拦截」与「审计日志落盘」逻辑。
//
// 收敛成单点入口的原因：无论是 CLI 还是 MCP 调用，只要对外部目标
// 发起网络探测或控制动作，都必须先过同一道边界检查，并在结束时
// 统一写入 JSONL 审计日志，避免不同子命令各自判断造成漏网。
package functions

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// GuardTarget 校验单目标是否在当前授权边界内；越界时写入 blocked 审计记录并返回错误。
func GuardTarget(command string, action string, target string, destructive bool) error {
	policy := storage.ActiveScope()
	if policy == nil {
		return nil
	}

	if err := policy.CheckHost(target); err != nil {
		if storage.AuditSource() != "mcp" {
			_ = storage.RecordAudit(model.AuditEntry{
				Command:     command,
				Action:      action,
				Target:      target,
				Status:      "blocked",
				Destructive: destructive,
				Detail:      err.Error(),
			})
		}

		return err
	}

	return nil
}

// GuardTargetHosts 按授权边界过滤网段展开后的主机清单。
//
// 行为约定：
//   - 未配置边界时原样放行；
//   - 部分主机越界时剔除越界主机并打印提示，继续扫描授权范围内的主机；
//   - 全部主机越界时记录 blocked 审计日志并拒绝扫描。
func GuardTargetHosts(command string, action string, hosts []string, label string) ([]string, error) {
	policy := storage.ActiveScope()
	if policy == nil {
		return hosts, nil
	}

	allowed, blocked := policy.FilterHosts(hosts)

	if len(allowed) == 0 {
		err := fmt.Errorf("%w: 目标 %s 内没有任何主机位于授权范围 [%s] 内",
			storage.ErrOutOfScope, label, policy.Summary())

		if storage.AuditSource() != "mcp" {
			_ = storage.RecordAudit(model.AuditEntry{
				Command: command,
				Action:  action,
				Target:  label,
				Status:  "blocked",
				Detail:  err.Error(),
			})
		}

		return nil, err
	}

	if len(blocked) > 0 {
		utilities.Warn("授权边界生效：已跳过 %d 台越界主机，仅扫描 %d 台授权主机", len(blocked), len(allowed))
	}

	return allowed, nil
}

// RecordCommandAudit 在命令执行结束时追加一条 JSONL 审计记录。
func RecordCommandAudit(command string, action string, target string, destructive bool, started time.Time, runErr error, summary string) {
	// MCP 模式由 MCP 协议层统一记账，避免单次工具调用重复写入两条记录。
	if storage.ActiveAuditLogPath() == "" || storage.AuditSource() == "mcp" {
		return
	}

	status := "success"
	detail := strings.TrimSpace(summary)

	if runErr != nil {
		switch {
		case errors.Is(runErr, storage.ErrOutOfScope):
			// 越界拦截已在 GuardTarget / GuardTargetHosts 记录，避免重复写两条。
			return
		case errors.Is(runErr, utilities.ErrInterrupted):
			status = "cancelled"
			detail = runErr.Error()
		default:
			status = "failed"
			detail = runErr.Error()
		}
	}

	elapsedMs := int64(0)
	if !started.IsZero() {
		elapsedMs = time.Since(started).Milliseconds()
	}

	_ = storage.RecordAudit(model.AuditEntry{
		Command:     command,
		Action:      action,
		Target:      target,
		Status:      status,
		Destructive: destructive,
		DurationMs:  elapsedMs,
		Detail:      detail,
	})
}
