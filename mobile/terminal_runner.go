// terminal_runner.go 在移动应用进程内解析并执行 PwnCamera CLI 命令，
// 实时将 stdout 输出流式转发给终端视图，同时支持取消、非交互保护与内建诊断命令。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ctkqiang/pwncamera/internal/functions"
	"github.com/ctkqiang/pwncamera/internal/lanscan"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// cliExecutionMu 串行化全局输出重定向（utilities.StreamOutput 修改包级 liveWriter）。
var cliExecutionMu sync.Mutex

// terminalExecResult 描述一条终端命令的执行结果。
type terminalExecResult struct {
	cleared  bool
	canceled bool
	err      error
	elapsed  time.Duration
}

// splitCommandLine 将一行终端命令按 shell 习惯拆成 argv，支持单双引号与反斜杠转义。
func splitCommandLine(input string) ([]string, error) {
	args := make([]string, 0, 8)
	var current strings.Builder
	inToken := false
	quote := rune(0)
	escaped := false

	for _, char := range input {
		if escaped {
			current.WriteRune(char)
			escaped = false
			inToken = true
			continue
		}

		if quote == '\'' {
			if char == '\'' {
				quote = 0
			} else {
				current.WriteRune(char)
			}
			inToken = true
			continue
		}

		if quote == '"' {
			switch char {
			case '\\':
				escaped = true
			case '"':
				quote = 0
			default:
				current.WriteRune(char)
			}
			inToken = true
			continue
		}

		switch char {
		case '\\':
			escaped = true
			inToken = true
		case '\'', '"':
			quote = char
			inToken = true
		case ' ', '\t', '\n', '\r':
			if inToken {
				args = append(args, current.String())
				current.Reset()
				inToken = false
			}
		default:
			current.WriteRune(char)
			inToken = true
		}
	}

	if escaped {
		return nil, errors.New("unterminated escape sequence")
	}

	if quote != 0 {
		return nil, fmt.Errorf("unclosed quote: %c", quote)
	}

	if inToken {
		args = append(args, current.String())
	}

	return args, nil
}

// extractTerminalFlags 剥离通用护栏与终端级开关（-v/--verbose、--scope、--audit-log、-y/--yes）。
type terminalRunFlags struct {
	verbose     bool
	verboseSet  bool
	autoConfirm bool
	scopeSpec   string
	auditLog    string
}

func extractTerminalFlags(tokens []string) (terminalRunFlags, []string, error) {
	flags := terminalRunFlags{}
	remaining := make([]string, 0, len(tokens))

	for index := 0; index < len(tokens); index++ {
		token := tokens[index]

		switch {
		case token == "-v" || token == "--verbose":
			flags.verbose = true
			flags.verboseSet = true
		case token == "-y" || token == "--yes":
			flags.autoConfirm = true
		case token == "--scope":
			if index+1 >= len(tokens) {
				return flags, nil, errors.New("--scope requires a scope specification (e.g. 192.168.1.0/24)")
			}
			index++
			flags.scopeSpec = tokens[index]
		case strings.HasPrefix(token, "--scope="):
			flags.scopeSpec = strings.TrimPrefix(token, "--scope=")
		case token == "--audit-log":
			if index+1 >= len(tokens) {
				return flags, nil, errors.New("--audit-log requires a file path or auto")
			}
			index++
			flags.auditLog = tokens[index]
		case strings.HasPrefix(token, "--audit-log="):
			flags.auditLog = strings.TrimPrefix(token, "--audit-log=")
		default:
			remaining = append(remaining, token)
		}
	}

	return flags, remaining, nil
}

