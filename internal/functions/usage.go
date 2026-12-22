// usage.go 集中所有子命令的帮助文本。
//
// 为什么集中：帮助文本是最常被浏览、也最容易和代码走偏的部分。
// 放在一个文件里，改参数时能顺手看到「这里还有一处文档」，也让
// `pwncamera help <command>` 与各命令的 -h 输出天然保持同一份内容。
//
// 排版约定（全文件统一）：
//
//	用法: 一行式签名
//	空行
//	分组名                     ← 两个空格缩进、无冒号
//	  开关/参数 <占位>          描述（对齐到组内最长项）
//	空行
//	示例:
//	  $ 可直接复制的命令
package functions

const scanUsage = `用法: pwncamera scan <target> [选项]
  pwncamera <target>                等价于 scan <target>

目标
  <target>                           IP 地址或主机名

ONVIF
  -oP, --onvif-port <port>         只测指定 ONVIF 端口
  -ou, --onvif-username <user>     ONVIF 用户名或字典文件
  -op, --onvif-password <pass>     ONVIF 口令或字典文件
  --skip-onvif                     跳过 ONVIF 链路
  --reboot                         重启设备（需确认）
  --reset                          恢复出厂设置（破坏性）
  --deface [消息]                  OSD 覆盖画面并保存还原档案
  --undeface                       还原上次覆盖
  --move <dir,sec>                 PTZ 移动，可重复（如 right,2）
  --shell                          进入 ONVIF 交互式会话

RTSP
  -P, --rtsp-port <port>           只测指定 RTSP 端口
  -u, --username <user>            RTSP 用户名或字典文件
  -p, --password <pass>            RTSP 口令或字典文件
  -cn, --connection-string <conn-str>    连接串或字典文件
  --protocol <tcp|udp>             传输协议（默认 tcp）
  --vendor <厂商>                  手工指定厂商，跳过横幅识别
  --banner                         只抓横幅后退出
  --multi-channel                  优先尝试通道路径
  --record [文件名]                录像（auto = 自动命名）
  --snapshot [文件名]              抓拍（auto = 自动命名）
  --no-video                       不拉流
  --legacy                         用 ffplay 预览

运行
  --timeout <sec>                   流探测超时（默认 10）
  --threads <N>                    并发数（默认 1）
  --rate <速率>                    请求节流上限（如 2/s、30/m，防止压垮摄像头）
  --gentle                         温和模式：单并发、1.5/s 限速并开启设备防锁定熔断
  --lockout-limit <N>              连续连接异常达到 N 次自动熔断（0 表示关闭）
  --no-cache                       不读不写缓存
  --fresh                          忽略缓存但写入新结果
  -srt, --skip-reachability        跳过可达性检查
  --audit                          扫描完成后执行被动安全态势评估与已知 CVE 匹配
  -h, --help                       显示本帮助

示例:
  $ pwncamera scan 192.168.1.10
  $ pwncamera scan 192.168.1.10 -ou admin -op admin
  $ pwncamera scan 192.168.1.10 --record auto
  $ pwncamera scan 192.168.1.10 --skip-onvif --vendor Hikvision -cn /Streaming/Channels/101`

const DiscoverUsage = `用法: pwncamera discover [iface|all] [选项]

参数
  <iface>                          在指定网卡上发现（如 en0 / eth0 / wlan0）
  all                              轮换全部已配置 IPv4 的网卡
  省略                             使用默认出口网卡

选项
  --duration <sec>                 发现总时长（默认 15；0 = 持续到 CTRL-C）
  --round <sec>                    单轮组播监听窗口（默认 3）
  --sweep                          组播之外追加 TCP 扫描（绕过组播限制）
  --sweep-only                     跳过组播，只做 TCP 扫描
  --sweep-target <cidr|ip>         TCP 扫描目标，默认取网卡所在 /24
  --mdns                           同时执行 mDNS / DNS-SD 摄像头发现（224.0.0.251:5353）
  --ssdp                           同时执行 SSDP / UPnP 摄像头发现（239.255.255.250:1900）
  --all-protocols                  同时启用 WS-Discovery + mDNS + SSDP 全部发现协议
  --no-cache                       发现结果不写入缓存
  -v, --verbose                    输出判定依据

说明:
  每轮打印心跳（轮次 / 已用时间 / 总时长 / 已发现台数），不会出现「静默卡住」。
  组播（239.255.255.250:3702）不跨网段，且常被 VPN、防火墙、
  macOS 本地网络权限、Termux 组播限制拦掉；被拦时会立刻停止等待并给出建议。
  这些环境请直接用 --sweep（TCP 探活 + SOAP 确认），或对已知 IP 用 scan。

示例:
  $ pwncamera discover
  $ pwncamera discover en0
  $ pwncamera discover en0 --sweep
  $ pwncamera discover --sweep-only --sweep-target 192.168.1.0/24
  $ pwncamera discover all --duration 60`

