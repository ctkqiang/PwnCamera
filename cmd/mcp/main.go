// cmd/mcp 是独立的 MCP 服务端入口，供不方便用 `pwncamera mcp` 的客户端
// 直接指定可执行文件路径：
//
//	go build -o pwncamera-mcp ./cmd/mcp
//
// 与 `pwncamera mcp` 完全等价：stdin/stdout 讲 MCP，stderr 打日志。
package main

import (
	"fmt"
	"os"

	"github.com/ctkqiang/pwncamera/internal/mcp"
)

func main() {
	// 复用 mcp.Run：--help 打印用法，其余参数交给 Serve。
	// 这样独立二进制与 `pwncamera mcp` 的行为完全一致。
	if err := mcp.Run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "[mcp] 服务异常退出: %v\n", err)
		os.Exit(1)
	}
}
