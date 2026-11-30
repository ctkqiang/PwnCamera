// Package version 负责版本号解析、比较与构建信息的统一口径。
//
// 一个二进制可能来自四种构建方式，版本号形态各不相同：
//
//	发布包        v0.2.0              （ldflags 注入）
//	go install    v0.2.0 / v0.2.1-0.20261130…（模块版本，可能是伪版本）
//	本地构建      v0.1.0-3-g1a2b3c4-dirty（git describe）
//	go run        dev                 （debug.BuildInfo 为 (devel)）
//
// 展示要短（v0.2.0），比较要只认 major.minor.patch，排障要能看到提交号。
// 这三件事都收在这个包里，避免各处各写一套字符串处理。
package version

import (
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
)

// semverPattern 只匹配语义化版本前缀；后缀（-dirty、-0.2026…、+build）一律忽略。
var semverPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)

// Parse 解析 major.minor.patch；无法解析时 ok=false。
func Parse(value string) (major int, minor int, patch int, ok bool) {
	matches := semverPattern.FindStringSubmatch(strings.TrimSpace(value))
	if matches == nil {
		return 0, 0, 0, false
	}

	major, _ = strconv.Atoi(matches[1])
	minor, _ = strconv.Atoi(matches[2])
	patch, _ = strconv.Atoi(matches[3])

	return major, minor, patch, true
}

// Compare 比较两个版本号：left>right 返回 1，相等 0，小于 -1。
//
// 无法解析的一侧视为 0.0.0：`dev` 构建永远「比较旧」，
// 这样它在遇到任何正式发布时都会提示升级。
func Compare(left string, right string) int {
	leftMajor, leftMinor, leftPatch, _ := Parse(left)
	rightMajor, rightMinor, rightPatch, _ := Parse(right)

	switch {
	case leftMajor != rightMajor:
		return sign(leftMajor - rightMajor)
	case leftMinor != rightMinor:
		return sign(leftMinor - rightMinor)
	case leftPatch != rightPatch:
		return sign(leftPatch - rightPatch)
	}

	return 0
}

// Normalize 返回展示用版本号：vX.Y.Z；无法识别的输入原样返回。
func Normalize(value string) string {
	trimmed := strings.TrimSpace(value)

	if trimmed == "" {
		return "dev"
	}

	major, minor, patch, ok := Parse(trimmed)
	if !ok {
		return trimmed
	}

	return "v" + strconv.Itoa(major) + "." + strconv.Itoa(minor) + "." + strconv.Itoa(patch)
}

// IsDev 判断是否是开发构建（没有任何版本信息）。
func IsDev(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || trimmed == "dev" || trimmed == "(devel)" {
		return true
	}

	_, _, _, ok := Parse(trimmed)

	return !ok
}

// IsPseudo 判断是否是 go install 产生的伪版本（形如 v0.2.1-0.20261130120000-abcdef）。
func IsPseudo(value string) bool {
	return strings.Contains(value, "-0.")
}

// IsDirty 判断是否是带未提交改动的本地构建。
func IsDirty(value string) bool {
	return strings.Contains(value, "dirty")
}

// Commit 返回构建时记录的 VCS 提交短号；没有则返回空串。
func Commit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}

	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && setting.Value != "" {
			revision := setting.Value
			if len(revision) > 7 {
				revision = revision[:7]
			}

			return revision
		}
	}

	return ""
}

// BuildTime 返回构建时记录的提交时间（RFC3339）；没有则返回空串。
func BuildTime() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}

	for _, setting := range info.Settings {
		if setting.Key == "vcs.time" {
			return setting.Value
		}
	}

	return ""
}

// Source 返回构建来源的粗略判断，用于版本命令与排障。
//
// injectedVersion 是 ldflags 注入的版本（constants.BuildVersion）：
// 非空说明是发布包或显式注入版本；否则看 debug.BuildInfo 里
// go install / 本地 VCS 构建留下的模块版本。
func Source(injectedVersion string) string {
	if injectedVersion != "" {
		return "发布包（ldflags 注入）"
	}

	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "本地开发构建"
	}

	if IsPseudo(info.Main.Version) {
		return "go install（伪版本）"
	}

	return "go install / VCS 构建"
}

// sign 返回整数符号。
func sign(value int) int {
	switch {
	case value > 0:
		return 1
	case value < 0:
		return -1
	default:
		return 0
	}
}
