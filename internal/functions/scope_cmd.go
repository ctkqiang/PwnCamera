// scope_cmd.go 实现 `pwncamera scope`：管理本地授权边界与查看审计日志。
//
// 用法：
//
//	pwncamera scope show
//	pwncamera scope set <规则> [--note <备注>]
//	pwncamera scope check <目标|CIDR>
//	pwncamera scope clear
//	pwncamera scope log [--file <路径>] [--limit <N>]
package functions

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// Scope 是 scope 子命令的入口。
func Scope(arguments []string) error {
	if len(arguments) == 0 {
		printUsage(scopeUsage)
		return nil
	}

	action := strings.ToLower(strings.TrimSpace(arguments[0]))

	switch action {
	case "-h", "--help", "help":
		printUsage(scopeUsage)
		return nil

	case "show":
		return scopeShow()

	case "set":
		return scopeSet(arguments[1:])

	case "check":
		return scopeCheck(arguments[1:])

	case "clear":
		return scopeClear()

	case "log":
		return scopeLog(arguments[1:])

	default:
		return fmt.Errorf("未知的 scope 动作: %s\n\n%s", action, scopeUsage)
	}
}

// scopeShow 展示当前生效的授权边界与审计日志状态。
func scopeShow() error {
	policy := storage.ActiveScope()
	auditPath := storage.ActiveAuditLogPath()
	if auditPath == "" {
		auditPath = "未启用（可用 --audit-log <文件|auto> 或 PWNCAMERA_AUDIT_LOG 开启）"
	}

	utilities.Heading("授权边界", "")

	if policy == nil {
		utilities.Block([]utilities.KeyValue{
			{Key: "状态", Value: "未启用（当前不限制目标范围）"},
			{Key: "配置文件", Value: storage.ScopePath()},
			{Key: "审计日志", Value: auditPath},
		}, 2)

		utilities.Info("设置示例：pwncamera scope set 192.168.1.0/24,!192.168.1.1")
		return nil
	}

	pairs := []utilities.KeyValue{
		{Key: "状态", Value: "已启用"},
		{Key: "来源", Value: policy.Source},
		{Key: "允许范围", Value: strings.Join(policy.AllowedSpecs(), ", ")},
	}

	if denied := policy.DeniedSpecs(); len(denied) > 0 {
		pairs = append(pairs, utilities.KeyValue{Key: "排除范围", Value: strings.Join(denied, ", ")})
	}

	if policy.Note != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "备注", Value: policy.Note})
	}

	pairs = append(pairs,
		utilities.KeyValue{Key: "配置文件", Value: storage.ScopePath()},
		utilities.KeyValue{Key: "审计日志", Value: auditPath},
	)

	utilities.Block(pairs, 2)
	return nil
}

// scopeSet 解析并保存授权边界到 ~/.pwncamera/scope.yaml。
func scopeSet(arguments []string) error {
	flagSet := NewFlagSet("scope set")
	note := flagSet.String("note", "", "授权备注（如项目编号或工单号）")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"--note": true,
	})

	done, err := ParseFlagSet(flagSet, flags, scopeUsage)
	if done {
		return err
	}
	if err != nil {
		return err
	}

	if len(positional) == 0 {
		return errors.New("用法: pwncamera scope set <规则>（示例：192.168.1.0/24,!192.168.1.1）")
	}

	spec := strings.Join(positional, ",")
	policy, err := storage.ParseScopeSpec(spec, storage.ScopePath())
	if err != nil {
		return err
	}

	config := &model.ScopeConfig{
		Allowed: policy.AllowedSpecs(),
		Denied:  policy.DeniedSpecs(),
		Note:    strings.TrimSpace(*note),
	}

	if err := storage.SaveScopeConfig(config); err != nil {
		return fmt.Errorf("保存授权边界失败: %w", err)
	}

	policy.Note = config.Note
	storage.SetActiveScope(policy)

	utilities.Success("已保存授权边界到 %s", storage.ScopePath())
	utilities.Block([]utilities.KeyValue{
		{Key: "允许范围", Value: strings.Join(config.Allowed, ", ")},
		{Key: "排除范围", Value: emptyOrJoin(config.Denied)},
		{Key: "备注", Value: emptyOrValue(config.Note)},
	}, 2)

	return nil
}

