// updatecheck.go 实现「有新版本」的被动提醒。
//
// 设计目标是「不拖慢启动、不打扰脚本、不在离线时刷错误」：
//   - 交互终端才提示；管道 / CI / NO_COLOR 场景完全不碰网络；
//   - 结果缓存 24 小时，过期才在后台刷新（goroutine，不阻塞命令）；
//   - 提醒只打一行，真正升级仍由用户执行 pwncamera update；
//   - 可用 PWNCAMERA_NO_UPDATE_CHECK=1 永久关闭。
package functions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
	"github.com/ctkqiang/pwncamera/internal/version"
)

const (
	// updateCheckInterval 是检查间隔：一天一次足够，也不会对 GitHub API 造成压力。
	updateCheckInterval = 24 * time.Hour
	// updateCheckTimeout 限制后台检查耗时，避免慢网拖住进程退出。
	updateCheckTimeout = 4 * time.Second
	// updateCheckFileName 是缓存文件名，落在 ~/.pwncamera 下。
	updateCheckFileName = "update-check.json"
)

// updateCheckState 是缓存内容。
type UpdateCheckState struct {
	CheckedAt time.Time `json:"checked_at"`
	Latest    string    `json:"latest"`
	Current   string    `json:"current"`
}

// MaybeNotifyUpdate 在命令执行前做一次「轻量」的新版本提醒。
//
// command 用于跳过不该被打扰的命令（例如 update 本身、help、man、version）。
func MaybeNotifyUpdate(command string) {
	if os.Getenv("PWNCAMERA_NO_UPDATE_CHECK") != "" {
		return
	}

	// 只打扰交互式使用：脚本、管道、CI 里多一行提示就会影响解析。
	if !utilities.InteractiveOutput() {
		return
	}

	switch command {
	case "update", "help", "man", "version", "mcp":
		return
	}

	current := version.Normalize(constants.EffectiveVersion())

	State, ok := ReadUpdateCheck()
	if ok && State.Latest != "" && version.Compare(State.Latest, current) > 0 {
		utilities.Warn("有新版本 %s（当前 %s）→ %s update",
			State.Latest, current, constants.TOOL_NAME)
	}

	if ok && time.Since(State.CheckedAt) < updateCheckInterval {
		return
	}

	// 后台刷新：命令不会被网络拖慢；进程提前退出时这次结果就丢掉，
	// 下次启动会重试（最多一天一次）。
	go RefreshUpdateCheck(current)
}

// refreshUpdateCheck 拉取最新发布 tag 并写缓存，失败静默。
func RefreshUpdateCheck(current string) {
	Info, err := fetchReleaseWithTimeout("", updateCheckTimeout)
	if err != nil {
		return
	}

	WriteUpdateCheck(UpdateCheckState{
		CheckedAt: time.Now().UTC(),
		Latest:    version.Normalize(Info.TagName),
		Current:   current,
	})
}

// updateCheckPath 返回缓存文件路径。
func UpdateCheckPath() string {
	return filepath.Join(storage.Runtime().Root, updateCheckFileName)
}

// readUpdateCheck 读取缓存；任何错误都当作「没有缓存」。
func ReadUpdateCheck() (UpdateCheckState, bool) {
	raw, err := os.ReadFile(UpdateCheckPath())
	if err != nil {
		return UpdateCheckState{}, false
	}

	var State UpdateCheckState
	if err := json.Unmarshal(raw, &State); err != nil {
		return UpdateCheckState{}, false
	}

	if State.CheckedAt.IsZero() || State.Latest == "" {
		return UpdateCheckState{}, false
	}

	return State, true
}

// writeUpdateCheck 原子写缓存（临时文件 + rename），失败静默。
func WriteUpdateCheck(State UpdateCheckState) {
	path := UpdateCheckPath()

	if err := os.MkdirAll(filepath.Dir(path), constants.DIR_PERMISSION); err != nil {
		return
	}

	encoded, err := json.MarshalIndent(State, "", "  ")
	if err != nil {
		return
	}

	temporary, err := os.CreateTemp(filepath.Dir(path), ".update-check-*")
	if err != nil {
		return
	}

	temporaryPath := temporary.Name()

	defer func() { _ = os.Remove(temporaryPath) }()

	if _, err := temporary.Write(encoded); err != nil {
		_ = temporary.Close()
		return
	}

	if err := temporary.Chmod(constants.FILE_PERMISSION); err != nil {
		_ = temporary.Close()
		return
	}

	if err := temporary.Close(); err != nil {
		return
	}

	_ = os.Rename(temporaryPath, path)
}
