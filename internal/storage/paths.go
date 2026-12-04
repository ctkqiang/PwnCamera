// paths.go 负责运行期目录与产物路径。缓存、录像与快照分三个目录存放，
// 根目录是 ~/.pwncamera；可用 PWNCAMERA_HOME 整体改位置（便于测试，
// 也便于 Termux 上把产物放到外置存储）。
package storage

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
)

// RuntimePaths 是一次运行会用到的一组绝对路径。
type RuntimePaths struct {
	Root       string
	Cache      string
	Recordings string
	Snapshots  string
	Reports    string
}

// HomeDir 返回当前用户的 HOME。测试里可用 P WNCAMERA_HOME 覆盖，
// 避免单测把文件写进开发者的真实家目录。
func HomeDir() string {
	if override := os.Getenv("PWNCAMERA_HOME"); override != "" {
		return override
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}

	return home
}

// Runtime 计算并返回运行期目录（不创建）。
func Runtime() RuntimePaths {
	root := filepath.Join(HomeDir(), constants.CONFIG_DIR_NAME)

	return RuntimePaths{
		Root:       root,
		Cache:      filepath.Join(root, constants.CACHE_DIR_NAME),
		Recordings: filepath.Join(root, constants.RECORD_DIR_NAME),
		Snapshots:  filepath.Join(root, constants.SNAP_DIR_NAME),
		Reports:    filepath.Join(root, constants.REPORT_DIR_NAME),
	}
}

// EnsureRuntimeDirs 创建缺失的目录，返回本次实际创建的路径。
// 返回新建清单而不是布尔值，是为了在首次运行时逐个打印「初始化了什么」。
func EnsureRuntimeDirs() ([]string, error) {
	runtime := Runtime()
	candidates := []string{runtime.Root, runtime.Cache, runtime.Recordings, runtime.Snapshots, runtime.Reports}

	created := make([]string, 0, len(candidates))

	for _, path := range candidates {
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return created, err
		}

		if err := os.MkdirAll(path, constants.DIR_PERMISSION); err != nil {
			return created, err
		}

		created = append(created, path)
	}

	return created, nil
}

// IsFirstRun 判断配置根目录是否存在，用于打印初始化提示。
func IsFirstRun() bool {
	_, err := os.Stat(Runtime().Root)
	return errors.Is(err, os.ErrNotExist)
}

// sanitizeHost 把主机名压成安全文件名：FQDN 里的冒号、IPv6 的方括号
// 在同目录下会造成非法文件名，统一替换成下划线。
func sanitizeHost(host string) string {
	runes := []rune(host)
	for index, char := range runes {
		switch {
		case char >= 'a' && char <= 'z',
			char >= 'A' && char <= 'Z',
			char >= '0' && char <= '9',
			char == '.', char == '_', char == '-':
			continue
		default:
			runes[index] = '_'
		}
	}

	sanitized := string(runes)

	// "." 与 ".." 虽然不含分隔符，但拼上 ".yaml" 会得到隐藏文件或
	// 语义可疑的文件名；统一回落到占位名，避免困惑。
	switch sanitized {
	case "", ".", "..":
		return "target"
	}

	return sanitized
}

// CachePath 返回单目标缓存文件路径。
func CachePath(host string) string {
	return filepath.Join(Runtime().Cache, sanitizeHost(host)+".yaml")
}

// timestamp 生成自动命名用的时间戳（精确到秒，本地时区）。
func timestamp() string {
	return time.Now().Format("20060102-150405")
}

// ResolveRecordingPath 计算录像落盘路径：
// 空串或 "auto" 自动生成带时间戳的文件名；相对路径落到 recordings/；
// 绝对路径尊重用户选择。
func ResolveRecordingPath(target string, requested string) (string, bool) {
	runtime := Runtime()

	name := requested
	automatic := false

	if name == "" || name == "auto" {
		automatic = true
		name = sanitizeHost(target) + "-" + timestamp() + ".mp4"
	}

	if !filepath.IsAbs(name) && name != "" {
		name = filepath.Join(runtime.Recordings, name)
	}

	return name, automatic
}

// ResolveSnapshotPath 与录像同规则，扩展名为 .jpg。
func ResolveSnapshotPath(target string, requested string) (string, bool) {
	runtime := Runtime()

	name := requested
	automatic := false

	if name == "" || name == "auto" {
		automatic = true
		name = sanitizeHost(target) + "-" + timestamp() + ".jpg"
	}

	if !filepath.IsAbs(name) && name != "" {
		name = filepath.Join(runtime.Snapshots, name)
	}

	return name, automatic
}

// DefaceProfilePath 返回某目标的 OSD 还原档案路径。
// 「破坏前先存档」是 --undeface 能工作的前提，所以档案按目标隔离。
func DefaceProfilePath(host string) string {
	return filepath.Join(Runtime().Root, "deface-"+sanitizeHost(host)+".json")
}

// ScopePath 返回本地授权边界配置文件路径（~/.pwncamera/scope.yaml）。
func ScopePath() string {
	return filepath.Join(Runtime().Root, constants.SCOPE_FILE_NAME)
}

// DefaultAuditLogPath 返回默认的审计日志路径（~/.pwncamera/audit.jsonl）。
func DefaultAuditLogPath() string {
	return filepath.Join(Runtime().Root, constants.AUDIT_LOG_FILE_NAME)
}
