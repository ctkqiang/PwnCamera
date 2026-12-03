// pwncamera 是命令行入口。真正的注册与启动逻辑在 internal/app，
// 这里保持一行，让两条 go install 路径共用同一份实现。
package main

import (
	"github.com/ctkqiang/pwncamera/internal/app"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

func main() {
	utilities.ClearScreen()
	app.Run()
}