// scopeCheck 校验单个目标或网段是否在当前授权边界内。
func scopeCheck(arguments []string) error {
	if len(arguments) == 0 {
		return errors.New("用法: pwncamera scope check <目标|CIDR>")
	}

	target := strings.TrimSpace(arguments[0])
	policy := storage.ActiveScope()
	if policy == nil {
		utilities.Warn("当前未启用授权边界，目标 %s 默认放行", target)
		return nil
	}

	if err := policy.CheckCIDR(target); err != nil {
		utilities.Error("越界拦截：%s", err.Error())
		return err
	}

	utilities.Success("允许访问：%s（匹配范围：%s）", target, policy.Summary())
	return nil
}

// scopeClear 清空本地 ~/.pwncamera/scope.yaml。
func scopeClear() error {
	if _, err := os.Stat(storage.ScopePath()); errors.Is(err, os.ErrNotExist) {
		utilities.Info("本地尚未保存授权边界文件")
		return nil
	}

	confirmed, err := utilities.Confirm("确认清空本地授权边界配置（解除范围限制）?", false)
	if err != nil || !confirmed {
		utilities.Info("已取消")
		return nil
	}

	removed, err := storage.ClearScopeConfig()
	if err != nil {
		return fmt.Errorf("删除授权边界配置失败: %w", err)
	}

	storage.SetActiveScope(nil)

	if removed {
		utilities.Success("已清空授权边界配置: %s", storage.ScopePath())
	} else {
		utilities.Info("本地尚未保存授权边界文件")
	}

	return nil
}

// scopeLog 读取并展示最近的 JSONL 审计日志。
func scopeLog(arguments []string) error {
	flagSet := NewFlagSet("scope log")
	filePath := flagSet.String("file", "", "审计日志路径（留空使用当前激活路径或默认路径）")
	limit := flagSet.Int("limit", 20, "最多显示最近 N 条记录（0 表示全部）")

	flags, _ := SplitArguments(arguments, map[string]bool{
		"--file": true, "--limit": true,
	})

	done, err := ParseFlagSet(flagSet, flags, scopeUsage)
	if done {
		return err
	}
	if err != nil {
		return err
	}

	if *limit < 0 {
		return errors.New("--limit 不能为负数")
	}

	targetFile := strings.TrimSpace(*filePath)
	if targetFile == "" {
		targetFile = storage.ActiveAuditLogPath()
	}
	if targetFile == "" {
		targetFile = storage.DefaultAuditLogPath()
	}

	entries, err := storage.ReadAuditEntries(targetFile, *limit)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			utilities.Info("审计日志尚不存在: %s", targetFile)
			return nil
		}

		return fmt.Errorf("读取审计日志失败: %w", err)
	}

	if len(entries) == 0 {
		utilities.Info("审计日志为空: %s", targetFile)
		return nil
	}

	rows := make([][]string, 0, len(entries))
	for _, entry := range entries {
		cmdLabel := entry.Command
		if entry.Action != "" {
			cmdLabel += " " + entry.Action
		}
		if entry.Destructive {
			cmdLabel += " [破坏]"
		}

		rows = append(rows, []string{
			entry.Timestamp,
			entry.Source,
			cmdLabel,
			emptyOrValue(entry.Target),
			auditStatusLabel(entry.Status),
			fmt.Sprintf("%dms", entry.DurationMs),
		})
	}

	utilities.Table(fmt.Sprintf("审计日志（最近 %d 条）", len(entries)),
		[]string{"时间", "来源", "命令", "目标", "状态", "耗时"}, rows)
	utilities.Info("文件 %s", utilities.Dim(targetFile))

	return nil
}

func auditStatusLabel(status string) string {
	switch status {
	case "success":
		return "成功"
	case "blocked":
		return "越界拦截"
	case "failed":
		return "失败"
	case "cancelled":
		return "已中止"
	default:
		return status
	}
}

func emptyOrJoin(values []string) string {
	if len(values) == 0 {
		return placeholderDash
	}

	return strings.Join(values, ", ")
}

func emptyOrValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return placeholderDash
	}

	return value
}
