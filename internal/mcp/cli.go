package mcp

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const cliUsage = `用法 / Usage:
  pwncamera mcp                        以 MCP 服务端运行（stdio，JSON-RPC 2.0）
  pwncamera mcp -v                     同时输出逐条报文（凭据自动脱敏）与工具输出预览（stderr）
  pwncamera mcp --scope <规则>         启用授权边界护栏（仅允许访问指定 IP/CIDR）
  pwncamera mcp --audit-log <文件|auto> 开启 JSONL 审计日志
  pwncamera mcp --max-output <字节>    限制单次工具文本输出上限（默认 524288 字节）
  pwncamera mcp --help                 显示本帮助

日志与护栏 / Logging & Guardrails:
  格式    HH:MM:SS.mmm pid:<pid> [<通道>] <事件> <结构化字段…>
          事件：START / INIT / NOTIFY / RPC -> / RPC <- / RPC ERR / WARN / DEBUG / EXIT
          通道在 initialize 之前是 stdio，握手之后换成客户端名
          示例：19:13:44.511 pid:2245 [opencode      ] RPC <-   id=1 method=tools/list 19 tools (17.2 KB) [0.1ms]
  默认    START（版本/规模/边界）+ INIT 握手 + RPC ->/<-/ERR（每次工具调用与应答）
          + EXIT（退出原因、报文数、错误数、总耗时）
  详细    -v / --verbose、PWNCAMERA_MCP_VERBOSE=1，或客户端调用 logging/setLevel(debug)
          额外输出 DEBUG 行：脱敏后的报文原文、应答原文与工具输出预览
  边界    --scope <规则>、PWNCAMERA_SCOPE 或 ~/.pwncamera/scope.yaml
          任何越界目标在发起网络请求前都会被硬拦截
  审计    --audit-log <路径|auto> 或 PWNCAMERA_AUDIT_LOG
          将每次 MCP 工具调用与越界拦截追加写入 JSONL 文件
  所有日志只写 stderr；stdout 只走 JSON-RPC 报文，不会被日志污染

客户端配置示例 / Client config (Claude Desktop / Cursor):
  {
    "mcpServers": {
      "pwncamera": {
        "command": "pwncamera",
        "args": ["mcp", "--scope", "192.168.1.0/24", "--audit-log", "auto"]
      }
    }
  }

能力 / Capabilities:
  - Tools (19): discover_devices、hunt_lan、scan_target、audit_target、diff_reports、
    onvif_query、onvif_control、rtsp_banner、rtsp_probe、rtsp_inspect、rtsp_bruteforce、
    rtsp_channels、rtsp_snapshot、scope_status、vendors_list、cache_manage、update_check、
    pwncamera_version、pwncamera_help（全部带 MCP ToolAnnotations）
  - Resources: pwncamera://status、pwncamera://scope、pwncamera://cache、
    pwncamera://audit/recent、pwncamera://man/{page}
  - Prompts: assess-camera、lan-discovery、offline-cve-triage、remediation-verify
  - Logging: 支持 logging/setLevel（RFC 5424 级别）

说明 / Notes:
  - 通过 stdin/stdout 讲 MCP，日志走 stderr；
  - 仅对已授权目标使用；reboot/reset/deface/undeface 与 cache clear 需要 confirm=true。`

// Run 是 `pwncamera mcp` 子命令的实现：启动 stdio MCP 服务端。
func Run(arguments []string) error {
	verbose := verboseFromEnvironment()
	scopeSpec := ""
	auditLog := ""
	maxOutputBytes := 0

	for index := 0; index < len(arguments); index++ {
		argument := arguments[index]

		switch {
		case argument == "-h" || argument == "--help":
			utilities.Println(cliUsage)
			return nil
		case argument == "-v" || argument == "--verbose":
			verbose = true
		case argument == "--scope":
			if index+1 >= len(arguments) {
				return fmt.Errorf("--scope 需要指定授权范围（如 192.168.1.0/24）")
			}

			index++
			scopeSpec = arguments[index]
		case strings.HasPrefix(argument, "--scope="):
			scopeSpec = strings.TrimPrefix(argument, "--scope=")
		case argument == "--audit-log":
			if index+1 >= len(arguments) {
				return fmt.Errorf("--audit-log 需要指定日志路径（或 auto）")
			}

			index++
			auditLog = arguments[index]
		case strings.HasPrefix(argument, "--audit-log="):
			auditLog = strings.TrimPrefix(argument, "--audit-log=")
		case argument == "--max-output":
			if index+1 >= len(arguments) {
				return fmt.Errorf("--max-output 需要指定最大字节数（如 524288）")
			}

			index++
			parsed, Err := ParseMaxOutput(arguments[index])
			if Err != nil {
				return Err
			}
			maxOutputBytes = parsed
		case strings.HasPrefix(argument, "--max-output="):
			parsed, Err := ParseMaxOutput(strings.TrimPrefix(argument, "--max-output="))
			if Err != nil {
				return Err
			}
			maxOutputBytes = parsed
		default:
			return fmt.Errorf("未知参数: %s（MCP 服务端通过 stdio 通信；用 --help 看配置示例）", argument)
		}
	}

	// 兼容独立二进制 cmd/mcp（未经过 app.Run 初始化）：此处补齐边界与审计配置。
	if scopeSpec != "" || storage.ActiveScope() == nil {
		policy, Err := storage.ResolveActiveScope(scopeSpec)
		if Err != nil {
			return Err
		}

		storage.SetActiveScope(policy)
	}

	if auditLog != "" || storage.ActiveAuditLogPath() == "" {
		storage.SetActiveAuditLogPath(storage.ResolveAuditLogPath(auditLog))
	}

	// 启动信息由 ServeWithOptions 统一输出 START 行：所有入口
	//（`pwncamera mcp` / 独立 cmd/mcp / 嵌入式调用）格式一致。
	return ServeWithOptions(os.Stdin, os.Stdout, os.Stderr, Options{
		Verbose:        verbose,
		MaxOutputBytes: maxOutputBytes,
	})
}

func ParseMaxOutput(raw string) (int, error) {
	value, Err := strconv.Atoi(strings.TrimSpace(raw))
	if Err != nil || value < 1024 {
		return 0, fmt.Errorf("--max-output 必须是不小于 1024 的整数字节数，收到 %q", raw)
	}

	return value, nil
}

// verboseFromEnvironment 读取详细日志开关：
// MCP 专用变量优先，其次沿用全局 PWNCAMERA_VERBOSE。
func verboseFromEnvironment() bool {
	for _, name := range []string{"PWNCAMERA_MCP_VERBOSE", "PWNCAMERA_VERBOSE"} {
		switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
		case "1", "true", "yes", "on":
			return true
		}
	}

	return false
}