const onvifUsage = `用法: pwncamera onvif <action> <target> [选项]

动作
  info <target>                      设备信息 + 账号 + 网络 + 流地址
  users <target>                     枚举设备账号与权限
  network <target>                   主机名 / 网关 / DNS / NTP / 网卡
  profiles <target>                  媒体配置档与分辨率
  streams <target>                   提取 RTSP 流地址
  snapshots <target>                 提取快照地址
  osd <target>                       读取 OSD 条目
  logs <target>                      读取系统日志
  ptz <target>                       读取当前 PTZ 位置
  reboot <target>                    重启设备（需确认）
  reset <target>                     恢复出厂设置（破坏性）
  move <target> <dir,sec>            PTZ 移动，方向 left/right/up/down
  deface <target> [消息]             OSD 覆盖画面
  undeface <target>                  从档案还原 OSD
  shell <target>                     交互式 ONVIF 会话

选项
  -oP, --onvif-port <port>         只测指定端口
  -ou, --onvif-username <user>     用户名或字典文件
  -op, --onvif-password <pass>     口令或字典文件
  --threads <N>                    并发数（默认 1）
  --no-cache                       不复用也不写入缓存

示例:
  $ pwncamera onvif info 192.168.1.10 -ou admin -op admin
  $ pwncamera onvif streams 192.168.1.10
  $ pwncamera onvif move 192.168.1.10 right,2
  $ pwncamera onvif deface 192.168.1.10 "AUTHORIZED TEST"`

const rtspUsage = `用法: pwncamera rtsp <action> <target> [选项]

动作
  banner <target>                    读取 Server 横幅并反推厂商
  probe --url <rtsp://...>         探测一条显式 URL（目标可省略）
  inspect <target>                 纯 Go 解析 SDP 轨道/编码与隐藏音频流（免 ffmpeg）
  brute <target>                     只做凭据爆破，输出可用组合
  channels <target>                  枚举 DVR/NVR 可用通道
  record <target> --out <文件>       录像（auto = 自动命名）
  snapshot <target> --out <文件>     抓拍（auto = 自动命名）
  play <target>                      ffplay 实时预览

选项
  -P, --rtsp-port <port>           只测指定端口
  -u, --username <user>            用户名或字典文件
  -p, --password <pass>            口令或字典文件
  -cn, --connection-string <conn-str>    连接串或字典文件
  --vendor <厂商>                  手工指定厂商
  --protocol <tcp|udp>             传输协议（默认 tcp）
  --threads <N>                    并发数（默认 1）
  --timeout <sec>                   流探测超时（默认 10）
  --multi-channel                  优先尝试通道路径
  --url <rtsp://...>               probe / inspect 动作可显式指定完整 URL
  --json                           以 JSON 输出（inspect 动作）
  --out <文件>                     record / snapshot 输出路径
  --no-cache                       不复用也不写入缓存

示例:
  $ pwncamera rtsp banner 192.168.1.10
  $ pwncamera rtsp probe --url 'rtsp://admin:admin@192.168.1.10:554/live'
  $ pwncamera rtsp channels 192.168.1.10 --multi-channel
  $ pwncamera rtsp record 192.168.1.10 --out auto`

const vendorsUsage = `用法: pwncamera vendors [keyword]
  pwncamera vendors --mac <MAC|OUI>

参数与选项
  [关键词]                         只列出名称包含该子串的厂商（大小写不敏感）
  --mac <MAC|OUI>                  根据 MAC 地址或 6 位 OUI 前缀离线反推摄像头 OEM 厂商

示例:
  $ pwncamera vendors
  $ pwncamera vendors hik
  $ pwncamera vendors --mac AC:CC:8E:11:22:33`

