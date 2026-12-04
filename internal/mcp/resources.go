// resources.go 实现 MCP Resources 能力（resources/list、resources/templates/list、resources/read）。
//
// 所有资源均为只读视图，绝不暴露明文设备口令：
//   - pwncamera://status       运行状态、授权边界、审计与缓存统计（JSON）
//   - pwncamera://scope        当前授权边界与审计状态（纯文本）
//   - pwncamera://cache        本地目标缓存摘要与加密状态（不含明文口令）
//   - pwncamera://audit/recent 最近 50 条 JSONL 审计日志（JSON）
//   - pwncamera://man/{page}   内嵌离线手册页（Markdown，资源模板）
package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/functions"
	"github.com/ctkqiang/pwncamera/internal/man"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/storage"
)

const (
	uriStatus      = "pwncamera://status"
	uriScope       = "pwncamera://scope"
	uriCache       = "pwncamera://cache"
	uriAuditRecent = "pwncamera://audit/recent"
	uriManPrefix   = "pwncamera://man/"
	uriManTemplate = "pwncamera://man/{page}"
)

// resourceList 返回静态只读资源清单。
func (s *server) resourceList() []any {
	return []any{
		map[string]any{
			"uri":         uriStatus,
			"name":        "status",
			"title":       "运行状态 / Runtime Status",
			"description": bilingual("pwncamera 版本、平台、工具数、授权边界、审计日志与缓存加密概览。", "Runtime status: version, platform, tools count, active scope, audit log, and cache vault stats."),
			"mimeType":    "application/json",
		},
		map[string]any{
			"uri":         uriScope,
			"name":        "scope",
			"title":       "授权边界状态 / Authorization Scope",
			"description": bilingual("当前生效的授权边界白名单、排除规则与审计日志配置。", "Active authorization scope allowlist/denylist and audit log status."),
			"mimeType":    "text/plain",
		},
		map[string]any{
			"uri":         uriCache,
			"name":        "cache",
			"title":       "本地缓存摘要 / Local Cache Summary",
			"description": bilingual("已缓存的目标清单与 AES-256-GCM 加密状态（不含明文口令）。", "Cached targets summary and AES-256-GCM vault status (no plaintext passwords)."),
			"mimeType":    "text/plain",
		},
		map[string]any{
			"uri":         uriAuditRecent,
			"name":        "audit_recent",
			"title":       "最近审计日志 / Recent Audit Log",
			"description": bilingual("最近 50 条 JSONL 审计日志记录（工具调用、目标、耗时与拦截记录）。", "Up to 50 most recent JSONL audit log entries (tool calls, targets, durations, and scope blocks)."),
			"mimeType":    "application/json",
		},
	}
}

// resourceTemplateList 返回动态资源模板清单。
func (s *server) resourceTemplateList() []any {
	pages := man.Pages()
	sort.Strings(pages)

	pageList := strings.Join(pages, ", ")

	return []any{
		map[string]any{
			"uriTemplate": uriManTemplate,
			"name":        "manual_page",
			"title":       "离线手册页 / Offline Manual Page",
			"description": bilingual(
				"读取编进二进制的离线 Markdown 手册页。可用页面："+pageList,
				"Read an embedded offline Markdown manual page. Available pages: "+pageList,
			),
			"mimeType": "text/markdown",
		},
	}
}

// handleResourceRead 处理 resources/read 请求。
func (s *server) handleResourceRead(incoming request) error {
	if incoming.isNotification() {
		return nil
	}

	if len(incoming.Params) == 0 {
		return s.writeError(incoming.ID, codeInvalidParams, "resources/read 缺少参数", nil)
	}

	var params struct {
		URI string `json:"uri"`
	}

	if err := json.Unmarshal(incoming.Params, &params); err != nil {
		return s.writeError(incoming.ID, codeInvalidParams, "参数解析失败: "+err.Error(), nil)
	}

	uri := strings.TrimSpace(params.URI)
	if uri == "" {
		return s.writeError(incoming.ID, codeInvalidParams, "resources/read 缺少 uri 参数", nil)
	}

	mimeType, text, code, err := s.readResource(uri)
	if err != nil {
		return s.writeError(incoming.ID, code, err.Error(), map[string]any{
			"uri": uri,
		})
	}

	return s.writeResult(incoming.ID, map[string]any{
		"contents": []any{
			map[string]any{
				"uri":      uri,
				"mimeType": mimeType,
				"text":     text,
			},
		},
	})
}

