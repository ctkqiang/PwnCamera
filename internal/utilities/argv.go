package utilities

import (
	"errors"
	"net"
	"os"

	"github.com/ctkqiang/pwncamera/internal/model"
)

// ErrInterrupted 表示用户主动中止（CTRL-C）。
//
// 与普通错误分开的原因在退出码：脚本用 2 区分「用户叫停」与
// 「扫描失败（1）」，脚本因此能区分「用户叫停」与「真的失败」。
var ErrInterrupted = errors.New("已由用户中止")

// 子命令注册表：main.go 只负责登记，分发逻辑留在这里，
// 与 wifisec 的 utilities.ArgumentsHandler 保持同一形状。

var globalCommandRegistry = make(map[string]CommandFunction)

type CommandFunction func(arguments []string) error

func RegisterCommand(name string, targetFunction CommandFunction) {
	globalCommandRegistry[name] = targetFunction
}

// ArgumentsHandler 分发 `pwncamera <子命令> [参数...]`。
// 裸跑进 help；首参是 IP 时按直觉路由到 scan，
// 让 `pwncamera 192.168.1.10` 与 `pwncamera scan 192.168.1.10` 等价。
func ArgumentsHandler() {
	ArgumentsHandlerWithArgs(os.Args[1:])
}

// ArgumentsHandlerWithArgs 按指定参数列表分发子命令，供全局护栏开关剥离后调用。
func ArgumentsHandlerWithArgs(args []string) {
	var command model.Command

	if len(args) == 0 {
		command = model.Command{Name: "help"}
	} else {
		command = model.Command{
			Name:      args[0],
			Arguments: args[1:],
		}
	}

	targetFunction, exists := globalCommandRegistry[command.Name]
	if !exists {
		if net.ParseIP(command.Name) != nil {
			if scanHandler, ok := globalCommandRegistry["scan"]; ok {
				full := append([]string{command.Name}, command.Arguments...)

				if executionError := scanHandler(full); executionError != nil {
					Printf("执行错误: %v\n", executionError)
					os.Exit(1)
				}

				return
			}
		}

		Printf("错误: 未知函数 '%s'\n", command.Name)
		Printf("用法: %s <函数名> [参数...]\n", os.Args[0])
		Printf("提示: 直接运行 %s help 查看全部子命令\n", os.Args[0])
		os.Exit(1)
	}

	if executionError := targetFunction(command.Arguments); executionError != nil {
		if errors.Is(executionError, ErrInterrupted) {
			Println("已中止")
			os.Exit(2)
		}

		Printf("执行错误: %v\n", executionError)
		os.Exit(1)
	}
}

// Commands 返回已注册的子命令名，帮助文本按名称排序输出。
func Commands() []string {
	names := make([]string, 0, len(globalCommandRegistry))
	for name := range globalCommandRegistry {
		names = append(names, name)
	}

	return names
}