const cacheUsage = `用法: pwncamera cache <action>

动作
  list                             列出全部缓存目标（不含口令）
  show <target>                    显示单目标内容（口令以 * 遮蔽）
  status                           查看缓存加密状态（AES-256-GCM / 明文统计）
  lock                             用 PWNCAMERA_VAULT_KEY 加密全部明文缓存
  unlock                           用 PWNCAMERA_VAULT_KEY 解密全部缓存（需确认）
  clear                            清空全部缓存并清理 deface 档案（需确认）
  path                             打印缓存目录路径

说明:
  缓存位于 ~/.pwncamera/cache/<host>.yaml，权限 0600。
  设置环境变量 PWNCAMERA_VAULT_KEY 后，所有新写入的缓存自动采用 AES-256-GCM
  加密落盘（PBKDF2-HMAC-SHA256 派生密钥），在笔记本与 Termux 共享存储下更安全。
  录像与抓拍默认落在 ~/.pwncamera/{recordings,snapshots}。
  设置环境变量 PWNCAMERA_HOME 可整体改到别的目录。

示例:
  $ pwncamera cache list
  $ pwncamera cache status
  $ PWNCAMERA_VAULT_KEY="my-passphrase" pwncamera cache lock
  $ pwncamera cache show 192.168.1.10
  $ pwncamera cache clear`

const updateUsage = `用法: pwncamera update [选项]

选项
  --check, -c                      只检查是否有新版本
  --version <tag>                  安装指定版本（如 v0.2.0，可省略 v）
  --force                          版本相同时强制重装
  --json                           以 JSON 输出检查结果（脚本用）
  --via-go                         用 go install 升级（go install 安装的用户适用）
  -h, --help                       显示本帮助

说明:
  从 GitHub Releases 下载与当前系统/架构匹配的包，校验 sha256 后原地替换；
  Windows 会写出 pwncamera.exe.new 由用户手动替换。
  go install 安装的用户可加 --via-go：等价 go install github.com/ctkqiang/pwncamera@latest，
  不依赖预编译资产；两者升级到同一路径（GOBIN 或 GOPATH/bin）。
  发布通道可用环境变量覆盖（镜像 / 离线 / 测试）：
    PWNCAMERA_RELEASE_API=https://mirror.example/repos/...
  升级提醒：交互终端上每天最多检查一次，有新版本时提示一行；
  脚本或 CI（非 TTY）不检查，也可用 PWNCAMERA_NO_UPDATE_CHECK=1 关闭。

示例:
  $ pwncamera update --check
  $ pwncamera update --json
  $ pwncamera update
  $ pwncamera update --version v0.2.0 --force
  $ pwncamera update --via-go
  $ pwncamera update --via-go --version v0.2.0
  $ PWNCAMERA_RELEASE_API=https://ghproxy.example/... pwncamera update`

const manUsage = `用法: pwncamera man [page]

参数
  [页面]                           页面名；省略时列出全部页面

可用页面:
  scan / audit / onvif / rtsp / discover / hunt / locate / feeds / tui / web / cache / install / mcp

示例:
  $ pwncamera man
  $ pwncamera man scan`

const installUsage = `用法: pwncamera update --check | pwncamera update
      go install github.com/ctkqiang/pwncamera@latest

安装
  go install <module>@latest       安装/升级到最新版本
  go install <module>/cmd/pwncamera@latest   同上（命令目录入口）
  Releases 资产                      手动下载对应平台包

升级
  pwncamera update --check         只检查是否有新版本
  pwncamera update                 下载 → 校验 sha256 → 原子替换

平台
  darwin/linux/windows/freebsd     直接可用
  Termux(android/arm64)            无 ping 时自动跳可达性检查

示例:
  $ go install github.com/ctkqiang/pwncamera@latest
  $ pwncamera update --check
  $ pwncamera update
  $ pwncamera man install`

