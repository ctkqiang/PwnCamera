package utilities

import (
	"bufio"
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/constants"
)

// 交互层：爆破前的破坏性动作（设备重启、恢复出厂）必须由人确认，
// 不能用默认值静默推进。

var (
	// ErrPromptInterrupted 表示用户在交互过程中按下了 CTRL-C。
	ErrPromptInterrupted = errors.New("CTRL-C detected. Aborting execution...")
	// ErrNonInteractive 表示当前运行环境不允许交互（例如 MCP）。
	ErrNonInteractive = errors.New("当前为非交互模式，无法读取终端输入")
)

var stdinReader = bufio.NewReader(os.Stdin)

// Confirm 输出一行 Y/N 提问并等待输入，空回车返回 defaultValue。
func Confirm(prompt string, defaultValue bool) (bool, error) {
	// MCP 工具显式确认过（confirm=true）时不再追问。
	if autoConfirm.Load() {
		return true, nil
	}

	// 非交互模式（MCP / CI / 管道）不能读 stdin——那可能是协议通道。
	if !Interactive() {
		Note("%s（非交互模式，按默认值 %v 继续）", prompt, defaultValue)
		return defaultValue, nil
	}

	// 读输入期间停掉动画，否则 spinner 会和提示行互相覆盖。
	PauseForOutput()
	defer ResumeAfterOutput()

	for {
		hint := "n"
		if defaultValue {
			hint = "y"
		}

		if ColorEnabled() {
			Printf(
				"%s>%s %s [%sy%s/%sn%s] (default: %s): ",
				constants.ColorCyan, constants.ColorReset,
				prompt,
				constants.ColorGreen, constants.ColorReset,
				constants.ColorRed, constants.ColorReset,
				hint,
			)
		} else {
			Printf("> %s [y/n] (default: %s): ", prompt, hint)
		}

		line, Err := stdinReader.ReadString('\n')
		if Err != nil && line == "" {
			// 非交互 stdin（脚本管道）：按默认值推进，避免卡死。
			if errors.Is(Err, os.ErrClosed) || line == "" {
				Println()
				return defaultValue, nil
			}
			Println()
			return defaultValue, nil
		}

		choice := strings.ToLower(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(choice, "y"):
			return true, nil
		case strings.HasPrefix(choice, "n"):
			return false, nil
		case choice == "":
			return defaultValue, nil
		default:
			Warn("无效输入，请输入 (y)es、(n)o 或直接回车使用默认值")
		}
	}
}

// Select 显示带序号的菜单并返回所选条目。items 为空时报错，
// 越界输入重新提问而不是 panic。
func Select(title string, items []string, prompt string) (string, error) {
	if !Interactive() {
		return "", ErrNonInteractive
	}

	if len(items) == 0 {
		return "", errors.New("没有可选项")
	}

	// 菜单与选择同样在动态行存在时也要先让位。
	PauseForOutput()
	defer ResumeAfterOutput()

	Printf("> %s\n", title)

	numbered := make([]KeyValue, 0, len(items))
	for index, item := range items {
		numbered = append(numbered, KeyValue{
			Key:   strconv.Itoa(index+1) + ")",
			Value: item,
		})
	}

	Block(numbered, 3)

	for {
		Printf("%s: ", prompt)

		line, Err := stdinReader.ReadString('\n')
		if Err != nil && line == "" {
			return "", ErrPromptInterrupted
		}

		choice := strings.TrimSpace(line)
		parsed, parseErr := strconv.Atoi(choice)
		if parseErr != nil || parsed < 1 || parsed > len(items) {
			Warn("无效选择，请输入 1 到 %d 之间的数字", len(items))
			continue
		}

		return items[parsed-1], nil
	}
}

// SelectChannel 展示 RTSP 通道列表，返回 nil 表示用户选了「其他」选项。
func SelectChannel(channels []ChannelChoice, prompt string, extraOption string) (*ChannelChoice, error) {
	if !Interactive() {
		return nil, ErrNonInteractive
	}

	PauseForOutput()
	defer ResumeAfterOutput()

	if len(channels) == 0 {
		return nil, errors.New("没有可选的通道")
	}

	Println()

	if extraOption != "" {
		Printf("   0) %s\n", extraOption)
	}

	for index, channel := range channels {
		Printf("   %d) Channel %d: %s\n", index+1, channel.Channel, channel.URL)
	}

	Println()

	for {
		Printf("> %s: ", prompt)

		line, Err := stdinReader.ReadString('\n')
		if Err != nil && line == "" {
			return nil, ErrPromptInterrupted
		}

		parsed, parseErr := strconv.Atoi(strings.TrimSpace(line))
		if parseErr != nil {
			Warn("无效选择")
			continue
		}

		if extraOption != "" && parsed == 0 {
			return nil, nil
		}

		if parsed < 1 || parsed > len(channels) {
			Warn("无效选择，请输入 1 到 %d 之间的数字", len(channels))
			continue
		}

		selected := channels[parsed-1]
		return &selected, nil
	}
}

// ChannelChoice 是通道选择菜单的一行。
type ChannelChoice struct {
	Channel int
	URL     string
}

// ReadLine 读取一行并去掉首尾空白，供交互式 shell 复用。
func ReadLine(prompt string) (string, error) {
	Printf("%s", prompt)

	line, Err := stdinReader.ReadString('\n')
	if Err != nil && line == "" {
		return "", ErrPromptInterrupted
	}

	return strings.TrimSpace(line), nil
}
