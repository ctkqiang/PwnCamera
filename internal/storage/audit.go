// audit.go 实现追加写 JSONL 审计日志（--audit-log / PWNCAMERA_AUDIT_LOG）。
//
// 设计取舍：
//   - 按需开启（默认不写盘），避免日常排查产生多余文件；
//   - 每条记录一行 UTF-8 JSON，方便 jq / SIEM / 渗透报告脚本直接消费；
//   - 文件权限固定 0600，且受互斥锁保护，防止并发扫描写串行。
package storage

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
)

var (
	auditStateMu sync.RWMutex
	auditLogPath string
	auditSource  = "cli"
	auditWriteMu sync.Mutex
)

// SetAuditSource 设置审计记录的默认来源（"cli" 或 "mcp"）。
func SetAuditSource(source string) {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		trimmed = "cli"
	}

	auditStateMu.Lock()
	auditSource = trimmed
	auditStateMu.Unlock()
}

// AuditSource 返回当前审计记录的默认来源。
func AuditSource() string {
	auditStateMu.RLock()
	defer auditStateMu.RUnlock()

	return auditSource
}

// ResolveAuditLogPath 按「命令行 --audit-log > 环境变量 PWNCAMERA_AUDIT_LOG」解析日志路径。
// 传 "auto" 时展开为默认路径 ~/.pwncamera/audit.jsonl。
func ResolveAuditLogPath(cliPath string) string {
	candidate := strings.TrimSpace(cliPath)
	if candidate == "" {
		candidate = strings.TrimSpace(os.Getenv("PWNCAMERA_AUDIT_LOG"))
	}

	if candidate == "" {
		return ""
	}

	if strings.EqualFold(candidate, "auto") {
		return DefaultAuditLogPath()
	}

	if strings.HasPrefix(candidate, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			candidate = filepath.Join(home, strings.TrimPrefix(candidate, "~"))
		}
	}

	return candidate
}

// SetActiveAuditLogPath 设置进程当前生效的审计日志路径；传空串表示关闭。
func SetActiveAuditLogPath(path string) {
	auditStateMu.Lock()
	auditLogPath = strings.TrimSpace(path)
	auditStateMu.Unlock()
}

// ActiveAuditLogPath 返回当前生效的审计日志路径。
func ActiveAuditLogPath() string {
	auditStateMu.RLock()
	defer auditStateMu.RUnlock()

	return auditLogPath
}

// RecordAudit 向当前激活的审计日志追加一条 JSONL 记录；未启用时直接返回 nil。
func RecordAudit(entry model.AuditEntry) error {
	path := ActiveAuditLogPath()
	if path == "" {
		return nil
	}

	return AppendAuditEntry(path, entry)
}

// AppendAuditEntry 将单条审计记录追加写入指定 JSONL 文件。
func AppendAuditEntry(path string, entry model.AuditEntry) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return errors.New("审计日志路径为空")
	}

	if entry.Timestamp == "" {
		entry.Timestamp = utcNow()
	}

	if entry.Source == "" {
		entry.Source = AuditSource()
	}

	encoded, err := json.Marshal(entry)
	if err != nil {
		return err
	}

	auditWriteMu.Lock()
	defer auditWriteMu.Unlock()

	if err := os.MkdirAll(filepath.Dir(trimmed), constants.DIR_PERMISSION); err != nil {
		return err
	}

	file, err := os.OpenFile(trimmed, os.O_CREATE|os.O_APPEND|os.O_WRONLY, constants.FILE_PERMISSION)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()

	if _, err := file.Write(append(encoded, '\n')); err != nil {
		return err
	}

	return nil
}

// ReadAuditEntries 读取指定审计日志文件（最近 limit 条；limit <= 0 返回全部）。
func ReadAuditEntries(path string, limit int) ([]model.AuditEntry, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	entries := make([]model.AuditEntry, 0, 32)
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var entry model.AuditEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}

		entries = append(entries, entry)
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	if limit > 0 && len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}

	return entries, nil
}
