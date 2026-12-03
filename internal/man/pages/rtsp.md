# rtsp — RTSP 探测、爆破、通道枚举与拉流

`pwncamera rtsp <动作> <目标> [选项]` 覆盖 RTSP 侧全部动作。

## 动作

| 动作 | 说明 |
| --- | --- |
| `banner` | 发 OPTIONS 取 Server 头并反推厂商 |
| `probe` | 探测显式 URL（`--url rtsp://...`） |
| `inspect` | 纯 Go 解析 SDP：编码 / 分辨率 / 控制轨 / 隐藏音频轨（`--json`） |
| `brute` | 只做凭据爆破，输出可用组合 |
| `channels` | 在可用流上枚举通道 |
| `record` | 录像到 mp4（`--out`） |
| `snapshot` | 抓单帧 JPEG（`--out`） |
| `play` | ffplay 实时预览 |

## SDP 深度解析（inspect）

`rtsp inspect` 不依赖 ffmpeg：自己做 DESCRIBE + SDP 解析，输出每条轨道的编码、
时钟频率、分辨率、帧率、控制轨与方向，并检测没有视频伴随的隐藏音频轨
（麦克风/环境音可能随 RTSP 流一起暴露）。

```bash
pwncamera rtsp inspect 192.168.1.10 --json
pwncamera rtsp inspect --url 'rtsp://admin:admin@192.168.1.10:554/Streaming/Channels/101'
```

设备返回的 SDP 字段（SessionName、Content-Base、编码参数等）属于不可信数据：
文本输出统一按 JSON 字符串字面量展示，并过滤零宽/双向覆盖等不可见字符，
避免设备内容被当成指令执行（提示词注入）。

## 认证

只实现 Basic 与 Digest(MD5, qop=auth)：摄像头固件几乎不实现
SHA-256 / auth-int，为不存在的场景写代码只会增加出错面。

判定逻辑：

- `200` → 凭据有效 + 路径有效 + 可播
- `401` → 带挑战重发；仍 401 才算凭据错
- `404/454` → **凭据有效、路径无效**（继续换路径有意义）
- 其他 → 连得上但不通

## 知识库

内建 460+ 厂商档案（`internal/data/rtsp.yaml`），每条含：

- `banners`：用于从 Server 头反推厂商的子串
- `paths.tcp/udp`：连接串候选，`{channel}` 会展开成 1/2/101/102
- `creds`：该厂商出厂常见账号口令

用 `pwncamera vendors [关键词]` 查看。

## 通道枚举的假阳性防护

部分固件忽略通道标识符，对任何通道号都返回 200。因此枚举前会先用
哨兵通道（1337/31337/65535）验证：若哨兵也「可播」，说明设备忽略
标识符，会提示用户确认后再继续。

## 示例

    # 取横幅
    pwncamera rtsp banner 192.168.1.10

    # 只爆破，看有哪些可用组合
    pwncamera rtsp brute 192.168.1.10 -u admin

    # 列举 DVR 的全部通道
    pwncamera rtsp channels 192.168.1.10 --multi-channel

    # 录像 30 秒后 CTRL-C 收尾
    pwncamera rtsp record 192.168.1.10 --out auto

    # 探测一条已知 URL
    pwncamera rtsp probe --url 'rtsp://admin:admin@192.168.1.10:554/Streaming/Channels/101'

## 依赖

`record`/`snapshot` 需要 `ffmpeg`，`play` 需要 `ffplay`，熔断探测需要
`ffprobe`（socket 解析失败时的兜底）。缺失时会明确报错并给出安装方式。
