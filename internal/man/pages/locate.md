# locate — Wi-Fi 信号冷热定位摄像头

`pwncamera locate` 是边走边看的定位表：`hunt` 告诉你「摄像头在
192.168.1.42」，但 IP 不会告诉你它在哪面墙里。locate 只读**系统自带的
Wi-Fi 扫描结果**（不向任何设备发包），把附近接入点按信号强度排开，
重点标出「像摄像头」的 SSID 与 MAC 厂商，并用 ▲ 变热 / ▼ 变冷 提示你
正在走近还是走远——信号最强的位置，就是设备所在的位置。

## 启动

```bash
pwncamera locate
pwncamera locate --ssid HDWIFICAM
pwncamera locate --interval 1 --all
pwncamera locate --once --json
pwncamera locate --json > walk.jsonl
pwncamera locate --help
```

## 判定「像摄像头」

两条互相独立的线索，都是 best-effort（任何一条都可能被绕过）：

| 线索 | 说明 | 绕过方式 |
| --- | --- | --- |
| SSID 特征词 | `HDWIFICAM` / `IPCAM` / `wifi_cam` / `IPC` / `camera` / `p2p` 等廉价摄像头配网默认名 | 用户改名即失效 |
| BSSID OUI | 前 3 字节命中离线摄像头厂商表（`storage.LookupOUI`） | 随机化 MAC 隐藏厂商 |

`--ssid <名称|BSSID>` 给定时只回答「是不是我要跟的那个」：名称按子串
（忽略大小写）匹配，BSSID 归一化后完全一致。

## 选项

| 选项 | 说明 |
| --- | --- |
| `--ssid <名称\|BSSID>` | 只跟踪一个网络 |
| `--interval <秒>` | 读数间隔，默认 `2`，范围 `0.5`–`60` |
| `--once` | 只读一次就退出；没有 `--ssid` 时默认列出全部网络 |
| `--all` | 列出全部附近网络，而不只列像摄像头的 |
| `--json` | NDJSON 输出，每轮读数一行 |
| `-v, --verbose` | 输出判定依据 |

## 平台与限制

| 平台 | 读取方式 | 已知限制 |
| --- | --- | --- |
| macOS | `system_profiler SPAirPortDataType` | 只有 SSID 与 dBm（换算 `2*(dBm+100)`，与 camwho 同口径），拿不到 BSSID；未开定位权限时 SSID 被系统隐藏为 `<redacted>` |
| Linux | `nmcli -t -e yes -f SSID,BSSID,SIGNAL dev wifi list --rescan yes` | 三元组齐全；需 NetworkManager |
| Windows | `netsh wlan show networks mode=bssid` | 信号标签随系统语言变化，按 `Signal` / `信号` / `Señal` / `Sinyal` 多语言匹配并用行尾百分比兜底 |

macOS 的 `<redacted>` 不是 bug：系统要求 App 具备定位权限才返回真实
SSID。到「系统设置 → 隐私与安全性 → 定位服务」给终端打开定位权限即可。

只能看到「在供流 / 广播」的网络摄像头；录到 SD 卡、不开 Wi-Fi 的设备
无法用这种方式找到。

## 输出

交互终端上整屏原地刷新（仪表盘式），管道 / 重定向时降级为逐轮追加，
落盘后仍是一份可回放的走动记录：

```
20:16:45  附近 15 个信号 · 像摄像头 1 个
  [########################]  100%  <redacted>
  [#######################-]   96%  HomeCam       aa:bb:cc:…  某厂商  ▲ 变热
  [##########--------------]   44%  HDWIFICAM     11:22:33:…  廉价模组  ▲ 变热
```

`--json` 每轮输出一行 JSON：

```json
{"time":"20:16:45","total":15,"camera_like":1,"networks":[{"ssid":"HomeCam","bssid":"aa:bb:cc:dd:ee:ff","signal":96,"vendor":"某厂商","camera_like":true,"trend":"warmer"}]}
```

CTRL-C 结束时输出**峰值信号表**：整趟走动里各网络出现过的最强信号，
按强度降序。走到信号最强的位置，设备多半就在附近；再用
`pwncamera hunt <网段>` 定位它的 IP。

表里优先放「像摄像头」的网络；开着 `--all` 却一个都没命中时，退回输出
全程最强的信号（标题会注明「均未判定为摄像头」），并提示这趟的判定结论。
SSID 全被系统写成 `<redacted>` 时会先警告一次：那是没开定位服务，
不是附近没信号。

## 相关命令

- `pwncamera hunt <网段>` — 找到摄像头的 IP、端口与协议证据
- `pwncamera scan <IP>` — 对单台做完整评估
