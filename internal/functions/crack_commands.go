// crack_commands.go 实现 `pwncamera crack <模式>` 子命令族。
//
// 三个模式共享一套参数解析：digest / wsse 走离线破解，wordlist 生成
// 目标相关字典。模式作为第一个位置参数，其余位置参数按模式取用，
// 与 onvif / rtsp 子命令族的「先校验动作名」约定一致。
package functions

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// Crack 是 crack 子命令的实现。
func Crack(arguments []string) error {
	if len(arguments) == 0 {
		utilities.Println(crackUsage)
		return nil
	}

	mode := strings.ToLower(arguments[0])

	if mode == "-h" || mode == "--help" || mode == "help" {
		utilities.Println(crackUsage)
		return nil
	}

	// 先校验模式名，避免拼错时白跑一次字典加载。
	if !CrackModes[mode] {
		return fmt.Errorf("未知的 crack 模式: %s\n\n%s", mode, crackUsage)
	}

	options, done, err := ParseCrackOptions(mode, arguments[1:])
	if done {
		return err
	}
	if err != nil {
		return err
	}

	// 必需字段在分发之前校验：错误信息直接指向缺失的开关，
	// 而不是等引擎跑到一半才发现输入不全。
	if err := EnsureCrackMode(options); err != nil {
		return fmt.Errorf("%w\n\n%s", err, crackUsage)
	}

	ctx, stop := InterruptContext()
	defer stop()

	return runCrack(ctx, options)
}

// parseCrackOptions 解析 crack 的参数。
//
// 各模式共用一张参数表：解析阶段不做模式裁剪，未用到的字段保持零值，
// 由 runCrack 在执行时校验「该模式必需的字段是否齐全」——这样新增
// 模式只需加一个 case，不用回来改这张表。
func ParseCrackOptions(mode string, arguments []string) (CrackOptions, bool, error) {
	options := CrackOptions{
		Mode:    mode,
		Method:  "DESCRIBE",
		Timeout: 5,
		Kind:    "passwords",
	}

	flagSet := NewFlagSet("crack")

	// digest 模式
	flagSet.StringVar(&options.Challenge, "challenge", "", "WWW-Authenticate 挑战头原文")
	flagSet.StringVar(&options.Authorization, "authorization", "", "抓到的完整 Authorization 头（自动拆出 response/uri/nc/cnonce）")
	flagSet.StringVar(&options.URL, "url", "", "从目标抓取 401 挑战")
	flagSet.StringVar(&options.Method, "method", "DESCRIBE", "参与哈希的请求方法")
	flagSet.StringVar(&options.URI, "uri", "", "参与哈希的请求 URI")
	flagSet.StringVar(&options.Response, "response", "", "目标 response 摘要（十六进制或 Basic token）")
	flagSet.StringVar(&options.NC, "nc", "", "qop=auth 的 nc 计数器")
	flagSet.StringVar(&options.CNonce, "cnonce", "", "qop=auth 的 cnonce")
	flagSet.IntVar(&options.Timeout, "timeout", 5, "抓取挑战的超时（秒）")

	// wsse 模式
	flagSet.StringVar(&options.Nonce, "nonce", "", "Base64(Nonce 原始字节)")
	flagSet.StringVar(&options.Created, "created", "", "WS-Security Created 时间戳")
	flagSet.StringVar(&options.Digest, "digest", "", "Base64(SHA1(nonce||created||password))")
	flagSet.StringVar(&options.Username, "username", "", "已知用户名（仅展示）")
	flagSet.StringVar(&options.Usernames, "usernames", "", "用户名候选或字典文件")
	flagSet.StringVar(&options.Passwords, "passwords", "", "口令候选或字典文件")

	// wordlist 模式
	flagSet.StringVar(&options.Target, "target", "", "目标主机名，用于推导候选")
	flagSet.StringVar(&options.Banner, "banner", "", "RTSP Server 横幅，用于反推厂商")
	flagSet.BoolVar(&options.Probe, "probe", false, "探测目标横幅以自动识别厂商")
	flagSet.StringVar(&options.Vendor, "vendor", "", "手工指定厂商")
	flagSet.StringVar(&options.Kind, "kind", "passwords", "输出 passwords 或 usernames")
	flagSet.StringVar(&options.Out, "out", "", "输出文件（空表示打印到终端）")
	flagSet.IntVar(&options.Limit, "limit", 0, "最多输出条数（0 表示不限）")
	flagSet.BoolVar(&options.JSON, "json", false, "以 JSON 输出")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"--challenge": true, "--authorization": true, "--url": true,
		"--method": true, "--uri": true, "--response": true,
		"--nc": true, "--cnonce": true, "--timeout": true,
		"--nonce": true, "--created": true, "--digest": true,
		"--username": true, "--usernames": true, "--passwords": true,
		"--target": true, "--banner": true, "--vendor": true,
		"--kind": true, "--out": true, "--limit": true,
	})

	done, err := ParseFlagSet(flagSet, flags, crackUsage)
	if done {
		return options, true, err
	}
	if err != nil {
		return options, true, err
	}

	// digest 与 wsse 都把目标摘要放在位置参数里也能接受，
	// 让「从报告里复制一串摘要」少写一个 --response。
	if len(positional) > 0 && options.Response == "" && options.Digest == "" {
		switch mode {
		case CrackModeDigest:
			options.Response = positional[0]
		case CrackModeWSSE:
			options.Digest = positional[0]
		}
	}

	return options, false, nil
}

// ensureCrackMode 校验模式必需的字段，错误信息直接指向缺失的开关。
func EnsureCrackMode(options CrackOptions) error {
	switch options.Mode {
	case CrackModeDigest:
		if options.Challenge == "" && options.Authorization == "" && options.URL == "" {
			return errors.New("digest 模式需要 --challenge、--authorization 或 --url 之一")
		}

	case CrackModeWSSE:
		if options.Nonce == "" || options.Created == "" {
			return errors.New("wsse 模式需要 --nonce 与 --created")
		}

		if options.Digest == "" {
			return errors.New("wsse 模式需要 --digest（抓到的 Base64 PasswordDigest）")
		}
	}

	return nil
}
