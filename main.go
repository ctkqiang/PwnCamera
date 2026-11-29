// 根包入口：让下面的安装路径也能直接得到 pwncamera 二进制——
//
//	go install github.com/ctkqiang/pwncamera@latest
//
// 与 cmd/pwncamera 共用 internal/app 的注册与启动逻辑。
package main

import "github.com/ctkqiang/pwncamera/internal/app"

func main() {
	app.Run()
}
