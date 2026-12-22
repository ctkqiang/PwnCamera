// locate_page_test.go 钉住「信号定位」页的可测试逻辑：
// 页签顺序、间隔选择、状态/趋势本地化，以及页面能否在两种语言下重建。
package main

import (
	"strings"
	"testing"
	"time"

	fyneTest "fyne.io/fyne/v2/test"
)

// TestLocateTabOrder 保证底部导航顺序：发现 → 定位 → 公共源 → 终端 → 设置。
func TestLocateTabOrder(t *testing.T) {
	if !(tabIndexDiscover < tabIndexLocate &&
		tabIndexLocate < tabIndexFeeds &&
		tabIndexFeeds < tabIndexTerminal &&
		tabIndexTerminal < tabIndexPreferences) {
		t.Fatalf("页签索引顺序错误: discover=%d locate=%d feeds=%d terminal=%d preferences=%d",
			tabIndexDiscover, tabIndexLocate, tabIndexFeeds, tabIndexTerminal, tabIndexPreferences)
	}

	if tabIndexLocate != 1 {
		t.Errorf("定位页应紧跟发现页（索引 1），实际 %d", tabIndexLocate)
	}
}

// TestLocateIntervalSelection 覆盖间隔下拉：默认 2s，只接受 1-60 的整数。
func TestLocateIntervalSelection(t *testing.T) {
	state := &appState{}
	state.initLocateState()

	if got := state.locateIntervalChoice(); got != "2" {
		t.Errorf("默认间隔选项 = %q，期望 2", got)
	}

	if state.locate.interval != 2*time.Second {
		t.Errorf("默认间隔 = %s，期望 2s", state.locate.interval)
	}

	state.applyLocateInterval("5")
	if state.locate.interval != 5*time.Second {
		t.Errorf("设置 5s 后 interval = %s", state.locate.interval)
	}

	if got := state.locateIntervalChoice(); got != "5" {
		t.Errorf("间隔选项 = %q，期望 5", got)
	}

	// 非法值保持原样，不能让界面把间隔改成 0 或负数。
	state.applyLocateInterval("0")
	state.applyLocateInterval("-3")
	state.applyLocateInterval("abc")
	state.applyLocateInterval("99")

	if state.locate.interval != 5*time.Second {
		t.Errorf("非法间隔不应改动状态，实际 %s", state.locate.interval)
	}
}

// TestLocateStatusLocalised 保证状态行随语言切换重算，而不是写死中文。
func TestLocateStatusLocalised(t *testing.T) {
	state := &appState{language: langChinese}
	state.initLocateState()
	state.locate.status = locateStatus{key: "locate.unavailable", args: []any{"android"}}

	chinese := state.locateStatusText()
	if !strings.Contains(chinese, "android") || !strings.Contains(chinese, "桌面 CLI") {
		t.Errorf("中文状态行 = %q", chinese)
	}

	state.language = langEnglish
	english := state.locateStatusText()
	if !strings.Contains(english, "android") || !strings.Contains(english, "desktop CLI") {
		t.Errorf("英文状态行 = %q", english)
	}

	// 带有底层错误的失败状态要把原因拼在文案后面。
	state.locate.status = locateStatus{key: "locate.failed", err: "Wi-Fi is off"}
	if got := state.locateStatusText(); !strings.Contains(got, "Read failed") || !strings.Contains(got, "Wi-Fi is off") {
		t.Errorf("失败状态行 = %q", got)
	}
}

// TestLocateTrendLabelsLocalised 保证 ▲/▼ 也走 i18n，而不是固定中文。
func TestLocateTrendLabelsLocalised(t *testing.T) {
	state := &appState{language: langChinese}
	view := &locateView{state: state}

	cases := map[string]string{
		"warmer": "▲ 变热",
		"colder": "▼ 变冷",
		"same":   "— 持平",
		"":       "",
	}

	for trend, want := range cases {
		if got := view.trendLabel(trend); got != want {
			t.Errorf("zh trendLabel(%q) = %q，期望 %q", trend, got, want)
		}
	}

	state.language = langEnglish

	if got := view.trendLabel("warmer"); got != "▲ Warmer" {
		t.Errorf("en trendLabel(warmer) = %q", got)
	}
}

// TestPadRunes 钉住峰值表的定宽补位：按 rune 截断，不按字节炸开中文。
func TestPadRunes(t *testing.T) {
	if got := padRunes("cam", 6); got != "cam   " {
		t.Errorf("padRunes = %q", got)
	}

	if got := padRunes("0123456789", 4); got != "0123" {
		t.Errorf("超宽应截断，实际 %q", got)
	}

	if got := padRunes("摄像头", 3); got != "摄像头" {
		t.Errorf("中文按 rune 计宽，实际 %q", got)
	}
}

// TestLocatePageBuildsInBothLanguages 保证页面能在中英两种语言下重建，
// 且重建后状态（间隔）不会丢。
func TestLocatePageBuildsInBothLanguages(t *testing.T) {
	t.Setenv("PWNCAMERA_HOME", t.TempDir())

	fyneApp := fyneTest.NewApp()
	defer fyneApp.Quit()

	state := newAppState(fyneApp)
	state.applyLocateInterval("5")

	for _, language := range []string{langEnglish, langChinese} {
		state.language = language

		content := state.buildLocatePage()
		if content == nil {
			t.Fatalf("%s: buildLocatePage 返回 nil", language)
		}

		if state.locate.view == nil {
			t.Fatalf("%s: 未记录 locateView", language)
		}

		if got := state.locate.view.intervalPick.Selected; got != "5" {
			t.Errorf("%s: 重建后间隔选项 = %q，期望 5", language, got)
		}

		if got := state.locate.view.statusLabel.Text; got != state.tr("locate.ready") {
			t.Errorf("%s: 初始状态 = %q，期望 %q", language, got, state.tr("locate.ready"))
		}

		// 没有读数时应展示空列表提示。
		if !state.locate.view.empty.Visible() {
			t.Errorf("%s: 无读数时应显示空状态", language)
		}
	}
}