func (s *server) readResource(uri string) (mimeType string, text string, errCode int, err error) {
	switch uri {
	case uriStatus:
		return "application/json", s.renderStatusResource(), 0, nil

	case uriScope:
		output, captureErr := capture(func() error { return functions.Scope([]string{"show"}) })
		if captureErr != nil {
			return "", "", codeInternalError, captureErr
		}

		return "text/plain", strings.TrimSpace(output), 0, nil

	case uriCache:
		listOut, listErr := capture(func() error { return functions.Cache([]string{"list"}) })
		if listErr != nil {
			return "", "", codeInternalError, listErr
		}

		statusOut, statusErr := capture(func() error { return functions.Cache([]string{"status"}) })
		if statusErr != nil {
			return "", "", codeInternalError, statusErr
		}

		combined := strings.TrimSpace(listOut)
		if trimmedStatus := strings.TrimSpace(statusOut); trimmedStatus != "" {
			if combined != "" {
				combined += "\n\n"
			}
			combined += trimmedStatus
		}

		return "text/plain", combined, 0, nil

	case uriAuditRecent:
		return "application/json", renderRecentAuditResource(), 0, nil
	}

	if strings.HasPrefix(uri, uriManPrefix) {
		page := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(uri, uriManPrefix)))
		if page == "" || strings.ContainsAny(page, "/\\.") {
			return "", "", codeInvalidParams, fmt.Errorf("非法的手册页名称: %q", page)
		}

		content, ok := man.Page(page)
		if !ok {
			pages := man.Pages()
			sort.Strings(pages)

			return "", "", codeResourceNotFound, fmt.Errorf("未找到手册页 %q（可用：%s）", page, strings.Join(pages, ", "))
		}

		return "text/markdown", content, 0, nil
	}

	return "", "", codeResourceNotFound, fmt.Errorf("未找到资源: %s", uri)
}

func (s *server) renderStatusResource() string {
	totalCache, encryptedCache, plaintextCache := storage.CacheVaultStats()

	scopeInfo := map[string]any{
		"enabled": false,
	}
	if policy := storage.ActiveScope(); policy != nil {
		scopeInfo = map[string]any{
			"enabled": true,
			"source":  policy.Source,
			"summary": policy.Summary(),
			"allowed": policy.AllowedSpecs(),
			"denied":  policy.DeniedSpecs(),
		}
	}

	auditPath := storage.ActiveAuditLogPath()
	auditInfo := map[string]any{
		"enabled": auditPath != "",
		"path":    auditPath,
	}

	pages := man.Pages()
	sort.Strings(pages)

	doc := map[string]any{
		"name":              "pwncamera",
		"version":           serverVersion(),
		"platform":          runtime.GOOS + "/" + runtime.GOARCH,
		"protocol_versions": supportedProtocolVersions,
		"tools_count":       len(s.tools),
		"tools":             s.toolNames(),
		"manual_pages":      pages,
		"scope":             scopeInfo,
		"audit_log":         auditInfo,
		"cache": map[string]any{
			"dir":       storage.Runtime().Cache,
			"total":     totalCache,
			"encrypted": encryptedCache,
			"plaintext": plaintextCache,
			"vault_key": storage.VaultPassphrase() != "",
		},
	}

	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "{}"
	}

	return string(encoded)
}

func renderRecentAuditResource() string {
	path := storage.ActiveAuditLogPath()
	active := path != ""
	if path == "" {
		path = storage.DefaultAuditLogPath()
	}

	entries, err := storage.ReadAuditEntries(path, 50)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			entries = []model.AuditEntry{}
		} else {
			payload, _ := json.MarshalIndent(map[string]any{
				"active": active,
				"path":   path,
				"error":  err.Error(),
			}, "", "  ")
			return string(payload)
		}
	}

	if entries == nil {
		entries = []model.AuditEntry{}
	}

	encoded, err := json.MarshalIndent(map[string]any{
		"active":  active,
		"path":    path,
		"count":   len(entries),
		"entries": entries,
	}, "", "  ")
	if err != nil {
		return "{}"
	}

	return string(encoded)
}
