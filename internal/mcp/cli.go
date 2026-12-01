package mcp

import (
	"fmt"
	"os"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const cliUsage = `用法 / Usage:
  pwncamera mcp                 以 MCP 服务端运行（stdio，JSON-RPC 2.0）
  pwncamera mcp --help          显示本帮助

客户端配置示例 / Client config (Claude Desktop / Cursor):
  {
    "mcpServers": {
      "pwncamera": { "command": "pwncamera", "args": ["mcp"] }
    }
  }

说明 / Notes:
  - 通过 stdin/stdout 讲 MCP，日志走 stderr；
  - 仅对已授权目标使用；reboot/reset/deface/undeface 需要 confirm=true；
  - 工具列表：discover_devices、hunt_lan、scan_target、onvif_query、onvif_control、
    rtsp_banner、rtsp_probe、rtsp_bruteforce、rtsp_channels、rtsp_snapshot、
    vendors_list、cache_manage、update_check、pwncamera_version、pwncamera_help。
  - English: starts an MCP stdio server exposing pwncamera tools; authorized
    targets only; destructive tools require confirm=true.`

// Run 是 `pwncamera mcp` 子命令的实现：启动 stdio MCP 服务端。
func Run(arguments []string) error {
	for _, argument := range arguments {
		switch argument {
		case "-h", "--help":
			utilities.Println(cliUsage)
			return nil
		default:
			return fmt.Errorf("未知参数: %s（MCP 服务端通过 stdio 通信；用 --help 看配置示例）", argument)
		}
	}

	fmt.Fprintf(os.Stderr, "[mcp] %s %s MCP 服务已启动（stdio / JSON-RPC 2.0）\n",
		constants.TOOL_NAME, serverVersion())
	fmt.Fprintf(os.Stderr, "[mcp] 仅限已授权目标；危险动作需 confirm=true\n")

	return Serve(os.Stdin, os.Stdout, os.Stderr)
}
