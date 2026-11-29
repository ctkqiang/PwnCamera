// man.go 提供离线手册。页面以 Markdown 形式编进二进制，与 wifisec 的
// internal/man/pages 同构：新增子命令时补一个 .md 即可，不需要改代码。
package functions

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/man"
)

// Man 是 man 子命令的实现。
func Man(arguments []string) error {
	if len(arguments) == 0 {
		pages := man.Pages()
		sort.Strings(pages)

		fmt.Println()
		fmt.Printf("%s可用手册页（%d）%s\n", constants.ColorCyan, len(pages), constants.ColorReset)

		for _, page := range pages {
			fmt.Printf("  %-12s %s\n", page, man.Summary(page))
		}

		fmt.Printf("\n运行 %spwncamera man <页面>%s 查看正文。\n\n", constants.ColorBold, constants.ColorReset)

		return nil
	}

	page := strings.ToLower(strings.TrimSpace(arguments[0]))

	content, ok := man.Page(page)
	if !ok {
		available := man.Pages()
		sort.Strings(available)

		return fmt.Errorf("没有手册页 %q\n可用页面: %s", page, strings.Join(available, ", "))
	}

	fmt.Println(content)

	return nil
}