// runTerminalCommand 解析并执行一条终端命令，实时把输出写入 writer。
func runTerminalCommand(ctx context.Context, state *appState, rawLine string, writer io.Writer) terminalExecResult {
	started := time.Now()
	trimmed := strings.TrimSpace(rawLine)
	if trimmed == "" {
		return terminalExecResult{}
	}

	tokens, err := splitCommandLine(trimmed)
	if err != nil {
		return terminalExecResult{err: err, elapsed: time.Since(started)}
	}

	if len(tokens) == 0 {
		return terminalExecResult{}
	}

	// 允许用户直接粘贴带 `pwncamera` 前缀的命令。
	firstLower := strings.ToLower(tokens[0])
	if firstLower == "pwncamera" || firstLower == "./pwncamera" {
		tokens = tokens[1:]
		if len(tokens) == 0 {
			tokens = []string{"help"}
		}
	}

	flags, args, err := extractTerminalFlags(tokens)
	if err != nil {
		return terminalExecResult{err: err, elapsed: time.Since(started)}
	}

	if len(args) == 0 {
		args = []string{"help"}
	}

	command := strings.ToLower(args[0])
	rest := args[1:]

	// 移动端终端内建快捷命令。
	switch command {
	case "clear", "cls":
		return terminalExecResult{cleared: true, elapsed: time.Since(started)}

	case "net", "ifconfig":
		writeLocalNetworkReport(writer)
		return terminalExecResult{elapsed: time.Since(started)}

	case "last":
		jsonOut := len(rest) > 0 && rest[0] == "--json"
		writeLastScanReport(writer, state, jsonOut)
		return terminalExecResult{elapsed: time.Since(started)}

	case "target":
		return runTargetBuiltin(state, rest, writer, started)

	case "verbose":
		return runVerboseBuiltin(state, rest, writer, started)

	case "history":
		writeCommandHistory(state, writer)
		return terminalExecResult{elapsed: time.Since(started)}
	}

	// 桌面专用或阻塞 stdin 的子命令给出明确说明，避免挂死移动端进程。
	switch command {
	case "mcp":
		fmt.Fprintln(writer, "[!] mcp runs a stdio JSON-RPC server and is only available in the desktop CLI.")
		return terminalExecResult{elapsed: time.Since(started)}

	case "update":
		fmt.Fprintln(writer, "[!] Self-update is disabled in the mobile app; install updates via APK/TestFlight.")
		return terminalExecResult{elapsed: time.Since(started)}

	case "tui":
		fmt.Fprintln(writer, "[!] Full-screen terminal TUI is for desktop/Termux TTY; use the native 'Feeds' tab in the mobile app.")
		return terminalExecResult{elapsed: time.Since(started)}
	}

	if command == "feeds" && len(rest) > 0 && strings.EqualFold(rest[0], "tui") {
		fmt.Fprintln(writer, "[!] Full-screen 'feeds tui' requires a desktop TTY; use the native 'Feeds' tab or run 'feeds list <sg|hk|fi|uk|osm>'.")
		return terminalExecResult{elapsed: time.Since(started)}
	}

	if command == "onvif" && len(rest) > 0 && strings.EqualFold(rest[0], "shell") {
		fmt.Fprintln(writer, "[!] Interactive 'onvif shell' is not supported in mobile terminal.")
		fmt.Fprintln(writer, "[*] Run single-shot commands instead: onvif info|users|network|profiles|streams|snapshots|osd|logs|ptz|move <target>")
		return terminalExecResult{elapsed: time.Since(started)}
	}

	if command == "rtsp" && len(rest) > 0 && strings.EqualFold(rest[0], "play") {
		fmt.Fprintln(writer, "[!] 'rtsp play' requires desktop ffplay and is not available on mobile.")
		fmt.Fprintln(writer, "[*] Use pure-Go commands instead: rtsp banner|probe|inspect|brute|channels <target>")
		return terminalExecResult{elapsed: time.Since(started)}
	}

	// 其余命令统一进入 CLI 分发，并串行化全局输出重定向。
	cliExecutionMu.Lock()
	defer cliExecutionMu.Unlock()

	previousVerbose := utilities.VerboseEnabled()
	previousVerboseEnv, hadVerboseEnv := os.LookupEnv("PWNCAMERA_VERBOSE")
	previousInteractive := utilities.Interactive()
	previousScope := storage.ActiveScope()
	previousAuditPath := storage.ActiveAuditLogPath()

	effectiveVerbose := previousVerbose
	if state != nil {
		effectiveVerbose = state.terminalVerbose
	}
	if flags.verboseSet {
		effectiveVerbose = flags.verbose
	}

	utilities.SetVerbose(effectiveVerbose)
	if effectiveVerbose {
		_ = os.Setenv("PWNCAMERA_VERBOSE", "1")
	} else {
		_ = os.Unsetenv("PWNCAMERA_VERBOSE")
	}
	utilities.SetInteractive(false)
	utilities.SetAutoConfirm(flags.autoConfirm)
	storage.SetAuditSource("mobile")

	defer func() {
		utilities.SetVerbose(previousVerbose)
		if hadVerboseEnv {
			_ = os.Setenv("PWNCAMERA_VERBOSE", previousVerboseEnv)
		} else {
			_ = os.Unsetenv("PWNCAMERA_VERBOSE")
		}
		utilities.SetInteractive(previousInteractive)
		utilities.SetAutoConfirm(false)
		storage.SetActiveScope(previousScope)
		storage.SetActiveAuditLogPath(previousAuditPath)
	}()

	if flags.scopeSpec != "" {
		policy, scopeErr := storage.ResolveActiveScope(flags.scopeSpec)
		if scopeErr != nil {
			return terminalExecResult{err: scopeErr, elapsed: time.Since(started)}
		}
		storage.SetActiveScope(policy)
	}

	if flags.auditLog != "" {
		storage.SetActiveAuditLogPath(storage.ResolveAuditLogPath(flags.auditLog))
	}

	runErr := utilities.StreamOutput(writer, func() error {
		return functions.WithExecutionContext(ctx, func() error {
			return dispatchCLICommand(command, rest, writer)
		})
	})

	canceled := errors.Is(runErr, utilities.ErrInterrupted) || errors.Is(runErr, context.Canceled) || ctx.Err() != nil
	return terminalExecResult{
		canceled: canceled,
		err:      runErr,
		elapsed:  time.Since(started),
	}
}

