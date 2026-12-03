# discover — ONVIF 设备发现（组播 + TCP 扫描兜底）

`pwncamera discover [iface|all] [选项]` 用于「先看这片网段有什么摄像头」。
默认只跑 15 秒并持续输出心跳，不会静默等待。

## 两种发现方式

| 方式 | 依赖 | 适用 |
| --- | --- | --- |
| WS-Discovery 组播 | 239.255.255.250:3702，且系统允许发组播 | 同网段、无 VPN、无防火墙拦截 |
| `--mdns` mDNS / DNS-SD | 224.0.0.251:5353 组播 | Axis、Reolink、Ubiquiti、HomeKit/go2rtc 等关闭 ONVIF 的设备 |
| `--ssdp` SSDP / UPnP | 239.255.255.250:1900 组播 | 支持 UPnP DigitalSecurityCamera 或携带厂商特征的摄像头/NVR |
| `--sweep` TCP 扫描 | 只要路由可达 | VPN、企业防火墙、macOS 本地网络限制、Termux |

组播不跨网段，也不保证可用：VPN 会把组播路由吞掉，企业交换机常丢弃，
macOS 13+ 需要「本地网络」权限，Termux 拿不到 Android 的 MulticastLock。
这些情况下 `--sweep` 才是能出结果的方式——它逐个主机做 TCP 探活，
再用 SOAP `GetSystemDateAndTime` 确认是不是 ONVIF 设备。

## 参数

| 参数 | 说明 |
| --- | --- |
| `<iface>` | 指定网卡（如 `en0` / `eth0` / `wlan0`） |
| `all` | 轮换全部已配置 IPv4 的网卡 |
| 省略 | 使用默认出口网卡 |
| `--duration <秒>` | 发现总时长，默认 15；`0` = 持续到 CTRL-C |
| `--round <秒>` | 单轮组播监听窗口，默认 3 |
| `--sweep` | 组播之外追加 TCP 扫描（先扫描、后监听） |
| `--sweep-only` | 跳过组播，只做 TCP 扫描 |
| `--sweep-target <CIDR\|IP>` | 扫描目标，默认取网卡所在 /24 |
| `--no-cache` | 发现结果不写入缓存 |
| `-v, --verbose` | 输出判定依据 |

## 显示

交互终端上是一行**原地转圈的 spinner + 进度条**，不会刷屏：

```
| [####--------]  33% · 第 2/5 轮 · en0 192.168.1.0/24 · 已发现 0 台
```

- 发现设备时 spinner 会让位，打印完整设备信息后继续转；
- 结束时清除该行并恢复光标，不残留控制字符；
- 输出被重定向（管道 / CI / 日志）时自动关闭动画，改为每 5 秒一行纯文本心跳：

```
[*] [------------] ·   0% · en0 192.168.1.0/24 · 已发现 0 台
```

同样的动画也用于 RTSP 端口扫描、凭据爆破、通道枚举、录像与 `--sweep` 的
TCP 扫描进度（百分比 / 计数 / 速率 / ETA）。

## 输出

组播发送失败（例如 `no route to host`、权限拒绝）时会立刻停止等待并给出
针对性建议，而不是继续空转。结束时的摘要会区分「组播命中」与「TCP 扫描命中」。

## 示例

```bash
# 默认：15 秒组播发现
pwncamera discover

# 指定网卡
pwncamera discover en0

# 组播被拦时：TCP 扫描（不依赖组播）
pwncamera discover en0 --sweep

# 只扫 TCP，指定网段
pwncamera discover --sweep-only --sweep-target 192.168.1.0/24

# 持续监听直到 CTRL-C
pwncamera discover --duration 0
```

## 排障

- **0 台设备**：先确认与摄像头同网段；再试 `--sweep`；仍无结果就用
  `pwncamera scan <IP>` 直接对已知地址评估。
- **macOS**：系统设置 → 隐私与安全性 → 本地网络，允许终端访问。
- **Termux**：组播通常不可用，直接用 `--sweep` 或 `scan`。
- **VPN**：断开后重试，或改用 `--sweep`。
- **扫描太慢**：缩小 `--sweep-target`（例如单个 IP 或 /28）。
