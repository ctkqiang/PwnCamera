// version.go 实现 `pwncamera version`。
//
// 单独成命令而不是只做 --version：脚本里 `pwncamera version` 比解析
// help 文本稳定得多；同时输出 GOOS/GOARCH，便于排查「装错架构」。
package functions

import (
	"fmt"
	"runtime"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const versionUsage = `用法: pwncamera version

输出当前版本、构建平台与缓存根目录。`

// Version 输出构建信息。
func Version(arguments []string) error {
	for _, argument := range arguments {
		if argument == "-h" || argument == "--help" {
			printUsage(versionUsage)
			return nil
		}
	}

	utilities.KeyValues([]utilities.KeyValue{
		{Key: "版本", Value: constants.EffectiveVersion()},
		{Key: "代号", Value: constants.CODENAME},
		{Key: "平台", Value: fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH)},
		{Key: "Go", Value: runtime.Version()},
		{Key: "仓库", Value: constants.REPO},
		{Key: "数据目录", Value: storage.Runtime().Root},
	})

	return nil
}
