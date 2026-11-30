// man.go 提供离线手册。页面以 Markdown 形式编进二进制，与 wifisec 的
// internal/man/pages 同构：新增子命令时补一个 .md 即可，不需要改代码。
package functions

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/man"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// Man 是 man 子命令的实现。
func Man(arguments []string) error {
	if len(arguments) == 0 {
		pages := man.Pages()
		sort.Strings(pages)

		utilities.Println()
		utilities.Printf("%s（%d）\n", utilities.Cyan("可用手册页"), len(pages))

		width := 0
		for _, page := range pages {
			if current := utilities.Width(page); current > width {
				width = current
			}
		}

		for _, page := range pages {
			padding := strings.Repeat(" ", width-utilities.Width(page))
			utilities.Printf("  %s%s  %s\n", utilities.Green(page), padding, utilities.Dim(man.Summary(page)))
		}

		utilities.Printf("\n运行 %s 查看正文。\n\n", utilities.Dim("pwncamera man <页面>"))

		return nil
	}

	page := strings.ToLower(strings.TrimSpace(arguments[0]))

	if page == "-h" || page == "--help" {
		printUsage(manUsage)
		return nil
	}

	content, ok := man.Page(page)
	if !ok {
		available := man.Pages()
		sort.Strings(available)

		return fmt.Errorf("没有手册页 %q\n可用页面: %s", page, strings.Join(available, ", "))
	}

	utilities.Println(content)

	return nil
}