const mcpUsage = `用法: pwncamera mcp [--verbose] [--help]

以 MCP（Model Context Protocol）服务端运行：通过 stdin/stdout 讲 JSON-RPC 2.0，
日志走 stderr。供 Claude Desktop / Cursor / 自建 agent 等 LLM 客户端接入。
也可单独构建入口：go build -o pwncamera-mcp ./cmd/mcp

客户端配置 / Client config:
  {
    "mcpServers": {
      "pwncamera": { "command": "pwncamera", "args": ["mcp"] }
    }
  }

工具 / Tools:
  pwncamera_version   版本信息
  pwncamera_help      命令帮助
  discover_devices    发现 ONVIF 设备（组播 / TCP 扫描）
  hunt_lan            局域网狩猎（ONVIF/RTSP/HTTP/MJPEG/WebRTC/手机 App）
  scan_target         完整评估（认证 → 枚举 → 通道）
  audit_target        被动安全态势评估与已知 CVE 指纹匹配（支持离线模式）
  onvif_query         ONVIF 枚举（info/users/network/profiles/streams/...）
  onvif_control       ONVIF 控制（reboot/reset/move/deface/undeface）
  rtsp_banner         读 RTSP 横幅
  rtsp_probe          探测单条 rtsp:// URL
  rtsp_inspect        RTSP SDP 深度解析与隐藏音频轨检测（confirm=true，默认仅私网）
  rtsp_bruteforce     RTSP 凭据爆破
  rtsp_channels       通道枚举
  rtsp_snapshot       抓拍单帧
  vendors_list        厂商知识库
  scope_status        授权边界与审计日志状态 / 目标预检
  cache_manage        缓存查看/清理
  update_check        检查新版本

日志 / Logging:
  默认                             启动信息 + 每次请求（method / id / 工具名）+ 耗时、输出大小与错误
  -v, --verbose                    追加报文原文、应答原文与工具输出预览
  PWNCAMERA_MCP_VERBOSE=1          同上（环境变量，适合写进客户端配置）
  --scope <规则>                   限定允许访问的目标范围（也可用 PWNCAMERA_SCOPE 或 scope.yaml）
  --audit-log <文件|auto>          将每次工具调用与越界拦截写入 JSONL（也可用 PWNCAMERA_AUDIT_LOG）
  所有日志只写 stderr，stdout 只走 JSON-RPC 报文

安全 / Safety:
  仅限已授权目标；reboot/reset/deface/undeface 与 cache clear 必须显式 confirm=true。

示例 / Example:
  $ pwncamera mcp
  $ go build -o pwncamera-mcp ./cmd/mcp && ./pwncamera-mcp`

const huntUsage = `用法: pwncamera hunt [网卡|CIDR|all] [选项]

在局域网里找「像摄像头」的服务：ONVIF、RTSP、HTTP(S) 面板、MJPEG 流、
WebRTC 网关（MediaMTX / go2rtc）、小米 miIO 设备（米家摄像头/网关），
以及手机端 IP 摄像头 App（IP Webcam / DroidCam / Iriun / EpocCam /
Camo / CameraFi）。

发现顺序：按真实掩码展开候选主机 → ARP/邻居表存活发现 → WS-Discovery /
mDNS / SSDP / miIO 协议发现 → TCP 端口与协议指纹 → 汇总设备清单。

目标
  [网卡|CIDR|all]                   en0 / 192.168.1.0/24 / 192.168.1.10 / all
  --target <CIDR|IP>                同上，显式指定
  --wide                            按网卡真实掩码扫描整个网段（上限 /16）
                                    不加时：/22 以内按掩码扫，更大只扫本 /24

扫描
  --ports <列表>                    只扫描这些端口（逗号分隔，支持 1-1000 区间）
  --deep                            并入 RTSP / ONVIF 知识库端口（更慢更全）
  --threads <N>                     主机并发（默认 64，上限 128；端口并发自动放大）
  --timeout <秒>                    单次 TCP / HTTP 探测超时（默认 1）

发现（默认全部开启）
  --no-broadcast                    跳过 mDNS / SSDP / WS-Discovery 组播/广播发现
  --no-mdns                         跳过 mDNS / DNS-SD
  --no-ssdp                         跳过 SSDP / UPnP
  --no-onvif-discovery              跳过 WS-Discovery
  --no-miio                         跳过小米 miIO（UDP 54321 单播 + 广播）
  --no-neighbor                     跳过 ARP / 邻居表存活发现，直接扫描全部候选
  --mdns / --ssdp                   兼容旧脚本（现已默认开启）

协议确认
  --no-onvif                        跳过 ONVIF SOAP 确认
  --no-rtsp                         跳过 RTSP OPTIONS 确认
  --no-http                         跳过 HTTP(S) 指纹
  --no-proprietary                  跳过雄迈（34567）/ 大华（37777）私有协议指纹
  --all-http                        普通 HTTP 面板也列出来（默认只报像摄像头的）

手机摄像头
  --grab                            对发现的 MJPEG / 抓拍端点抓取首帧（JPEG/PNG）
  --grab-dir <目录>                 抓帧保存目录（默认 ~/.pwncamera/snapshots）
  --play                            用 ffplay 打开第一条 HTTP 媒体流做实时预览

报告
  --report <文件|目录|auto>         生成自包含 HTML 取证报告（内嵌快照，无外部依赖）
                                    auto → ~/.pwncamera/reports/hunt-<目标>-<时间>.html

输出
  --inventory                       列出全部在线主机（IP / MAC 厂商 / 端口 / 服务）
  --json                            JSON 输出（字段稳定，适合脚本；不能与 --play 同用）
  -v, --verbose                     输出判定依据（含每台主机的开放端口）

判定
  每台主机按「协议应答 + 摄像头端口 + MAC 厂商」评分并分档：
  ≥3 疑似摄像头、1-2 需要人工确认、0 正常；「主机判定」表按分值排序，
  JSON 的 hosts 里带 score / verdict / reasons 字段。

说明
  自动选择默认路由所在的物理网卡（en0 / wlan0 / eth0），不会误选 hotspot
  网桥或 docker0；Termux 双卡优先 Wi-Fi，不扫移动数据（rmnet/ccmni）。
  摄像头 Web UI 要求登录时，会以「HTTP 面板（需认证）」列出，而不是丢弃。
  手机端摄像头应用会单独汇总；--grab 保存首帧，--play 调用 ffplay 预览。
  这些动作只针对已在网络上供流的应用，不会远程打开手机摄像头。
  结果为空时会打印开放端口、在线设备清单与排查方向（AP 隔离 / VPN / 跨网段）。

示例:
  $ pwncamera hunt wlan0
  $ pwncamera hunt en0
  $ pwncamera hunt 10.0.0.0/16 --wide --inventory
  $ pwncamera hunt 192.168.1.0/24 --deep
  $ pwncamera hunt --target 192.168.1.0/24 --json
  $ pwncamera hunt en0 --all-http -v
  $ pwncamera hunt en0 --grab --grab-dir ~/Pictures/pwncamera
  $ pwncamera hunt 192.168.1.23 --play
  $ pwncamera hunt 10.0.0.0/16 --wide --report auto

注意：仅对已授权网段使用；HTTP 指纹只发送 GET 请求，不会提交凭据或修改设备。`

