// Package man 提供编进二进制的手册页。
//
// 用 embed + Markdown 而不是 man 格式：输出直接进终端，Markdown 的
// 标题/列表在纯文本里可读性反而更好，也省掉一层 roff 解析。
package man

import (
	"embed"
	"strings"
)

//go:embed pages/*.md
var pages embed.FS

// 手册页清单在编译期由 embed 决定；这里不维护第二份列表，避免漏登记。

// Page 返回指定页面的正文。
func Page(name string) (string, bool) {
	raw, err := pages.ReadFile("pages/" + name + ".md")
	if err != nil {
		return "", false
	}

	return strings.TrimSpace(string(raw)), true
}

// Pages 返回全部页面名（文件名去掉 .md）。
func Pages() []string {
	entries, err := pages.ReadDir("pages")
	if err != nil {
		return nil
	}

	names := make([]string, 0, len(entries))

	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".md") {
			continue
		}

		names = append(names, strings.TrimSuffix(name, ".md"))
	}

	return names
}

// Summary 取页面首行的「标题」当作一句话摘要。
// 约定：每个页面第一行是 "# 名称 — 摘要"，横线之后即摘要。
func Summary(name string) string {
	content, ok := Page(name)
	if !ok {
		return ""
	}

	lines := strings.SplitN(content, "\n", 2)
	title := strings.TrimSpace(lines[0])
	title = strings.TrimPrefix(title, "#")
	title = strings.TrimSpace(title)

	separator := strings.Index(title, "—")
	if separator < 0 {
		return title
	}

	return strings.TrimSpace(title[separator+len("—"):])
}
