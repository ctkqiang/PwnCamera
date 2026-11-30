// stream.go 封装 ffmpeg/ffplay 的调用。工具本身不解码视频——RTSP
// 会话与编解码交给 ffmpeg 是业界惯例，自己实现只会引入更多 bug。
//
// 关键细节是「优雅停止」：录像进程收到 SIGINT 才会写 moov atom，
// 直接 Kill 得到的 mp4 无法播放。因此这里统一用 SIGINT + Wait。
package functions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/rtsp"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// ffmpegInputArgs 是 RTSP 输入侧的通用参数：
//
//	-rtsp_transport 让 UDP 目标也能工作；-timeout 防止卡死在半开连接。
func ffmpegInputArgs(attempt model.RtspAttempt, timeout time.Duration) []string {
	protocol := attempt.Protocol
	if protocol == "" {
		protocol = "tcp"
	}

	return []string{
		"-rtsp_transport", protocol,
		"-timeout", fmt.Sprintf("%d", timeout.Microseconds()),
		"-i", attempt.URL,
	}
}

// RecordStream 把 RTSP 流录到 mp4，直到用户 CTRL-C。
func RecordStream(ctx context.Context, attempt model.RtspAttempt, outputPath string) error {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return errors.New("未找到 ffmpeg，请先安装（brew install ffmpeg / apt install ffmpeg）")
	}

	if err := os.MkdirAll(filepath.Dir(outputPath), 0o750); err != nil {
		return err
	}

	arguments := append(ffmpegInputArgs(attempt, 10*time.Second),
		"-c", "copy",
		"-y",
		outputPath,
	)

	command := exec.Command("ffmpeg", arguments...)
	command.Stdout = nil
	command.Stderr = nil

	utilities.Info("开始录像: %s", outputPath)
	utilities.Info("按 CTRL-C 停止并完成封装")

	if err := command.Start(); err != nil {
		return fmt.Errorf("启动 ffmpeg 失败: %w", err)
	}

	// 同时监听用户中断与外部 context 取消，两条路径都要走 SIGINT。
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(interrupts)

	stopRequested := false

	go func() {
		select {
		case <-interrupts:
			stopRequested = true
			_ = command.Process.Signal(syscall.SIGINT)
		case <-ctx.Done():
			stopRequested = true
			_ = command.Process.Signal(syscall.SIGINT)
		}
	}()

	// 每秒刷新一次文件大小，让使用者确认「确实在写」。
	utilities.StartProgress("录制中...")
	defer utilities.StopProgress()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	done := make(chan error, 1)
	go func() { done <- command.Wait() }()

	for {
		select {
		case err := <-done:
			size := fileSizeMB(outputPath)

			if err != nil && !stopRequested {
				return fmt.Errorf("ffmpeg 异常退出: %w", err)
			}

			utilities.Success("录像完成: %s (%.2f MB)", outputPath, size)
			return nil

		case <-ticker.C:
			utilities.UpdateProgress(0, 0, fmt.Sprintf("录制中 %s (%.2f MB)", filepath.Base(outputPath), fileSizeMB(outputPath)))
		}
	}
}

// SnapshotStream 抓取单帧 JPEG。
func SnapshotStream(ctx context.Context, attempt model.RtspAttempt, outputPath string) error {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return errors.New("未找到 ffmpeg，请先安装（brew install ffmpeg / apt install ffmpeg）")
	}

	if err := os.MkdirAll(filepath.Dir(outputPath), 0o750); err != nil {
		return err
	}

	arguments := append(ffmpegInputArgs(attempt, 10*time.Second),
		"-frames:v", "1",
		"-q:v", "2",
		"-y",
		outputPath,
	)

	commandContext, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	command := exec.CommandContext(commandContext, "ffmpeg", arguments...)

	if err := command.Run(); err != nil {
		return fmt.Errorf("抓取快照失败: %w", err)
	}

	utilities.Success("快照已保存: %s", outputPath)
	return nil
}

// PreviewStream 用 ffplay 打开串流预览（--legacy 模式）。
func PreviewStream(ctx context.Context, attempt model.RtspAttempt) error {
	if _, err := exec.LookPath("ffplay"); err != nil {
		return errors.New("未找到 ffplay，请先安装 ffmpeg 套件")
	}

	protocol := attempt.Protocol
	if protocol == "" {
		protocol = "tcp"
	}

	utilities.Info("打开实时预览（关闭窗口或 CTRL-C 结束）")
	utilities.Info2("流地址: %s", attempt.URL)

	command := exec.CommandContext(ctx, "ffplay",
		"-rtsp_transport", protocol,
		"-window_title", "pwncamera preview",
		attempt.URL,
	)

	command.Stdout = os.Stdout
	command.Stderr = os.Stderr

	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return nil
		}

		return fmt.Errorf("ffplay 退出: %w", err)
	}

	return nil
}

// ProbeAndValidate 在拉流前做一次轻量校验，避免对着死地址开播放器。
func ProbeAndValidate(ctx context.Context, attempt model.RtspAttempt, timeout time.Duration) bool {
	probe := rtsp.Probe(ctx, attempt.URL, timeout)
	return probe.StreamAvailable
}

// HandleRtspStream 是「找到可用流之后做什么」的分发点：
// 录像、快照、预览或通道枚举。返回枚举到的通道数（未枚举时为 0）。
func HandleRtspStream(ctx context.Context, options *model.ScanOptions, attempt model.RtspAttempt) (int, error) {
	if options.Record != "" {
		path, automatic := storage.ResolveRecordingPath(options.Target, normalizeRecordName(options.Record))
		if automatic {
			utilities.Info("未指定文件名，自动生成: %s", path)
		}

		return 0, RecordStream(ctx, attempt, path)
	}

	if options.Snapshot != "" {
		path, automatic := storage.ResolveSnapshotPath(options.Target, options.Snapshot)
		if automatic {
			utilities.Info("未指定文件名，自动生成: %s", path)
		}

		return 0, SnapshotStream(ctx, attempt, path)
	}

	if options.NoVideo {
		utilities.Note("已禁用视频操作（--no-video），只输出结论")
		return 0, nil
	}

	channels := DiscoverChannels(ctx, attempt, time.Duration(constants.RTSP_STREAM_TIMEOUT)*time.Second)

	if len(channels) > 1 {
		utilities.Success("发现 %d 个可用通道", len(channels))

		choices := make([]utilities.ChannelChoice, 0, len(channels))
		for _, channel := range channels {
			choices = append(choices, utilities.ChannelChoice{Channel: channel.Channel, URL: channel.Attempt.URL})
		}

		selected, err := utilities.SelectChannel(choices, "选择要预览的通道", "")
		if err != nil {
			return len(channels), nil
		}

		if selected != nil {
			for _, channel := range channels {
				if channel.Attempt.URL == selected.URL {
					return len(channels), PreviewStream(ctx, channel.Attempt)
				}
			}
		}

		return len(channels), nil
	}

	if options.Legacy {
		return len(channels), PreviewStream(ctx, attempt)
	}

	utilities.Note("串流可用；用 rtsp play / --record / --snapshot 消费")

	return len(channels), nil
}

// fileSizeMB 返回文件大小（MB），文件不存在时返回 0。
func fileSizeMB(path string) float64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}

	return float64(info.Size()) / (1024 * 1024)
}

// normalizeRecordName 保证扩展名为 .mp4（用户常忘记写）。
func normalizeRecordName(name string) string {
	if name == "" || name == "auto" {
		return name
	}

	if !strings.HasSuffix(strings.ToLower(name), ".mp4") {
		return name + ".mp4"
	}

	return name
}