const locateUsage = `用法: pwncamera locate [选项]

边走边看的 Wi-Fi 信号冷热表：只读系统自带的 Wi-Fi 扫描结果，不向任何
设备发包。把附近接入点按信号强度排开，重点标出「像摄像头」的 SSID 与
MAC 厂商，并用 ▲ 变热 / ▼ 变冷 提示你正在走近还是走远——信号最强的
位置，就是设备所在的位置。

判定「像摄像头」（两条独立线索，best-effort）：
  SSID 形如 HDWIFICAM / IPCAM / wifi_cam / IPC（廉价摄像头配网默认名）
  BSSID 的 OUI 命中离线摄像头厂商表（改不了 MAC 前缀，但随机化会隐藏）

选项
  --ssid <名称|BSSID>             只跟踪一个网络（名称子串或 BSSID 完全一致）
  --interval <秒>                 读数间隔（默认 2，范围 0.5-60）
  --once                          只读一次就退出（脚本友好）
  --all                           列出全部附近网络，而不只列像摄像头的
  --json                          以 JSON 输出（每次读数一行，NDJSON）
  -v, --verbose                   输出判定依据

平台与限制
  macOS   system_profiler：只有 SSID 与 dBm，拿不到 BSSID；未开定位权限
          时 SSID 被系统隐藏为 <redacted>（系统设置 → 隐私与安全性 →
          定位服务 → 给终端打开定位权限）
  Linux   nmcli（NetworkManager）：SSID / BSSID / 信号齐全
  Windows netsh wlan show networks：BSSID 用连字符分隔
  只能看到「在供流/广播」的网络摄像头；录到 SD 卡、不开 Wi-Fi 的设备
  无法用这种方式找到。

示例:
  $ pwncamera locate
  $ pwncamera locate --ssid HDWIFICAM
  $ pwncamera locate --interval 1 --all
  $ pwncamera locate --once --json
  $ pwncamera locate --json > walk.jsonl`

const auditUsage = `用法: pwncamera audit <目标> [选项]
  pwncamera audit --offline --vendor <厂商> [--model <型号>] [--firmware <版本>]

目标与模式
  <目标>                           待评估设备 IP 或主机名（离线模式可省略）
  --offline                        纯离线被动 CVE 指纹匹配，不发起任何网络请求
  --json                           以结构化 JSON 输出完整安全态势报告

画像补充（离线评估或手动覆盖）
  --vendor <厂商>                  厂商名称（如 Hikvision / Dahua / Axis / TP-Link）
  --model <型号>                   设备型号（如 DS-2CD2042WD / Tapo C200）
  --firmware <版本>                固件版本（如 V5.4.5 / 1.1.15）
  --banner <横幅>                  RTSP/HTTP 横幅线索

只读探测选项
  -oP, --onvif-port <端口>         指定 ONVIF 端口
  -ou, --onvif-username <用户>     ONVIF 用户名
  -op, --onvif-password <口令>     ONVIF 口令
  -P, --rtsp-port <端口>           指定 RTSP 端口
  --http-ports <端口列表>          自定义 HTTP/HTTPS 检查端口（逗号分隔）
  --timeout <秒>                   单次只读探测超时（默认 3，上限 30）
  --no-cache                       不读取本地缓存
  -v, --verbose                    输出详细判定依据

说明:
  所有检查均为非破坏性、只读分析，不执行任何漏洞利用代码。
  覆盖四类风险：未认证暴露面（匿名 ONVIF/RTSP/MJPEG/网关 API）、弱认证与明文口令、
  传输安全（明文 Basic/弱 TLS/过期或自签名证书）、已知高危 CVE 固件版本被动匹配。

示例:
  $ pwncamera audit 192.168.1.10
  $ pwncamera audit 192.168.1.10 --json
  $ pwncamera audit --offline --vendor Hikvision --model DS-2CD2042WD --firmware V5.4.5
  $ pwncamera scan 192.168.1.10 --audit`