// dispatchCLICommand 将命令名路由到 internal/functions 对应实现。
func dispatchCLICommand(command string, args []string, writer io.Writer) error {
	switch command {
	case "help", "?":
		if len(args) == 0 {
			writeTerminalBuiltinsHelp(writer)
		}
		return functions.Help(args)

	// "-v" 在这里对应已经被转成小写的 "-V"（小写的 -v 已被 extractTerminalFlags 吸收为 verbose）。
	case "version", "--version", "-v":
		return functions.Version(args)

	case "vendors":
		return functions.Vendors(args)

	case "man":
		return functions.Man(args)

	case "scope":
		return functions.Scope(args)

	case "cache":
		return functions.Cache(args)

	case "diff":
		return functions.Diff(args)

	case "crack":
		return functions.Crack(args)

	case "audit":
		return functions.Audit(args)

	case "onvif":
		return functions.Onvif(args)

	case "rtsp":
		return functions.Rtsp(args)

	case "discover":
		return functions.Discover(args)

	case "hunt":
		return functions.Hunt(normalizeMobileHuntArgs(args))

	// locate 是只读的系统 Wi-Fi 扫描：桌面 / Termux 上可用，
	// Android / iOS 会在 LocateUnavailable 处给出明确说明。
	case "locate":
		return functions.Locate(args)

	case "feeds":
		return functions.Feeds(args)

	case "scan":
		return runMobileScanCLI(args)

	default:
		// 与桌面 CLI 一致：首参为 IP 时自动路由到 scan。
		if net.ParseIP(command) != nil {
			return runMobileScanCLI(append([]string{command}, args...))
		}

		return fmt.Errorf("unknown command %q (type 'help' to list available commands)", command)
	}
}

// normalizeMobileHuntArgs 在未提供目标与帮助参数时自动填充当前 Wi-Fi 网段，
// 避免在手机端误扫未知默认接口。
func normalizeMobileHuntArgs(args []string) []string {
	if hasHelpFlag(args) || hasTargetArgument(args) {
		return args
	}

	_, subnet, _, err := lanscan.LocalNetwork()
	if err != nil || subnet == "" {
		return args
	}

	return append([]string{"--target", subnet}, args...)
}

// runMobileScanCLI 为移动端默认补齐非交互参数（--skip-reachability / --no-video），
// 若缺少外部 ffprobe 依赖则给出纯 Go 替代建议。
func runMobileScanCLI(args []string) error {
	if hasHelpFlag(args) {
		return functions.Scan(args)
	}

	normalized := append([]string(nil), args...)
	if !containsAnyArg(normalized, "--skip-reachability") {
		normalized = append(normalized, "--skip-reachability")
	}

	if !containsAnyArg(normalized, "--no-video", "--record", "--snapshot") {
		normalized = append(normalized, "--no-video")
	}

	// 移动端没有 ffprobe 时，若用户未显式跳过 RTSP，提前给出清晰的纯 Go 替代方案。
	if !containsAnyArg(normalized, "--skip-rtsp") && !hasBinary("ffprobe") {
		utilities.Warn("ffprobe not found on this device (%s/%s); 'scan' RTSP verification requires ffprobe.", runtime.GOOS, runtime.GOARCH)
		utilities.Info("Pure-Go alternatives: 'audit <target>', 'onvif info <target>', 'rtsp inspect <target>', or 'scan <target> --skip-rtsp'")
	}

	return functions.Scan(normalized)
}

