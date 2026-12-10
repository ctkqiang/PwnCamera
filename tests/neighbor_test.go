package tests

import (
	"context"
	"errors"
	. "github.com/ctkqiang/pwncamera/internal/network/discovery"
	"reflect"
	"strings"
	"testing"
	"time"
)

// macOS / BSD 的 arp -an 输出：单数字八位组必须补零，incomplete 不能当存活。
const darwinARPTable = `? (192.168.1.1) at b4:b0:24:b6:12:4d on en0 ifscope [ethernet]
? (192.168.1.10) at 7e:89:a2:d0:35:e9 on en0 ifscope [ethernet]
? (192.168.1.11) at (incomplete) on en0 ifscope [ethernet]
? (192.168.1.74) at 46:e7:66:5:7:9f on en0 permanent [ethernet]
? (192.168.1.255) at ff:ff:ff:ff:ff:ff on en0 ifscope [ethernet]
? (45.121.213.129) at (incomplete) on bridge0 ifscope [bridge]
`

// Windows arp -a（中文系统）输出。
const windowsARPTable = `接口: 192.168.1.74 --- 0x9
  Internet 地址         物理地址              类型
  192.168.1.1           b4-b0-24-b6-12-4d     动态
  192.168.1.10          7e-89-a2-d0-35-e9     动态
  192.168.1.255         ff-ff-ff-ff-ff-ff     静态
`

// Linux ip neigh 输出。
const linuxIPNeighTable = `192.168.1.1 dev wlan0 lladdr b4:b0:24:b6:12:4d REACHABLE
192.168.1.11 dev wlan0  FAILED
192.168.1.12 dev wlan0 lladdr 7e:89:a2:d0:35:e9 STALE
192.168.1.13 dev wlan0 lladdr 00:00:00:00:00:00 NOARP
`

// Linux /proc/net/arp 输出。
const linuxProcARPTable = `IP address       HW type     Flags       HW address            Mask     Device
192.168.1.1      0x1         0x2         b4:b0:24:b6:12:4d     *        wlan0
192.168.1.11     0x1         0x0         00:00:00:00:00:00     *        wlan0
192.168.1.12     0x1         0x2         7e:89:a2:d0:35:e9     *        wlan0
`

func TestParseNeighborTableDarwin(t *testing.T) {
	entries := ParseNeighborTable(darwinARPTable)
	if len(entries) != 6 {
		t.Fatalf("应解析出 6 条记录，实际 %d: %+v", len(entries), entries)
	}

	byIP := make(map[string]Neighbor, len(entries))
	for _, entry := range entries {
		byIP[entry.IP] = entry
	}

	live := byIP["192.168.1.10"]
	if !live.Complete || live.MAC != "7e:89:a2:d0:35:e9" || live.Interface != "en0" {
		t.Errorf("存活条目解析错误: %+v", live)
	}

	// macOS 会省略前导零：46:e7:66:5:7:9f 必须归一化成 46:e7:66:05:07:9f。
	short := byIP["192.168.1.74"]
	if short.MAC != "46:e7:66:05:07:9f" {
		t.Errorf("单数字八位组未补零: %q", short.MAC)
	}

	failed := byIP["192.168.1.11"]
	if failed.Complete {
		t.Errorf("incomplete 条目不能判为存活: %+v", failed)
	}
}

func TestParseNeighborTableWindows(t *testing.T) {
	entries := ParseNeighborTable(windowsARPTable)
	if len(entries) != 3 {
		t.Fatalf("应解析出 3 条记录，实际 %d: %+v", len(entries), entries)
	}

	for _, entry := range entries {
		if entry.IP == "192.168.1.1" && (entry.MAC != "b4:b0:24:b6:12:4d" || !entry.Complete) {
			t.Errorf("Windows 条目解析错误: %+v", entry)
		}
	}
}

func TestParseNeighborTableLinuxIPNeigh(t *testing.T) {
	entries := ParseNeighborTable(linuxIPNeighTable)
	if len(entries) != 3 {
		t.Fatalf("应解析出 3 条记录，实际 %d: %+v", len(entries), entries)
	}

	byIP := make(map[string]Neighbor, len(entries))
	for _, entry := range entries {
		byIP[entry.IP] = entry
	}

	if entry := byIP["192.168.1.1"]; !entry.Complete || entry.Interface != "wlan0" {
		t.Errorf("REACHABLE 条目解析错误: %+v", entry)
	}

	if entry := byIP["192.168.1.12"]; !entry.Complete {
		t.Errorf("STALE 且有 MAC 的条目应视为存活: %+v", entry)
	}

	if entry := byIP["192.168.1.13"]; entry.Complete {
		t.Errorf("全零 MAC 不能判为存活: %+v", entry)
	}
}