const diffUsage = `用法: pwncamera diff <基线.json> <复测.json> [选项]

对比两份 JSON 评估产物，输出整改效果：
  audit --json   → 已修复 / 仍存在 / 新增风险
  hunt --json    → 已收敛 / 持续暴露 / 新增暴露服务

选项
  --json                           以 JSON 输出对比结果
  --fail-on-regression             存在新增风险或新增暴露服务时返回非零退出码

示例:
  $ pwncamera diff baseline-audit.json retest-audit.json
  $ pwncamera diff before-hunt.json after-hunt.json --json
  $ pwncamera diff baseline.json current.json --fail-on-regression`

const crackUsage = `用法: pwncamera crack <digest|wsse|wordlist> [选项]

离线破解与目标字典生成。digest / wsse 模式是纯本地计算：
拿到一次 401 挑战或抓到的 WS-Security 头之后，全部哈希输入
（realm/nonce/created）都已在手里，本机按字典重放即可，
不向设备发任何数据包，因此不会触发账号锁定，字典规模也不受在线速率限制。

模式
  digest                           离线破解 RTSP Digest / Basic 挑战
  wsse                             离线破解 ONVIF WS-Security PasswordDigest
  wordlist                         生成目标相关字典（知识库 + 厂商档案 + 目标推导）

digest 挑战来源（三选一，可组合）
  --challenge <头>                 WWW-Authenticate 挑战头原文
  --authorization <头>             抓到的完整 Authorization 头
                                   （自动拆出 response/uri/nc/cnonce）
  --url <rtsp://...>               现场向目标抓取一次 401 挑战
  <response>                       位置参数直接给目标摘要

digest 摘要输入
  --method <方法>                  参与哈希的请求方法（默认 DESCRIBE）
  --uri <path>                     参与哈希的请求 URI（默认取挑战里的 uri）
  --response <摘要>                目标 response 摘要（十六进制或 Basic token）
  --nc <计数器>                    qop=auth 的 nc（挑战缺省时显式给出）
  --cnonce <随机数>                qop=auth 的 cnonce（挑战缺省时显式给出）

wsse 摘要输入
  --nonce <base64>                 抓到的 Base64 Nonce（参与哈希前先解码）
  --created <时间戳>               WS-Security Created，如 2026-01-02T03:04:05Z
  --digest <base64>                抓到的 Base64 PasswordDigest
  --username <user>                已知用户名（仅展示；摘要与用户名无关）

字典
  --passwords <值或文件>           口令候选；指向文件时逐行读取
  --usernames <值或文件>           用户名候选；指向文件时逐行读取

wordlist 模式
  --target <host>                  目标主机名，用于推导候选
  --banner <文本>                  RTSP Server 横幅，用于反推厂商
  --probe                          探测目标横幅以自动识别厂商
  --vendor <厂商>                  手工指定厂商，跳过识别
  --kind <passwords|usernames>     输出哪一类（默认 passwords）
  --out <文件>                     写入文件（按仅属主可读 0600 落盘）
  --limit <N>                      最多输出条数（0 表示不限）
  --json                           以 JSON 输出
  --timeout <sec>                  抓取挑战 / 横幅的超时（默认 5）

示例:
  $ pwncamera crack digest --url rtsp://192.168.1.10:554/stream1 --passwords list.txt
  $ pwncamera crack digest --challenge 'Digest realm="IP Camera", nonce="abc", qop="auth"' --authorization 'Digest ...' --passwords admin
  $ pwncamera crack wsse --nonce Tnl7WlQ0b1pUaw== --created 2026-01-02T03:04:05Z --digest 3Vv1... --passwords list.txt
  $ pwncamera crack wordlist --target cam-301 --vendor Hikvision --out cam301.txt`