func hasBinary(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func hasHelpFlag(args []string) bool {
	return containsAnyArg(args, "-h", "--help", "help")
}

func hasTargetArgument(args []string) bool {
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if arg == "--target" || strings.HasPrefix(arg, "--target=") {
			return true
		}

		if strings.HasPrefix(arg, "-") {
			if takesHuntValue(arg) && index+1 < len(args) {
				index++
			}
			continue
		}

		return true
	}

	return false
}

func takesHuntValue(flag string) bool {
	switch flag {
	case "--target", "--ports", "--threads", "--timeout", "--out", "--report", "--grab-dir":
		return true
	default:
		return false
	}
}

func containsAnyArg(args []string, candidates ...string) bool {
	for _, arg := range args {
		for _, candidate := range candidates {
			if arg == candidate || strings.HasPrefix(arg, candidate+"=") {
				return true
			}
		}
	}

	return false
}

func writeTerminalBuiltinsHelp(writer io.Writer) {
	fmt.Fprintln(writer, "── Mobile Terminal Built-ins ──")
	fmt.Fprintln(writer, "  net                   Show active Wi-Fi interface, subnet and local IP")
	fmt.Fprintln(writer, "  last [--json]         Dump technical report of the last Discover scan")
	fmt.Fprintln(writer, "  target [ip]           Show or set default target IP for quick commands")
	fmt.Fprintln(writer, "  verbose [on|off]      Toggle verbose reasoning logs (-v)")
	fmt.Fprintln(writer, "  history               List previously executed commands")
	fmt.Fprintln(writer, "  clear                 Clear terminal scrollback")
	fmt.Fprintln(writer, "  Tip: pass -v for verbose logs, -y for destructive confirmations.")
	fmt.Fprintln(writer)
}

func writeLocalNetworkReport(writer io.Writer) {
	ifaceName, subnet, localIP, err := lanscan.LocalNetwork()
	if err != nil {
		fmt.Fprintf(writer, "[-] Local Wi-Fi detection failed: %v\n", err)
	} else {
		fmt.Fprintln(writer, "── Active Wi-Fi Target ──")
		fmt.Fprintf(writer, "[+] interface : %s\n", ifaceName)
		fmt.Fprintf(writer, "[+] local_ip  : %s\n", localIP)
		fmt.Fprintf(writer, "[+] subnet    : %s\n", subnet)
	}

	interfaces, listErr := net.Interfaces()
	if listErr != nil {
		fmt.Fprintf(writer, "[-] Enumerate interfaces failed: %v\n", listErr)
		return
	}

	fmt.Fprintln(writer, "── Network Interfaces ──")
	shown := 0
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}

		addrs, addrErr := iface.Addrs()
		if addrErr != nil || len(addrs) == 0 {
			continue
		}

		rendered := make([]string, 0, len(addrs))
		for _, addr := range addrs {
			rendered = append(rendered, addr.String())
		}

		mac := iface.HardwareAddr.String()
		if mac == "" {
			mac = "-"
		}

		fmt.Fprintf(writer, "[*] %-10s mac=%s addrs=%s\n", iface.Name, mac, strings.Join(rendered, ", "))
		shown++
	}

	if shown == 0 {
		fmt.Fprintln(writer, "[!] No active non-loopback interfaces detected.")
	}
}