func TestParseNeighborTableLinuxProcARP(t *testing.T) {
	entries := ParseNeighborTable(linuxProcARPTable)
	if len(entries) != 3 {
		t.Fatalf("应解析出 3 条记录，实际 %d: %+v", len(entries), entries)
	}

	byIP := make(map[string]Neighbor, len(entries))
	for _, entry := range entries {
		byIP[entry.IP] = entry
	}

	if entry := byIP["192.168.1.1"]; !entry.Complete || entry.Interface != "wlan0" {
		t.Errorf("/proc/net/arp 完整条目解析错误: %+v", entry)
	}

	if entry := byIP["192.168.1.11"]; entry.Complete {
		t.Errorf("flags=0x0 的条目不能判为存活: %+v", entry)
	}

	if entry := byIP["192.168.1.12"]; !entry.Complete || entry.MAC != "7e:89:a2:d0:35:e9" {
		t.Errorf("/proc/net/arp 存活条目解析错误: %+v", entry)
	}
}

func TestParseNeighborTableIgnoresGarbage(t *testing.T) {
	entries := ParseNeighborTable("Interface: en0\n# comment\nnot an arp line\n")
	if len(entries) != 0 {
		t.Fatalf("无关行不应产生记录: %+v", entries)
	}
}

func TestNormalizeNeighborMAC(t *testing.T) {
	cases := map[string]string{
		"46:e7:66:5:7:9f":   "46:e7:66:05:07:9f",
		"AC-CC-8E-11-22-33": "ac:cc:8e:11:22:33",
		"accc.8e11.2233":    "ac:cc:8e:11:22:33",
		"AA:BB:CC:DD:EE:FF": "aa:bb:cc:dd:ee:ff",
	}
	for raw, want := range cases {
		got, ok := NormalizeNeighborMAC(raw)
		if !ok || got != want {
			t.Errorf("normalizeNeighborMAC(%q) = %q,%v，期望 %q", raw, got, ok, want)
		}
	}

	for _, invalid := range []string{"", "not-a-mac", "AA:BB", "zz:zz:zz:11:22:33"} {
		if _, ok := NormalizeNeighborMAC(invalid); ok {
			t.Errorf("非法 MAC %q 不应归一化成功", invalid)
		}
	}
}

func TestSweepNeighborsFallsBackToTable(t *testing.T) {
	originalCommand := NeighborTableReader
	t.Cleanup(func() { NeighborTableReader = originalCommand })

	NeighborTableReader = func(context.Context) ([]Neighbor, error) {
		return []Neighbor{
			{IP: "127.0.0.1", MAC: "aa:bb:cc:dd:ee:01", Complete: true},
			{IP: "127.0.0.2", MAC: "", Complete: false},
			{IP: "10.9.9.9", MAC: "aa:bb:cc:dd:ee:02", Complete: true},
		}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	live, entries, err := SweepNeighbors(ctx,
		[]string{"127.0.0.1", "127.0.0.2"},
		NeighborSweepOptions{
			InterfaceIP: "127.0.0.1",
			BatchSize:   2,
			BatchWait:   time.Millisecond,
			PollTimeout: 120 * time.Millisecond,
		})
	if err != nil {
		t.Fatalf("邻居发现失败: %v", err)
	}

	wantLive := []string{"127.0.0.1"}
	if !reflect.DeepEqual(live, wantLive) {
		t.Errorf("存活主机 = %v，期望 %v", live, wantLive)
	}

	if len(entries) != 2 {
		t.Fatalf("候选集内应保留 2 条记录，实际 %+v", entries)
	}

	for _, entry := range entries {
		if strings.HasPrefix(entry.IP, "10.9.9.9") {
			t.Errorf("候选集外的条目不应返回: %+v", entry)
		}
	}
}

func TestSweepNeighborsTableUnreadable(t *testing.T) {
	originalCommand := NeighborTableReader
	t.Cleanup(func() { NeighborTableReader = originalCommand })

	NeighborTableReader = func(context.Context) ([]Neighbor, error) {
		return nil, errors.New("permission denied")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_, _, err := SweepNeighbors(ctx, []string{"127.0.0.1"}, NeighborSweepOptions{
		InterfaceIP: "127.0.0.1",
		BatchSize:   1,
		BatchWait:   time.Millisecond,
		PollTimeout: 50 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("邻居表不可读时必须返回错误，让调用方退回 TCP 扫描")
	}
}

func TestSweepNeighborsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, _, err := SweepNeighbors(ctx, []string{"127.0.0.1"}, NeighborSweepOptions{}); err == nil {
		t.Fatal("已取消的上下文应返回错误")
	}
}