const scopeUsage = `用法: pwncamera scope <动作> [参数]

管理授权边界（目标白名单）与 JSONL 审计日志，确保命令与 MCP 调用都不会
误触未授权目标，并为交付留下评估留痕。

动作
  show                             查看生效边界、来源与审计日志路径
  set <规则[,规则...]> [--note]    保存边界到 ~/.pwncamera/scope.yaml
  check <目标|CIDR>                预检目标是否在允许范围内
  clear                            清空本地边界配置（需确认）
  log [--limit <N>] [--file <路径>] 查看最近审计记录

规则
  IP / CIDR / 主机名 / 通配符后缀（*.lab.local）；! 前缀表示排除
  多个条目用逗号或分号分隔，排除规则始终优先

全局开关（任意子命令可用）
  --scope <规则>                   本次运行临时覆盖授权边界
  --audit-log <文件|auto>          本次运行开启审计日志（auto → ~/.pwncamera/audit.jsonl）

示例:
  $ pwncamera scope set 192.168.1.0/24,!192.168.1.1 --note "一楼监控评估"
  $ pwncamera scope show
  $ pwncamera scope check 192.168.1.10
  $ pwncamera scope log --limit 20
  $ pwncamera scan 192.168.1.10 --scope 192.168.1.0/24 --audit-log auto`

const feedsUsage = `用法: pwncamera feeds [动作] [数据源] [选项]
  pwncamera feeds <sg|hk|fi|uk|osm> [选项]

只读访问全球 5 个公开开放数据摄像头与监控点位数据源（无需扫描私网）：
  sg   Singapore          LTA / Data.gov.sg             JSON + JPEG snapshot
  hk   Hong Kong          Transport Dept / DATA.GOV.HK  XML / CSV + JPEG snapshot
  fi   Finland            Fintraffic Digitraffic        REST JSON + snapshot
  uk   UK (London)        TfL JamCams                   JSON + JPEG / MP4
  osm  Global (Metadata)  OpenStreetMap Overpass        Overpass JSON / GeoJSON

动作
  sources                          列出全部 5 个内置公开数据源与端点（默认）
  list <provider>                  拉取并过滤指定数据源的摄像头/点位列表
  show <provider> <camera-id>      查看单台摄像头的完整元数据与媒体地址
  grab <provider> <camera-id>      下载单帧快照到 ~/.pwncamera/snapshots/
  tui [provider]                   启动交互式终端 TUI 浏览器

选项
  -q, --query <关键词>             按 ID / 名称 / 道路 / 区域 / 标签过滤
  --limit <N>                      最多展示条数（表格默认 50；0 表示不限）
  --available-only                 仅保留在线/可用摄像头
  --has-video                      仅保留带视频流（如 TfL MP4）的摄像头
  --api-key <key>                  可选 API Key（sg: x-api-key；uk: app_key）
  --format <auto|xml|csv>          香港运输署清单格式（默认 auto，XML 失败自动回退 CSV）
  --bbox <s,w,n,e>                 OSM Overpass 地理边界框（默认伦敦市中心小范围）
  --lat <纬> --lon <经>            OSM Overpass 按中心点 + 半径查询
  --radius <米>                    OSM Overpass 半径（默认 1000，上限 25000）
  --direct                         香港源 grab 直接按 Key 拼 https://tdcctv.data.one.gov.hk/<KEY>.JPG
  --endpoint <url>                 自定义端点 URL（镜像或测试用）
  --timeout <秒>                   HTTP 超时（默认 20，范围 1-120）
  --json                           以结构化 JSON 输出
  --geojson                        以 RFC 7946 GeoJSON FeatureCollection 输出
  --out <文件|auto>                grab 指定图片路径；list/show 指定导出文件路径
  -v, --verbose                    输出详细请求依据

示例:
  $ pwncamera feeds
  $ pwncamera feeds list sg --limit 20
  $ pwncamera feeds hk --format csv --query Central
  $ pwncamera feeds fi --query Helsinki --geojson --out helsinki.geojson
  $ pwncamera feeds uk --has-video --limit 15
  $ pwncamera feeds osm --bbox 51.500,-0.145,51.520,-0.115 --geojson
  $ pwncamera feeds grab hk BC101F --direct --out auto
  $ pwncamera feeds tui uk`

