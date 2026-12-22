package main

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"

	"fyne.io/fyne/v2/container"
	fyneTest "fyne.io/fyne/v2/test"

	"github.com/ctkqiang/pwncamera/internal/lanscan"
)

func TestSplitCommandLine(t *testing.T) {
	cases := []struct {
		input   string
		want    []string
		wantErr bool
	}{
		{
			input: `onvif info 192.168.1.10 -ou admin -op "my pass"`,
			want:  []string{"onvif", "info", "192.168.1.10", "-ou", "admin", "-op", "my pass"},
		},
		{
			input: `pwncamera crack wordlist --vendor 'hik vision'`,
			want:  []string{"pwncamera", "crack", "wordlist", "--vendor", "hik vision"},
		},
		{
			input: `audit --banner hello\ world`,
			want:  []string{"audit", "--banner", "hello world"},
		},
		{
			input:   `onvif info "unclosed`,
			wantErr: true,
		},
		{
			input:   `onvif info trailing\`,
			wantErr: true,
		},
		{
			input: "   ",
			want:  []string{},
		},
	}

	for _, testCase := range cases {
		got, err := splitCommandLine(testCase.input)
		if testCase.wantErr {
			if err == nil {
				t.Errorf("splitCommandLine(%q) 期望报错，实际得到 %v", testCase.input, got)
			}
			continue
		}

		if err != nil {
			t.Errorf("splitCommandLine(%q) 返回意外错误: %v", testCase.input, err)
			continue
		}

		if !reflect.DeepEqual(got, testCase.want) {
			t.Errorf("splitCommandLine(%q) = %#v，期望 %#v", testCase.input, got, testCase.want)
		}
	}
}

func TestExtractTerminalFlags(t *testing.T) {
	flags, rest, err := extractTerminalFlags([]string{
		"-v", "--yes", "--scope", "192.168.1.0/24", "--audit-log=auto", "audit", "192.168.1.10",
	})
	if err != nil {
		t.Fatalf("extractTerminalFlags 返回意外错误: %v", err)
	}

	if !flags.verbose || !flags.verboseSet || !flags.autoConfirm {
		t.Errorf("标志解析不完整: %+v", flags)
	}
	if flags.scopeSpec != "192.168.1.0/24" || flags.auditLog != "auto" {
		t.Errorf("scope/auditLog 解析异常: %+v", flags)
	}
	if !reflect.DeepEqual(rest, []string{"audit", "192.168.1.10"}) {
		t.Errorf("剩余参数 = %#v", rest)
	}

	// 大写 -V 是版本开关，不应被 -v verbose 吃掉。
	flagsV, restV, err := extractTerminalFlags([]string{"-V"})
	if err != nil {
		t.Fatalf("-V 不应报错: %v", err)
	}
	if flagsV.verboseSet || !reflect.DeepEqual(restV, []string{"-V"}) {
		t.Errorf("-V 被错误处理: flags=%+v rest=%#v", flagsV, restV)
	}

	if _, _, err := extractTerminalFlags([]string{"--scope"}); err == nil {
		t.Error("缺少 --scope 参数值时应报错")
	}
	if _, _, err := extractTerminalFlags([]string{"--audit-log"}); err == nil {
		t.Error("缺少 --audit-log 参数值时应报错")
	}
}

func TestTerminalBufferRingCapANSIAndClassification(t *testing.T) {
	buf := newTerminalBuffer(5)
	buf.appendRaw("\x1b[32m[+] first ok\x1b[0m\r\n[*] second info\n")
	buf.appendRaw("[!] third warn\n[-] fourth err\n")
	buf.appendRaw("plain 5\nplain 6\npartial")

	if got := buf.lineCount(); got != 6 { // 5 complete + 1 partial
		t.Fatalf("lineCount = %d，期望 6", got)
	}

	buf.flushPartial()
	if got := buf.lineCount(); got != 5 {
		t.Fatalf("flushPartial 后应受上限 5 约束，实际 %d", got)
	}

	plain := buf.plainText()
	if strings.Contains(plain, "\x1b[") {
		t.Errorf("输出中仍包含 ANSI 转义: %q", plain)
	}
	if strings.Contains(plain, "first ok") {
		t.Errorf("最旧行应已被环状裁剪，实际仍存在: %q", plain)
	}
	if !strings.HasSuffix(plain, "partial") {
		t.Errorf("末尾残留文本应已刷出，实际: %q", plain)
	}

	// 验证相邻同语义行合并，避免大表输出产生过多分段。
	buf2 := newTerminalBuffer(20)
	buf2.appendLine(lineCommand, "$ vendors hik")
	buf2.appendLine(linePlain, "row 1")
	buf2.appendLine(linePlain, "row 2")
	buf2.appendLine(linePlain, "row 3")
	buf2.appendLine(lineSuccess, "[+] done")

	segs := buf2.segments()
	if len(segs) != 3 {
		t.Fatalf("期望合并为 3 个分段（cmd / 3x plain / ok），实际 %d", len(segs))
	}

	buf2.clear()
	if buf2.lineCount() != 0 {
		t.Fatalf("clear 后行数应为 0，实际 %d", buf2.lineCount())
	}
}

func TestClassifyTerminalLine(t *testing.T) {
	cases := map[string]terminalLineKind{
		"$ help":             lineCommand,
		"[+] connected":      lineSuccess,
		"[-] failed":         lineError,
		"错误: 未知命令":           lineError,
		"[!] warning":        lineWarn,
		"[*] probing":        lineInfo,
		"[.] reason":         lineDebug,
		"[>] debug":          lineDebug,
		"[~] skipped":        lineDebug,
		"── Section ──":      lineHeading,
		"plain table column": linePlain,
	}

	for input, want := range cases {
		if got := classifyTerminalLine(input); got != want {
			t.Errorf("classifyTerminalLine(%q) = %v，期望 %v", input, got, want)
		}
	}
}

func TestTerminalRunnerBuiltinsAndPureGoCLI(t *testing.T) {
	t.Setenv("PWNCAMERA_HOME", t.TempDir())

	state := &appState{
		language:       langEnglish,
		terminalBuffer: newTerminalBuffer(100),
		result: &lanscan.Result{
			Interface:     "wlan0",
			Subnet:        "192.168.1.0/24",
			LocalIP:       "192.168.1.50",
			Candidates:    254,
			Scanned:       12,
			Live:          12,
			ElapsedMillis: 840,
			Services: []lanscan.Service{
				{
					Host:     "192.168.1.20",
					Port:     554,
					Protocol: "rtsp",
					App:      "RTSP Camera",
					Vendor:   "Hikvision",
				},
			},
		},
	}

	run := func(cmd string) (string, terminalExecResult) {
		var out bytes.Buffer
		res := runTerminalCommand(context.Background(), state, cmd, &out)
		return out.String(), res
	}

	// clear
	_, res := run("clear")
	if !res.cleared || res.err != nil {
		t.Fatalf("clear 应设置 cleared=true，实际 %+v", res)
	}

	// target
	out, res := run("target")
	if res.err != nil || !strings.Contains(out, "192.168.1.20") {
		t.Fatalf("target 应回退到最近扫描结果主机，实际 out=%q err=%v", out, res.err)
	}

	out, res = run("target 10.0.0.5")
	if res.err != nil || state.activeTarget != "10.0.0.5" || !strings.Contains(out, "10.0.0.5") {
		t.Fatalf("target set 失败: out=%q activeTarget=%q err=%v", out, state.activeTarget, res.err)
	}

	// last & last --json
	out, res = run("last")
	if res.err != nil || !strings.Contains(out, "192.168.1.20:554") {
		t.Fatalf("last 应输出最近扫描服务: out=%q err=%v", out, res.err)
	}

	out, res = run("last --json")
	if res.err != nil || !strings.Contains(out, `"subnet": "192.168.1.0/24"`) {
		t.Fatalf("last --json 应输出 JSON: out=%q err=%v", out, res.err)
	}

	// verbose
	out, res = run("verbose on")
	if res.err != nil || !state.terminalVerbose || !strings.Contains(out, "ON") {
		t.Fatalf("verbose on 失败: out=%q verbose=%v err=%v", out, state.terminalVerbose, res.err)
	}

	// version with pwncamera prefix
	out, res = run("pwncamera version --json")
	if res.err != nil || !strings.Contains(out, `"platform"`) {
		t.Fatalf("pwncamera version --json 失败: out=%q err=%v", out, res.err)
	}

	// vendors pure-Go CLI
	out, res = run("vendors hikvision")
	if res.err != nil || !strings.Contains(strings.ToLower(out), "hikvision") {
		t.Fatalf("vendors hikvision 失败: out=%q err=%v", out, res.err)
	}

	// offline audit pure-Go CLI
	out, res = run("audit --offline --vendor hikvision --firmware V5.4.5")
	if res.err != nil || strings.TrimSpace(out) == "" {
		t.Fatalf("audit --offline 失败: out=%q err=%v", out, res.err)
	}

	// help includes built-ins + CLI overview
	out, res = run("help")
	if res.err != nil || !strings.Contains(out, "Mobile Terminal Built-ins") {
		t.Fatalf("help 应包含终端内建命令说明: out=%q err=%v", out, res.err)
	}

	// locate 走 CLI 分发；--help 只打印用法，不触发系统 Wi-Fi 扫描
	out, res = run("locate --help")
	if res.err != nil || !strings.Contains(out, "--ssid") {
		t.Fatalf("locate --help 应走 CLI 分发而不是 unknown command: out=%q err=%v", out, res.err)
	}

	// desktop-only guards
	for _, guarded := range []string{"mcp", "update", "onvif shell 192.168.1.20", "rtsp play 192.168.1.20"} {
		out, res = run(guarded)
		if res.err != nil || !strings.Contains(out, "[!]") {
			t.Errorf("%q 应给出友好提示而非报错挂死: out=%q err=%v", guarded, out, res.err)
		}
	}

	// unknown command
	_, res = run("definitely-not-a-command")
	if res.err == nil {
		t.Error("未知命令应返回错误")
	}
}

func TestSuggestedTerminalCommand(t *testing.T) {
	cases := []struct {
		service lanscan.Service
		want    string
	}{
		{
			service: lanscan.Service{Host: "192.168.1.10", Port: 80, Protocol: "onvif"},
			want:    "onvif info 192.168.1.10",
		},
		{
			service: lanscan.Service{Host: "192.168.1.10", Port: 8080, Protocol: "onvif"},
			want:    "onvif info 192.168.1.10 -oP 8080",
		},
		{
			service: lanscan.Service{Host: "192.168.1.11", Port: 554, Protocol: "rtsp"},
			want:    "rtsp inspect 192.168.1.11",
		},
		{
			service: lanscan.Service{Host: "192.168.1.11", Port: 8554, Protocol: "rtsp"},
			want:    "rtsp inspect 192.168.1.11 -P 8554",
		},
		{
			service: lanscan.Service{Host: "192.168.1.12", Port: 8081, Protocol: "http"},
			want:    "audit 192.168.1.12",
		},
	}

	for _, testCase := range cases {
		if got := suggestedTerminalCommand(testCase.service); got != testCase.want {
			t.Errorf("suggestedTerminalCommand(%+v) = %q，期望 %q", testCase.service, got, testCase.want)
		}
	}
}

func TestTerminalPageBuildsAndSwitchesTabs(t *testing.T) {
	t.Setenv("PWNCAMERA_HOME", t.TempDir())

	app := fyneTest.NewApp()
	defer app.Quit()

	state := newAppState(app)
	applyThemePreference(app, state.themePref)
	window := app.NewWindow(state.tr("app.title"))
	state.window = window
	window.SetContent(state.buildContent())

	tabs, ok := window.Content().(*container.AppTabs)
	if !ok {
		t.Fatalf("根视图应为 *container.AppTabs，实际 %T", window.Content())
	}

	if len(tabs.Items) != 5 {
		t.Fatalf("底部导航应包含 5 个标签（发现 / 定位 / 公共源 / 终端 / 设置），实际 %d", len(tabs.Items))
	}

	if got := tabs.Items[tabIndexLocate].Text; got != state.tr("tab.locate") {
		t.Errorf("定位页签标题 = %q，期望 %q", got, state.tr("tab.locate"))
	}

	if got := tabs.Items[tabIndexFeeds].Text; got != state.tr("tab.feeds") {
		t.Errorf("公共源页签标题 = %q，期望 %q", got, state.tr("tab.feeds"))
	}

	if state.terminalBuffer.lineCount() == 0 {
		t.Fatal("启动时终端应写入欢迎信息")
	}

	// 从设备详情跳入终端，应切到终端页并预填命令。
	state.openTerminalWithCommand("192.168.1.25", "onvif info 192.168.1.25")
	if state.tabIndex != tabIndexTerminal {
		t.Errorf("tabIndex = %d，期望 %d", state.tabIndex, tabIndexTerminal)
	}
	if state.terminalView.input.Text != "onvif info 192.168.1.25" {
		t.Errorf("终端输入框文本 = %q", state.terminalView.input.Text)
	}

	// 历史记录翻阅测试。
	state.recordTerminalHistory("net")
	state.recordTerminalHistory("version")
	state.terminalView.historyCursor = len(state.terminalHistory)
	state.terminalView.historyPrev()
	if got := state.terminalView.input.Text; got != "version" {
		t.Errorf("historyPrev #1 = %q，期望 version", got)
	}
	state.terminalView.historyPrev()
	if got := state.terminalView.input.Text; got != "net" {
		t.Errorf("historyPrev #2 = %q，期望 net", got)
	}
	state.terminalView.historyNext()
	if got := state.terminalView.input.Text; got != "version" {
		t.Errorf("historyNext = %q，期望 version", got)
	}

	// 切换语言重建界面后，终端缓冲内容与历史应完整保留。
	beforeLines := state.terminalBuffer.lineCount()
	state.setLanguagePreference(langChinese)
	if state.terminalBuffer.lineCount() != beforeLines {
		t.Errorf("切换语言后终端缓冲丢失：之前 %d 行，之后 %d 行", beforeLines, state.terminalBuffer.lineCount())
	}
	if len(state.terminalHistory) != 2 {
		t.Errorf("切换语言后命令历史丢失：实际 %d 条", len(state.terminalHistory))
	}

	// 清空终端输出。
	state.terminalView.clearOutput()
	if state.terminalBuffer.lineCount() != 0 {
		t.Errorf("clearOutput 后终端缓冲应为 0 行，实际 %d 行", state.terminalBuffer.lineCount())
	}
}

func TestTerminalPageBuildsWithDefaultTestTheme(t *testing.T) {
	t.Setenv("PWNCAMERA_HOME", t.TempDir())

	app := fyneTest.NewApp()
	defer app.Quit()

	state := newAppState(app)
	window := app.NewWindow(state.tr("app.title"))
	state.window = window
	window.SetContent(state.buildContent())

	if state.terminalView == nil || state.terminalView.output == nil {
		t.Fatal("终端视图初始化失败")
	}
}