func writeLastScanReport(writer io.Writer, state *appState, asJSON bool) {
	if state == nil || state.result == nil {
		fmt.Fprintln(writer, "[!] No Discover scan result yet. Run a scan on the Discover tab or execute 'hunt'.")
		return
	}

	result := state.result
	if asJSON {
		encoded, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			fmt.Fprintf(writer, "[-] JSON encode failed: %v\n", err)
			return
		}

		fmt.Fprintln(writer, string(encoded))
		return
	}

	fmt.Fprintln(writer, "── Last Discover Scan Report ──")
	fmt.Fprintf(writer, "[*] interface  : %s\n", result.Interface)
	fmt.Fprintf(writer, "[*] subnet     : %s (local %s)\n", result.Subnet, result.LocalIP)
	fmt.Fprintf(writer, "[*] stats      : candidates=%d live=%d scanned=%d services=%d hosts=%d elapsed=%dms\n",
		result.Candidates, result.Live, result.Scanned, len(result.Services), len(result.Hosts), result.ElapsedMillis)

	if len(result.BroadcastErr) > 0 {
		for _, bErr := range result.BroadcastErr {
			fmt.Fprintf(writer, "[!] broadcast  : %s\n", bErr)
		}
	}

	if len(result.Services) > 0 {
		fmt.Fprintln(writer, "── Discovered Services ──")
		for _, svc := range result.Services {
			line := fmt.Sprintf("[+] %s:%d [%s]", svc.Host, svc.Port, svc.Protocol)
			if svc.App != "" {
				line += " app=" + svc.App
			}
			if svc.Vendor != "" {
				line += " vendor=" + svc.Vendor
			}
			if svc.Auth != "" {
				line += " auth=" + svc.Auth
			}
			if svc.Server != "" {
				line += " server=" + svc.Server
			}
			fmt.Fprintln(writer, line)

			if len(svc.Media) > 0 {
				fmt.Fprintf(writer, "    media: %s\n", strings.Join(svc.Media, " | "))
			}
			if len(svc.Evidence) > 0 {
				fmt.Fprintf(writer, "    evidence: %s\n", strings.Join(svc.Evidence, "; "))
			}
		}
	}

	if len(result.Hosts) > 0 {
		fmt.Fprintln(writer, "── Discovered Hosts ──")
		for _, host := range result.Hosts {
			mac := host.MAC
			if mac == "" {
				mac = "-"
			}
			vendor := host.Vendor
			if vendor == "" {
				vendor = "-"
			}
			fmt.Fprintf(writer, "[*] %-15s mac=%-17s vendor=%s ports=%v\n", host.Host, mac, vendor, host.Ports)
		}
	}
}

func runTargetBuiltin(state *appState, args []string, writer io.Writer, started time.Time) terminalExecResult {
	if state == nil {
		return terminalExecResult{elapsed: time.Since(started)}
	}

	if len(args) == 0 {
		current := state.preferredTargetHost()
		if current == "" {
			fmt.Fprintln(writer, "[*] No default target set. Usage: target <ip-or-host>")
		} else {
			fmt.Fprintf(writer, "[*] Current target: %s\n", current)
		}
		return terminalExecResult{elapsed: time.Since(started)}
	}

	if strings.EqualFold(args[0], "clear") {
		state.activeTarget = ""
		fmt.Fprintln(writer, "[+] Default target cleared.")
		return terminalExecResult{elapsed: time.Since(started)}
	}

	state.activeTarget = strings.TrimSpace(args[0])
	fmt.Fprintf(writer, "[+] Default target set to %s\n", state.activeTarget)
	return terminalExecResult{elapsed: time.Since(started)}
}

func runVerboseBuiltin(state *appState, args []string, writer io.Writer, started time.Time) terminalExecResult {
	if state == nil {
		return terminalExecResult{elapsed: time.Since(started)}
	}

	if len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "on", "true", "1":
			state.setTerminalVerbose(true)
		case "off", "false", "0":
			state.setTerminalVerbose(false)
		default:
			return terminalExecResult{err: fmt.Errorf("usage: verbose [on|off]"), elapsed: time.Since(started)}
		}
	} else {
		state.setTerminalVerbose(!state.terminalVerbose)
	}

	if state.terminalVerbose {
		fmt.Fprintln(writer, "[+] Verbose mode: ON (-v)")
	} else {
		fmt.Fprintln(writer, "[*] Verbose mode: OFF")
	}

	return terminalExecResult{elapsed: time.Since(started)}
}

func writeCommandHistory(state *appState, writer io.Writer) {
	if state == nil || len(state.terminalHistory) == 0 {
		fmt.Fprintln(writer, "[*] Command history is empty.")
		return
	}

	for index, entry := range state.terminalHistory {
		fmt.Fprintf(writer, "  %2d  %s\n", index+1, entry)
	}
}