const tuiUsage = `用法: pwncamera tui [sg|hk|fi|uk|osm] [选项]

启动全屏交互式终端界面（TUI），在终端内直接切换 5 个公开摄像头数据源
（新加坡 LTA / 香港运输署 / 芬兰 Digitraffic / 伦敦 TfL JamCams / OSM Overpass），
支持关键词搜索、OSM 边界框与城市预设切换、纯 Go 终端内联快照预览、快照保存与
JSON/GeoJSON 导出。

选项
  --query, -q <关键词>             启动后默认套用的过滤词
  --bbox <s,w,n,e>                 OSM Overpass 初始地理边界框
  --api-key <key>                  可选 API Key
  --timeout <秒>                   HTTP 超时（默认 20）

快捷键
  1..5 / Tab / Shift+Tab           切换数据源（SG / HK / FI / UK / OSM）
  ↑ ↓ / j k / PgUp PgDn            移动光标
  /                                输入搜索关键词（c / Esc 清空）
  r                                刷新当前数据源
  p                                在终端内联渲染当前摄像头快照预览
  g                                保存当前摄像头快照到 ~/.pwncamera/snapshots/
  e                                导出当前列表为 JSON / GeoJSON
  b / n                            编辑 OSM 边界框 / 循环切换城市预设
  Enter / i                        窄屏下切换详情视图
  ? / q                            帮助面板 / 退出

示例:
  $ pwncamera tui
  $ pwncamera tui sg
  $ pwncamera tui osm --bbox 1.275,103.840,1.298,103.868`

const webUsage = `用法: pwncamera web [数据源|all] [选项]

用 Gin 起一个本地 Web 看板，在浏览器里实时浏览公开交通/气象摄像头
（新加坡 LTA / 香港运输署 / 芬兰 Digitraffic / 伦敦 TfL JamCams / OSM Overpass）。
页面每个刷新周期重新拉取清单、重新代理快照，相当于把 ` + "`pwncamera feeds`" + ` 的表搬进浏览器。

数据源
  all（默认）                      同时展示 5 个公开数据源
  sg | hk | fi | uk | osm          只看一个数据源

选项
  --addr <主机:端口>               监听地址（默认 127.0.0.1:8080，只监听本机）
  --refresh <秒>                   浏览器刷新间隔（默认 5，范围 1-300）
  -q, --query <关键词>             按 ID / 名称 / 道路 / 区域 / 标签过滤
  --limit <N>                      每个数据源最多展示条数（默认 60；0 表示不限）
  --available-only                 仅保留在线/可用摄像头
  --has-video                      仅保留带视频流（如 TfL MP4）的摄像头
  --api-key <key>                  可选 API Key（sg: x-api-key；uk: app_key）
  --format <auto|xml|csv>          香港运输署清单格式（默认 auto）
  --bbox <s,w,n,e>                 OSM Overpass 地理边界框
  --lat <纬> --lon <经>            OSM Overpass 按中心点 + 半径查询
  --radius <米>                    OSM Overpass 半径（默认 1000，上限 25000）
  --endpoint <url>                 自定义端点 URL（镜像或测试用）
  --timeout <秒>                   HTTP 超时（默认 20，范围 1-120）
  -v, --verbose                    输出详细请求依据

端点
  GET /                            单页看板（内联样式/脚本，无外部 CDN）
  GET /api/sources                 数据源目录
  GET /api/cameras?provider=sg&q=  实时清单（浏览器每 --refresh 秒轮询）
  GET /api/snapshot/:provider/:id  快照代理（只按数据源 + ID 取，非任意 URL）
  GET /healthz                     存活探针

说明
  - 默认只监听 127.0.0.1；改成 0.0.0.0 会把看板暴露给局域网，启动时会告警；
  - 快照 URL 由服务端从已注册数据源查得，页面不传任意地址，避免被当成开放代理；
  - 快照与清单都带短 TTL 缓存，多个标签页同时开着只回源一次；
  - 慢数据源（典型是 OSM Overpass）超过软截止时间会先返回 pending，
    后台继续拉取，下一个刷新周期自动补齐，不拖住其他数据源。

示例:
  $ pwncamera web
  $ pwncamera web sg
  $ pwncamera web all --addr 0.0.0.0:8080 --refresh 3
  $ pwncamera web uk --has-video --query Westminster`

const helpUsage = `用法: pwncamera help [command]

参数
  [命令]                           命令名；省略时显示分组总览

可用命令:
  scan / audit / hunt / locate / discover / feeds / tui / web / onvif / rtsp /
  crack / diff / scope / vendors / cache / update / man / mcp

示例:
  $ pwncamera help
  $ pwncamera help feeds`
