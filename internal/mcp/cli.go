package mcp

import (
	"fmt"
	"os"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const cliUsage = `用法 / Usage:
  pwncamera mcp                 以 MCP 服务端运行（stdio，JSON-RPC 2.0）
  pwncamera mcp -v              同时输出逐条报文与工具输出预览（stderr）
  pwncamera mcp --help          显示本帮助

日志 / Logging:
  默认    启动信息 + 每次请求（method / id / 工具名）+ 耗时与输出大小 + 错误
  详细    -v / --verbose，或 PWNCAMERA_MCP_VERBOSE=1
          额外输出报文原文、应答原文与工具输出预览
  所有日志只写 stderr；stdout 只走 JSON-RPC 报文，不会被日志污染

客户端配置示例 / Client config (Claude Desktop / Cursor):
  {
    "mcpServers": {
      "pwncamera": { "command": "pwncamera", "args": ["mcp"] }
    }
  }

说明 / Notes:
  - 通过 stdin/stdout 讲 MCP，日志走 stderr；
  - 仅对已授权目标使用；reboot/reset/deface/undeface 需要 confirm=true；
  - 工具列表：discover_devices、hunt_lan、scan_target、audit_target、onvif_query、onvif_control、
    rtsp_banner、rtsp_probe、rtsp_bruteforce、rtsp_channels、rtsp_snapshot、
    vendors_list、cache_manage、update_check、pwncamera_version、pwncamera_help。
  - English: starts an MCP stdio server exposing pwncamera tools; authorized
    targets only; destructive tools require confirm=true. Logs go to stderr;
    add -v (or PWNCAMERA_MCP_VERBOSE=1) for per-message traces and tool output previews.`

// Run 是 `pwncamera mcp` 子命令的实现：启动 stdio MCP 服务端。
func Run(arguments []string) error {
	verbose := verboseFromEnvironment()

	for _, argument := range arguments {
		switch argument {
		case "-h", "--help":
			utilities.Println(cliUsage)
			return nil
		case "-v", "--verbose":
			verbose = true
		default:
			return fmt.Errorf("未知参数: %s（MCP 服务端通过 stdio 通信；用 --help 看配置示例）", argument)
		}
	}

	// 启动信息是排障的第一落点：版本、工具规模、协议版本、pid 一次说清。
	// 客户端日志窗口里能看到 pid，才能在进程列表里对上号。
	logMode := "默认（请求 / 耗时 / 错误）"
	if verbose {
		logMode = "详细（含报文原文与工具输出预览）"
	}

	fmt.Fprintf(os.Stderr, "[mcp] pwncamera %s MCP 服务已启动（stdio / JSON-RPC 2.0）\n",
		constants.EffectiveVersion())
	fmt.Fprintf(os.Stderr, "[mcp] 工具 %d 个 · 协议 %s · pid %d\n",
		len(registeredToolNames()), strings.Join(supportedProtocolVersions, " / "), os.Getpid())
	fmt.Fprintf(os.Stderr, "[mcp] 日志: %s\n", logMode)
	fmt.Fprintf(os.Stderr, "[mcp] 仅限已授权目标；危险动作需 confirm=true\n")

	if !verbose {
		fmt.Fprintf(os.Stderr, "[mcp] 排障：-v / --verbose 或 PWNCAMERA_MCP_VERBOSE=1 输出逐条报文\n")
	}

	return ServeWithOptions(os.Stdin, os.Stdout, os.Stderr, Options{Verbose: verbose})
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
