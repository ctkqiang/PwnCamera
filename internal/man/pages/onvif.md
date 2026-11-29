# onvif — ONVIF 认证、枚举与设备控制

`pwncamera onvif <动作> <目标> [选项]` 走 ONVIF Device/Media/PTZ 服务。
与 `scan` 的内建开关是同一批能力的两条入口：`scan` 面向完整评估，
`onvif` 面向「我只想动这一下」。

## 动作

| 动作 | 说明 |
| --- | --- |
| `info` | 设备信息 + 账号 + 网络 + 配置档 + 流地址 |
| `users` | 枚举设备账号（部分固件返回明文口令） |
| `network` | 主机名 / 网关 / DNS / NTP / 协议端口 / 网卡 |
| `profiles` | 媒体配置档（编码、分辨率） |
| `streams` | 提取 RTSP 流地址（不必再爆破 RTSP） |
| `snapshots` | 提取快照地址 |
| `osd` | 读取 OSD 条目（deface 的前置检查） |
| `logs` | 读取系统日志（System / Access） |
| `ptz` | 读取当前 PTZ 位置 |
| `reboot` | 重启（需确认） |
| `reset` | 恢复出厂（需确认，破坏性） |
| `move` | PTZ 移动，`方向,秒` |
| `deface` | 用 OSD 文字覆盖画面 |
| `undeface` | 从档案还原 OSD |
| `shell` | 交互式会话 |

## 认证机制

- 使用 WS-Security `UsernameToken` + `PasswordDigest`
  （`Base64(SHA1(nonce || created || password))`），不走明文。
- 探测用 `GetSystemDateAndTime`：该调用允许未认证访问，因此
  200/401/400 都能证明「这是 ONVIF 设备」。
- 认证校验用 `GetDeviceInformation`：需要认证且开销最小。

## 示例

    # 完整画像
    pwncamera onvif info 192.168.1.10 -ou admin -op admin

    # 只试一个端口、一个账号
    pwncamera onvif info 192.168.1.10 -oP 8000 -ou admin -op admin

    # 移动摄像头到右侧 2 秒
    pwncamera onvif move 192.168.1.10 right,2

    # 覆盖画面并保存还原档案
    pwncamera onvif deface 192.168.1.10 "AUTHORIZED TEST"

    # 还原
    pwncamera onvif undeface 192.168.1.10

## 缓存

认证成功后凭据写入 `~/.pwncamera/cache/<host>.yaml`，后续命令默认复用
（`--no-cache` 关闭）。复用前会重新验证，失效则回退到完整字典。

## 破坏性动作

`reboot`、`reset`、`deface` 都会改变设备状态：

- `reset` 会清掉网络配置与账号，设备可能从网段上消失，需现场处置。
- `deface` 会同时写一份还原档案到 `~/.pwncamera/deface-<host>.json`；
  档案丢失就只能手工恢复。
