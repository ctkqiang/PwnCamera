// discover.go 实现 `pwncamera discover`：WS-Discovery 持续扫描。
//
// 与 scan 分开的原因：发现不需要凭据，也不碰 RTSP，是「先看这片网段
// 有什么」的独立动作；混进 scan 会让「只想知道现场有多少摄像头」
// 变成一次完整评估。
package functions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/network/common"
	"github.com/ctkqiang/pwncamera/internal/network/onvif"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
)

// Discover 是 discover 子命令的实现。
func Discover(arguments []string) error {
	interfaceName := ""
	noCache := false

	verbose := false

	positional := make([]string, 0, 2)
	for _, argument := range arguments {
		switch {
		case argument == "--no-cache":
			noCache = true
		case argument == "--verbose" || argument == "-v":
			verbose = true
		case argument == "-h" || argument == "--help":
			printUsage(discoverUsage)
			return nil
		default:
			positional = append(positional, argument)
		}
	}

	utilities.SetVerbose(verbose)

	if len(positional) > 0 {
		interfaceName = positional[0]
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(interrupts)

	go func() {
		<-interrupts
		utilities.StopProgress()
		cancel()
	}()

	if err := runDiscovery(ctx, interfaceName, noCache); err != nil {
		if ctx.Err() != nil {
			return utilities.ErrInterrupted
		}

		return err
	}

	if ctx.Err() != nil {
		return utilities.ErrInterrupted
	}

	return nil
}

// runDiscovery 是发现主循环。
func runDiscovery(ctx context.Context, interfaceName string, noCache bool) error {
	allInterfaces := strings.EqualFold(interfaceName, "all")

	var selections []common.InterfaceSelection

	switch {
	case allInterfaces:
		listed, err := common.ListDiscoveryInterfaces()
		if err != nil {
			return fmt.Errorf("枚举网卡失败: %w", err)
		}

		if len(listed) == 0 {
			return errors.New("没有可用的 IPv4 网卡")
		}

		selections = listed

		pairs := make([]utilities.KeyValue, 0, len(listed))
		for _, selection := range listed {
			pairs = append(pairs, utilities.KeyValue{
				Key:   selection.Name,
				Value: common.FormatInterfaceSubnet(selection),
			})
		}

		utilities.Info("将轮换以下网卡进行发现:")
		utilities.Block(pairs, 3)

	case interfaceName == "":
		selection := common.GetDefaultInterface()

		if selection.Name != "" {
			utilities.Warn("未指定网卡，使用默认出口 %s（%s）",
				selection.Name, common.FormatInterfaceSubnet(selection))
		} else {
			utilities.Warn("未指定网卡，交给系统自动选择")
		}

		selections = []common.InterfaceSelection{selection}

	default:
		selection := common.ResolveInterfaceSelection(interfaceName)
		if selection.IPv4 == "" {
			return fmt.Errorf("无法解析网卡 %s 的 IPv4 地址", interfaceName)
		}

		utilities.Info("使用网卡 %s（%s）进行发现",
			selection.Name, common.FormatInterfaceSubnet(selection))

		selections = []common.InterfaceSelection{selection}
	}

	seen := make(map[string]bool, 8)
	iteration := 0
	timeout := time.Duration(constants.ONVIF_DISCOVERY_TIMEOUT) * time.Second

	// 同一个失败原因只提示一次：环境里组播常被防火墙/VPN/沙箱拦掉，
	// 每秒刷十遍同样的警告除了淹没终端没有任何信息量。
	lastError := ""

	for {
		select {
		case <-ctx.Done():
			return reportDiscoverySummary(seen)
		default:
		}

		index := iteration % len(selections)
		pass := iteration/len(selections) + 1
		selection := selections[index]

		utilities.UpdateProgress(0, 0, fmt.Sprintf("发现中：%s 第 %d 轮（CTRL-C 停止）", displayInterface(selection), pass))
		iteration++

		devices, err := onvif.Discover(ctx, selection.IPv4, timeout)
		if err != nil {
			message := stableErrorKey(err)

			if message != lastError {
				utilities.Warn("在 %s 上发现失败: %v", displayInterface(selection), err)
				utilities.Info("提示：组播（239.255.255.250:3702）可能被防火墙、VPN 或沙箱拦截；也可用 -P/scan 直接对已知 IP 探测")
				lastError = message
			} else {
				utilities.Debug("发现重试仍失败: %v", err)
			}

			// 失效也要退避，否则会以 CPU 速度空转。
			select {
			case <-ctx.Done():
				return reportDiscoverySummary(seen)
			case <-time.After(time.Duration(constants.ONVIF_DISCOVERY_DELAY) * time.Millisecond):
			}

			continue
		}

		lastError = ""

		for _, device := range devices {
			key := fmt.Sprintf("%s|%d", device.Host, device.Port)
			if seen[key] {
				continue
			}

			seen[key] = true
			printDiscoveredDevice(device)

			if noCache {
				continue
			}

			scopeInfo := onvif.ParseScopes(device.Scopes)
			if scopeInfo.Manufacturer != "" {
				storage.UpsertOnvifDiscovery(device.Host, scopeInfo.Manufacturer)
				utilities.Info2("已把发现结果写入缓存: %s (%s)", device.Host, scopeInfo.Manufacturer)
			}
		}

		// 所有网卡轮完一轮才停 2 秒：单网卡时即每轮一次，
		// 多网卡时不会在网卡之间额外空转。
		if iteration%len(selections) == 0 {
			select {
			case <-ctx.Done():
				return reportDiscoverySummary(seen)
			case <-time.After(2 * time.Second):
			}
		}
	}
}

// stableErrorKey 提取错误的稳定部分用于去重。
//
// 网络错误里带本地临时端口（"write udp4 192.168.1.117:49618->..."），
// 每次重试都不一样；直接比较全文会让去重失效，退化成刷屏。
func stableErrorKey(err error) string {
	message := err.Error()

	// 取最后一个 ": " 之后的内容（如 "write: broken pipe"），
	// 它是同类错误的共同后缀。
	if index := strings.LastIndex(message, ": "); index >= 0 {
		return message[index+2:]
	}

	return message
}

// displayInterface 格式化网卡标签用于进度行。
func displayInterface(selection common.InterfaceSelection) string {
	name := selection.Name
	if name == "" {
		name = "默认网卡"
	}

	subnet := common.FormatInterfaceSubnet(selection)
	if subnet == "" {
		return name
	}

	return fmt.Sprintf("%s %s", name, subnet)
}

// printDiscoveredDevice 输出一台设备的发现块。
func printDiscoveredDevice(device model.DiscoveryDevice) {
	protocol := "http"
	if device.UseHTTPS {
		protocol = "https"
	}

	scopes := onvif.ParseScopes(device.Scopes)

	pairs := []utilities.KeyValue{
		{Key: "主机", Value: device.Host},
		{Key: "端口", Value: fmt.Sprintf("%d", device.Port)},
		{Key: "协议", Value: protocol},
		{Key: "类型", Value: onvif.FormatTypes(device.Types)},
		{Key: "XAddrs", Value: strings.Join(device.XAddrs, ", ")},
	}

	if scopes.Manufacturer != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "厂商", Value: scopes.Manufacturer})
	}
	if scopes.Name != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "名称", Value: scopes.Name})
	}
	if scopes.Hardware != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "硬件", Value: scopes.Hardware})
	}
	if scopes.MAC != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "MAC", Value: scopes.MAC})
	}
	if scopes.Country != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "国家", Value: scopes.Country})
	}
	if scopes.Capabilities != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "能力", Value: scopes.Capabilities})
	}

	utilities.Success("发现 ONVIF 设备: %s:%d", device.Host, device.Port)
	utilities.Block(pairs, 3)
}

// reportDiscoverySummary 在退出时汇报总数。
func reportDiscoverySummary(seen map[string]bool) error {
	utilities.StopProgress()

	if len(seen) == 0 {
		utilities.Warn("在停止前没有发现任何 ONVIF 设备")
		return nil
	}

	utilities.Success("发现结束，共识别 %d 台 ONVIF 设备", len(seen))
	return nil
}
