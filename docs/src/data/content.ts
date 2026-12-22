// 文档站的全部文案与结构化数据。
//
// 为什么把内容抽成数据：页面组件只负责渲染，改文案不必碰 .vue；
// 类型定义同时充当「内容契约」——漏字段会在 vue-tsc 阶段报错。

export interface NavItem {
  id: string
  label: string
}

export type TerminalKind = 'cmd' | 'info' | 'ok' | 'warn' | 'err' | 'dim' | 'plain'

export interface TerminalLine {
  kind: TerminalKind
  text: string
}

export interface Feature {
  icon: string
  title: string
  body: string
}

export interface InstallMethod {
  id: string
  label: string
  note: string
  code: string
  hint: string
}

export interface CommandRow {
  command: string
  desc: string
}

export interface CommandGroup {
  id: string
  title: string
  note: string
  rows: CommandRow[]
}

export interface InternalsCard {
  tag: string
  title: string
  body: string
  code?: string
  points?: string[]
}

export interface StatusRow {
  code: string
  meaning: string
  note: string
}

export interface PlatformRow {
  os: string
  targets: string
  note: string
}

export interface FaqItem {
  question: string
  answer: string
}

export interface PrefixRow {
  symbol: string
  label: string
  desc: string
}

export interface WidthRow {
  range: string
  behavior: string
}

export interface McpStep {
  title: string
  body: string
  code: string
  label: string
}

export interface McpToolRow {
  tool: string
  desc: string
  args: string
}

export const repoUrl = 'https://github.com/ctkqiang/PwnCamera'

export const navItems: NavItem[] = [
  { id: 'install', label: '安装' },
  { id: 'start', label: '快速开始' },
  { id: 'commands', label: '命令' },
  { id: 'web', label: 'Web 看板' },
  { id: 'mcp', label: 'MCP' },
  { id: 'internals', label: '原理' },
  { id: 'output', label: '输出' },
  { id: 'platforms', label: '平台' },
  { id: 'faq', label: '常见问题' },
]

export const hero = {
  eyebrow: 'ONVIF / RTSP · 摄像头安全评估',
  name: 'pwncamera',
  title: '把一台摄像头看透，只需要一条命令',
  lead: '发现设备（ONVIF / RTSP / HTTP / WebRTC）、验证凭据、枚举配置、提取流地址、通道枚举与拉流，全部收在一个命令行里。纯 Go 标准库实现，单文件二进制，macOS / Linux / Windows / FreeBSD / Termux 直接跑。',
  badges: ['ONVIF', 'RTSP', 'WS-Discovery', 'MCP', 'Go 1.22+', '9 个平台', 'GPLv3'],
  primaryCta: '立即安装',
  secondaryCta: '查看命令',
  meta: ['哪吒网络安全 出品', '当前版本 v0.1.0', '466 条厂商档案', '零运行时依赖', '仅限授权测试'],
}

export const heroTerminal: TerminalLine[] = [
  { kind: 'cmd', text: 'pwncamera scan 192.168.1.10 -v' },
  { kind: 'info', text: '[*]  1/10 目标解析                   192.168.1.10' },
  { kind: 'ok', text: '[+]  1/10 目标解析                   192.168.1.10  (43µs)' },
  { kind: 'info', text: '[*]  6/10 ONVIF 认证                 端口 × 账号 × 口令' },
  { kind: 'dim', text: '[.] 凭据来源：知识库弱口令表' },
  { kind: 'ok', text: '[+]  6/10 ONVIF 认证                 admin:admin @ 8080  (3ms)' },
  { kind: 'info', text: '[*]  7/10 ONVIF 枚举                 设备信息 · 账号 · 网络 · 流' },
  { kind: 'ok', text: '[+]  7/10 ONVIF 枚举                 Hipcam · 2 条流  (5ms)' },
  { kind: 'ok', text: '[+]  9/10 RTSP 凭据                  admin:admin @ /live  (1ms)' },
  { kind: 'ok', text: '[+] 10/10 通道与拉流                 流可用  (18µs)' },
  { kind: 'plain', text: '' },
  { kind: 'plain', text: '│ 结果' },
  { kind: 'plain', text: '  ONVIF : admin:admin @ 8080' },
  { kind: 'plain', text: '  RTSP  : rtsp://admin:admin@192.168.1.10:554/live' },
  { kind: 'plain', text: '  $ pwncamera rtsp record 192.168.1.10 --out auto' },
]

export const features: Feature[] = [
  {
    icon: '◎',
    title: '零运行时依赖',
    body: 'SOAP 信封、WS-Security、WS-Discovery、RTSP Digest 全部用标准库手写，厂商知识库编进二进制。只有录像、抓拍、预览才需要 ffmpeg 套件。',
  },
  {
    icon: '⌘',
    title: 'ONVIF 原生实现',
    body: 'UsernameToken + PasswordDigest 认证、GetCapabilities 服务地址协商、组播发现与 scopes 解析，不依赖任何第三方 SOAP 库。',
  },
  {
    icon: '≋',
    title: 'RTSP 语义判定',
    body: '用 DESCRIBE 而不是 OPTIONS：401 才是口令错，404 / 454 判定为「凭据有效、路径无效」，不会把路径问题误报成密码错误。',
  },
  {
    icon: '⌖',
    title: '多协议狩猎',
    body: 'hunt 按真实掩码展开网段，先做 ARP/邻居表存活发现，再叠加 WS-Discovery / mDNS / SSDP / miIO 与 TCP 指纹：ONVIF / RTSP / MJPEG / 抓拍 / WebRTC 信令，连米家摄像头、手机 IP Webcam、DroidCam 与 MediaMTX、go2rtc 网关都能认出来，每条结果都带证据。',
  },
  {
    icon: '☷',
    title: '466 条厂商档案',
    body: '内建厂商路径、横幅标记与出厂凭据。ONVIF 拿到的厂商名会自动收窄 RTSP 路径集合，组合数从数千降到几十。',
  },
  {
    icon: '⌁',
    title: '步骤化日志',
    body: '十个固定编号步骤，每步给出结果与耗时；-v 展开端口优先级、凭据来源、组合规模等判定依据。跳过的步骤也占位，编号不漂移。',
  },
  {
    icon: '▤',
    title: '全尺寸排版',
    body: '40 列竖屏到 200 列分屏都能读：窄屏改单列与堆叠表格，宽屏才展开双列。COLUMNS 可显式指定宽度。',
  },
  {
    icon: '≡',
    title: '缓存与复验',
    body: '成功凭据写到 ~/.pwncamera/cache/<host>.yaml，临时文件 + rename 原子落盘、权限 0600；使用前重新验证，失效自动回退完整字典。',
  },
  {
    icon: '↻',
    title: '自更新与校验',
    body: '按当前系统与架构匹配发布包，下载后校验 sha256 再原子替换；Windows 写 .new 由用户替换，避免覆盖运行中的程序。',
  },
  {
    icon: '▣',
    title: '浏览器实时看板',
    body: 'pwncamera web 用 Gin 起本地服务（默认 127.0.0.1:8080），把 feeds 的 5 个公开交通/气象摄像头源渲染成自动刷新的页面：每 5 秒重拉清单、重载快照，支持过滤、暂停与逐源报错；快照经本机代理、不接受任意 URL。',
  },
  {
    icon: '⧉',
    title: 'MCP 接入',
    body: 'pwncamera mcp 以 stdio MCP 服务端运行：19 个带 ToolAnnotations 的工具、只读 Resources 与 4 个预设工作流 Prompts（含整改复测对比与多模态抓拍回传），Claude Desktop / Cursor / 自建 agent 直接接入；危险动作必须 confirm=true。',
  },
]

export const installMethods: InstallMethod[] = [
  {
    id: 'go',
    label: 'go install（推荐）',
    note: '需要 Go 1.22 及以上。装好后二进制在 $(go env GOPATH)/bin，确认该目录在 PATH 里。',
    code: `go install github.com/ctkqiang/pwncamera@latest

pwncamera version
pwncamera help`,
    hint: '仓库根入口与 cmd/pwncamera 入口都能装出 pwncamera。',
  },
  {
    id: 'release',
    label: '预编译包',
    note: '在 Releases 页面按平台下载，解压后把可执行文件放进 PATH。每个版本附带 sha256 校验文件。',
    code: `# 以 Linux x86_64 为例
tar -xzf pwncamera_0.1.0_linux_amd64.tar.gz
install -m 755 pwncamera /usr/local/bin/pwncamera

pwncamera version`,
    hint: '资产命名：pwncamera_<版本>_<系统>_<架构>.tar.gz（Windows 为 .zip）。',
  },
  {
    id: 'termux',
    label: 'Termux / Android',
    note: 'Termux 里直接 go install；缺失 ping 时会自动跳过可达性检查，不影响探测。',
    code: `pkg update && pkg install golang
go install github.com/ctkqiang/pwncamera@latest

pkg install ffmpeg          # 需要录像/抓拍时
pwncamera discover wlan0`,
    hint: '也能下载 android_arm64 发布包，chmod +x 后放进 $PREFIX/bin。',
  },
  {
    id: 'source',
    label: '源码构建',
    note: '仓库自带 make 目标：构建、安装、交叉编译与 Termux 产物。',
    code: `git clone https://github.com/ctkqiang/PwnCamera
cd PwnCamera

make build          # build/pwncamera
make install        # 安装到 GOPATH/bin
make termux         # 交叉编译 Termux 产物
make cross-build    # 9 个目标`,
    hint: 'make help 等价于 pwncamera help，也能 make scan TARGET=... 直通子命令。',
  },
]

export const quickStart = [
  {
    title: '一次扫完网段里的摄像头',
    code: `pwncamera hunt en0`,
    desc: '按真实掩码展开网段，先用 ARP/邻居表确认哪些主机在线，再叠加 WS-Discovery、mDNS、SSDP、小米 miIO 与 TCP 协议指纹；手机摄像头可 --grab 存首帧、--play 实时预览；--report auto 还能生成内嵌截图的单文件 HTML 取证报告。',
  },
  {
    title: '只关心 ONVIF 设备',
    code: `pwncamera discover en0`,
    desc: '默认 15 秒：交互终端上原地转圈显示进度条与已发现数量；组播被 VPN / 防火墙 / Termux 限制时用 --sweep 走 TCP 扫描，不依赖组播也能发现设备。',
  },
  {
    title: '一次完整评估',
    code: `pwncamera scan 192.168.1.10`,
    desc: '默认流程：ONVIF 认证 → 设备枚举 → RTSP 端口 → 凭据爆破 → 通道枚举。全过程十个编号步骤。',
  },
  {
    title: '已知账号时直接读设备',
    code: `pwncamera onvif info 192.168.1.10 -ou admin -op admin`,
    desc: '跳过口令字典，直接读设备信息、账号、网络、配置档与流地址。',
  },
  {
    title: '找到流后录像',
    code: `pwncamera scan 192.168.1.10 --record auto`,
    desc: '自动命名落到 ~/.pwncamera/recordings；CTRL-C 会把 SIGINT 转发给 ffmpeg，保证 mp4 封装完整。',
  },
]

export const commandGroups: CommandGroup[] = [
  {
    id: 'hunt',
    title: 'hunt · 局域网狩猎',
    note: '多协议发现：ONVIF / RTSP / HTTP(S) / MJPEG / WebRTC / 手机 App',
    rows: [
      { command: 'hunt [iface|CIDR|all]', desc: '狩猎网段里的摄像头服务' },
      { command: '--target <CIDR|IP>', desc: '显式指定网段或单个 IP' },
      { command: '--ports <list>', desc: '只扫描这些端口（支持 1-1000 区间）' },
      { command: '--deep', desc: '并入 RTSP / ONVIF 知识库端口（更慢）' },
      { command: '--all-http', desc: '普通 HTTP 面板也列出来' },
      { command: '--no-onvif / --no-rtsp / --no-http', desc: '跳过对应协议确认' },
      { command: '--threads <N> / --timeout <sec>', desc: '并发与单次探测超时' },
      { command: '--wide', desc: '按网卡真实掩码扫描整个网段（上限 /16）' },
      { command: '--inventory', desc: '列出全部在线主机（MAC / 厂商 / 端口 / 服务）' },
      { command: '--grab / --grab-dir <目录>', desc: '抓取发现到的 MJPEG / 抓拍端点首帧' },
      { command: '--play', desc: '用 ffplay 打开第一条 HTTP 媒体流实时预览' },
      { command: '--report auto|<文件>', desc: '生成自包含 HTML 取证报告（内嵌截图、无外部依赖）' },
      { command: '--no-broadcast / --no-miio / --no-neighbor', desc: '关闭广播发现 / miIO / 邻居表存活发现' },
      { command: '--json', desc: '结构化输出（适合脚本）' },
    ],
  },
  {
    id: 'scan',
    title: 'scan · 完整评估',
    note: '认证 → 枚举 → 拉流一条龙，开关可单独关掉任一阶段',
    rows: [
      { command: 'scan <target>', desc: '完整评估（默认弱口令表）' },
      { command: '-oP, --onvif-port <port>', desc: '只测指定 ONVIF 端口' },
      { command: '-ou, --onvif-username <user>', desc: 'ONVIF 用户名或字典文件' },
      { command: '-op, --onvif-password <pass>', desc: 'ONVIF 口令或字典文件' },
      { command: '-P, --rtsp-port <port>', desc: '只测指定 RTSP 端口' },
      { command: '-u, -p', desc: 'RTSP 用户名 / 口令（字面值或字典）' },
      { command: '-cn, --connection-string <str>', desc: 'RTSP 连接串或字典文件' },
      { command: '--vendor <厂商>', desc: '手工指定厂商，跳过横幅识别' },
      { command: '--multi-channel', desc: '优先尝试通道路径' },
      { command: '--record / --snapshot [file]', desc: '录像 / 抓拍，auto 表示自动命名' },
      { command: '--threads <N> / --timeout <sec>', desc: '并发与流探测超时' },
      { command: '-v, --verbose', desc: '展开每一步的判定依据' },
      { command: '--skip-onvif / --skip-rtsp', desc: '跳过对应链路' },
      { command: '--no-cache / --fresh', desc: '不读写缓存 / 忽略旧缓存' },
      { command: '--protocol <tcp|udp>', desc: 'RTSP 传输协议（默认 tcp）' },
      { command: '--no-video', desc: '不拉流，只做认证与枚举' },
    ],
  },
  {
    id: 'onvif',
    title: 'onvif · 设备控制',
    note: '单独动作，不做完整扫描；支持缓存复用',
    rows: [
      { command: 'onvif info <target>', desc: '设备画像 + 账号 + 网络 + 流地址' },
      { command: 'onvif users / network', desc: '账号与网络配置' },
      { command: 'onvif profiles / streams', desc: '配置档与 RTSP 流地址' },
      { command: 'onvif snapshots / osd / logs', desc: '快照、OSD、系统日志' },
      { command: 'onvif ptz <target>', desc: '读取当前 PTZ 位置' },
      { command: 'onvif move <target> <dir,sec>', desc: 'PTZ 移动，如 right,2' },
      { command: 'onvif deface <target> [msg]', desc: 'OSD 覆盖画面并保存还原档案' },
      { command: 'onvif undeface <target>', desc: '从档案还原 OSD 文字' },
      { command: 'onvif reboot / reset <target>', desc: '重启 / 恢复出厂（需确认）' },
      { command: 'onvif shell <target>', desc: '交互式 ONVIF 会话' },
    ],
  },
  {
    id: 'rtsp',
    title: 'rtsp · 协议动作',
    note: '认证、通道与拉流',
    rows: [
      { command: 'rtsp banner <target>', desc: '读取 Server 横幅并反推厂商' },
      { command: 'rtsp probe --url <url>', desc: '探测一条显式 URL' },
      { command: 'rtsp inspect <target> --json', desc: '纯 Go 解析 SDP 轨道与隐藏音频轨' },
      { command: 'rtsp brute <target>', desc: '只做凭据爆破，输出可用组合' },
      { command: 'rtsp channels <target>', desc: '枚举 DVR / NVR 可用通道' },
      { command: 'rtsp record <target> --out auto', desc: '录像到 mp4' },
      { command: 'rtsp snapshot <target> --out auto', desc: '抓取单帧 JPEG' },
      { command: 'rtsp play <target>', desc: 'ffplay 实时预览' },
    ],
  },
  {
    id: 'crack',
    title: 'crack · 离线凭据破解',
    note: '不向设备发包：不触发账号锁定，字典规模不受 --rate 限制',
    rows: [
      { command: 'crack digest --url <rtsp://...>', desc: '现场抓 401 挑战并离线破解 Digest / Basic' },
      { command: 'crack digest --challenge / --authorization', desc: '抓包重放（自动拆出 response/uri/nc/cnonce）' },
      { command: 'crack wsse --nonce <b64> --created --digest', desc: '破解 ONVIF WS-Security PasswordDigest' },
      { command: 'crack wordlist --target <host>', desc: '生成目标字典：知识库 + 厂商档案 + 目标推导' },
      { command: '--passwords / --usernames <值或文件>', desc: '字典来源；指向文件时逐行读取' },
      { command: '--kind <passwords|usernames> / --limit / --out', desc: 'wordlist 输出控制（--out 按 0600 落盘）' },
    ],
  },
  {
    id: 'misc',
    title: '维护',
    note: '数据、手册与升级',
    rows: [
      { command: 'vendors [keyword]', desc: '列出内建厂商（466 家）' },
      { command: 'cache list|show|clear|path', desc: '管理本机缓存' },
      { command: 'scope show|set|check|clear|log', desc: '授权边界白名单与 JSONL 审计日志' },
      { command: 'man [page]', desc: '离线手册（scan/audit/hunt/diff/onvif/rtsp/crack/discover/cache/install/mcp/scope）' },
      { command: 'mcp', desc: '以 MCP 服务端运行，供 LLM 客户端接入' },
      { command: 'update [--check|--json]', desc: '检查并升级到最新版本（支持指定版本/强制重装）' },
      { command: 'version', desc: '版本、平台与数据目录' },
      { command: 'help [command]', desc: '总览或单命令用法' },
    ],
  },
  {
    id: 'feeds',
    title: 'feeds / tui · 公开摄像头数据源',
    note: '5 个公开交通/气象摄像头源与 OSM 监控点位注册表（SG / HK / FI / UK / OSM）',
    rows: [
      { command: 'feeds sources', desc: '列出 5 个内置公开数据源与端点' },
      { command: 'feeds list <sg|hk|fi|uk|osm>', desc: '拉取并过滤指定数据源的摄像头清单' },
      { command: 'feeds show <provider> <id>', desc: '查看单台摄像头元数据与媒体地址' },
      { command: 'feeds grab <provider> <id> --out auto', desc: '下载单帧快照到 ~/.pwncamera/snapshots/' },
      { command: 'feeds <provider> --json / --geojson', desc: '结构化输出 / RFC 7946 GeoJSON' },
      { command: 'tui [sg|hk|fi|uk|osm]', desc: '终端内交互式浏览器（内联快照预览、保存与导出）' },
    ],
  },
  {
    id: 'web',
    title: 'web · 本地实时看板（Gin）',
    note: '浏览器里实时浏览公开摄像头：默认 http://127.0.0.1:8080，每 5 秒刷新',
    rows: [
      { command: 'web [sg|hk|fi|uk|osm|all]', desc: '启动本地 Web 看板（默认只监听 127.0.0.1:8080）' },
      { command: '--addr <host:port>', desc: '监听地址；0.0.0.0:8080 暴露到局域网（启动告警），如 --addr 0.0.0.0:880' },
      { command: '--refresh <sec>', desc: '浏览器刷新间隔（默认 5，范围 1–300）' },
      { command: '-q, --query <关键词>', desc: '按 ID / 名称 / 道路 / 区域 / 标签过滤' },
      { command: '--limit <N>', desc: '每个数据源最多展示条数（默认 60，0 不限）' },
      { command: '--available-only / --has-video', desc: '仅可用摄像头 / 仅带视频流的摄像头' },
      { command: '--api-key / --format / --bbox / --lat / --lon / --radius / --endpoint / --timeout', desc: '与 feeds 同义' },
      { command: '-v, --verbose', desc: '输出详细请求依据（Gin 调试日志写 stderr）' },
    ],
  },
]

export interface WebEndpointRow {
  method: string
  path: string
  desc: string
}

export const webEndpoints: WebEndpointRow[] = [
  { method: 'GET', path: '/', desc: '单页看板：样式与脚本全部内联，不拉任何外部 CDN' },
  { method: 'GET', path: '/api/sources', desc: '数据源目录（ID / 地区 / 提供方 / 分类 / 端点）' },
  { method: 'GET', path: '/api/cameras?provider=all&q=&available=1&video=1&limit=', desc: '实时清单：每个数据源一块，含 error / warnings / elapsed_ms / pending' },
  { method: 'GET', path: '/api/snapshot/:provider/:id', desc: '快照代理：按「数据源 + 摄像头 ID」查表取图，不接受任意 URL' },
  { method: 'GET', path: '/healthz', desc: '存活探针：{"ok":true,"refresh_ms":5000}' },
]

export const webQuickStart = `pwncamera web                 # 全部数据源 → 打开 http://127.0.0.1:8080
pwncamera web sg              # 只看新加坡 LTA（监听 127.0.0.1:8080）
pwncamera web uk --has-video  # 伦敦 TfL 带 MP4 流的点位
pwncamera web all --addr 0.0.0.0:8080 --refresh 3   # 让局域网可访问（会告警）
pwncamera web sg --addr 0.0.0.0:880                 # 改用其它端口（如已放行的 880）`

export const webNotes: { title: string; body: string }[] = [
  {
    title: '默认只监听本机',
    body: '127.0.0.1:8080 已经够「开个浏览器看」。改成 0.0.0.0 时终端会告警——看板没有鉴权，暴露到局域网等于谁都能看；确需其他设备访问时用 --addr 0.0.0.0:8080（或已放行的端口，如 --addr 0.0.0.0:880）显式开启。',
  },
  {
    title: '不是开放代理',
    body: '快照端点只接受已注册数据源里真实存在的 provider + id，真实 URL 由服务端查表得到，页面无法指定任意地址，天然挡掉 SSRF。',
  },
  {
    title: '缓存只回源一次',
    body: '清单与快照都带短 TTL（刷新间隔的一半），多开几个标签页也只打一次上游。',
  },
  {
    title: '慢源不拖累整页',
    body: 'OSM Overpass 常见 10–25 秒：超过软截止时间（默认 min(刷新间隔, 5s)）的源先返回 pending，后台继续拉取，下一个刷新周期自动补齐。',
  },
  {
    title: '离线可用',
    body: '页面不引用任何外部脚本 / 字体 / CDN，断网时样式与交互照常，只是没有新快照。',
  },
]

export const mcpClientConfig = `{
  "mcpServers": {
    "pwncamera": {
      "command": "pwncamera",
      "args": ["mcp"]
    }
  }
}`

export const mcpSteps: McpStep[] = [
  {
    title: '启动服务端',
    body: 'pwncamera mcp 在 stdin/stdout 上讲 JSON-RPC 2.0，日志走 stderr；客户端只接受可执行文件路径时，用 make mcp 构建独立入口。日志默认记录每次请求与工具名，-v 追加报文原文与输出预览。',
    code: `pwncamera mcp --help    # 用法
pwncamera mcp           # stdio 服务端
pwncamera mcp -v        # 排查：逐条报文日志
make mcp && ./build/pwncamera-mcp`,
    label: 'shell',
  },
  {
    title: '写进客户端配置',
    body: 'Claude Desktop / Cursor 在 mcpServers 里加一项：command 指向 pwncamera，args 为 ["mcp"]。常见位置：macOS 的 ~/Library/Application Support/Claude/claude_desktop_config.json，Cursor 的 ~/.cursor/mcp.json。',
    code: mcpClientConfig,
    label: 'json',
  },
  {
    title: '在对话里直接说目标',
    body: '模型按工具描述选择动作，不用手写 JSON：先发现、再评估，然后取流地址 / 通道 / 抓拍。服务端在 initialize 里给出推荐流程 discover_devices → onvif_query → rtsp_channels → rtsp_snapshot。',
    code: `“看看局域网里有哪些摄像头”
“评估 192.168.1.10，ONVIF 试 admin/admin”
“列出 192.168.1.10 的 ONVIF 流地址”
“抓一张 192.168.1.10 的画面”（需要 ffmpeg）`,
    label: 'prompt',
  },
]

export const mcpTools: McpToolRow[] = [
  { tool: 'pwncamera_version', desc: '版本、来源、提交号与数据目录', args: '—' },
  { tool: 'pwncamera_help', desc: '命令总览、单命令用法或离线手册页', args: 'topic · man' },
  { tool: 'discover_devices', desc: '发现局域网 ONVIF 设备（支持 mDNS/SSDP 门控）', args: 'interface · sweep · sweep_only · sweep_target · duration · round · mdns · ssdp · allow_untrusted_discovery_text · no_cache' },
  { tool: 'audit_target', desc: '被动安全态势与已知 CVE 指纹匹配（支持离线与 --scope）', args: 'target（在线）· offline · vendor · model · firmware · banner · http_ports · json · confirm' },
  { tool: 'hunt_lan', desc: '局域网狩猎：ONVIF/RTSP/HTTP/MJPEG/WebRTC/miIO/手机 App', args: 'target*（CIDR/IP/网卡/all）· ports · deep · all_http · wide · inventory · json · mdns · ssdp · allow_untrusted_discovery_text · threads · timeout' },
  { tool: 'diff_reports', desc: '纯本地只读对比两份 audit / hunt JSON 报告', args: 'baseline_file + current_file 或 baseline_json + current_json · json' },
  { tool: 'scan_target', desc: '完整评估：ONVIF 认证 → 枚举 → RTSP → 通道', args: 'target* · onvif_username/password · username/password · rate · gentle · lockout_limit · threads · timeout · no_video · audit' },
  { tool: 'onvif_query', desc: 'ONVIF 只读单项枚举', args: 'target* · action*（info/users/network/profiles/streams/snapshots/osd/logs/ptz）· onvif_port · username · password · rate · gentle' },
  { tool: 'onvif_control', desc: 'ONVIF 控制，危险动作需确认', args: 'target* · action*（reboot/reset/move/deface/undeface）· confirm · direction · seconds · message · rate · gentle' },
  { tool: 'rtsp_banner', desc: '读 Server 横幅并反推厂商', args: 'target* · port' },
  { tool: 'rtsp_probe', desc: '探测一条完整 rtsp:// 或 rtsps:// URL', args: 'url*' },
  { tool: 'rtsp_inspect', desc: 'SDP 深度解析与隐藏音频轨检测（confirm=true，默认仅私网）', args: 'target 或 url* · confirm* · port · username · password · json' },
  { tool: 'rtsp_bruteforce', desc: '凭据 / 路径爆破，命中即停', args: 'target* · port · username · password · connection_string · rate · gentle · lockout_limit · threads · timeout' },
  { tool: 'rtsp_channels', desc: '枚举 DVR/NVR 通道，含假阳性防护', args: 'target* · port · username · password · multi_channel · rate · gentle' },
  { tool: 'rtsp_snapshot', desc: '抓取单帧 JPEG（需要 ffmpeg，支持多模态图片回传）', args: 'target* · port · username · password · out · include_image' },
  { tool: 'vendors_list', desc: '内建厂商知识库或 MAC/OUI 离线反推厂商', args: 'keyword · mac' },
  { tool: 'scope_status', desc: '查看授权边界、预检目标或查看最近审计日志', args: 'action（show/check/log）· target · limit' },
  { tool: 'cache_manage', desc: '查看 / 清理本机缓存与加密状态，clear 需确认', args: 'action*（list/show/status/clear/path）· target · confirm' },
  { tool: 'update_check', desc: '只读检查新版本，不下载', args: '—' },
]

// 不接客户端时，可以直接用管道验证 stdio 协议：stdin 关闭后服务端退出。
export const mcpProtocolExample = `printf '%s\\n' \\
  '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pwncamera_version","arguments":{}}}' \\
  | pwncamera mcp 2>/dev/null`

export const internalsCards: InternalsCard[] = [
  {
    tag: 'ONVIF',
    title: '认证链：先问时间，再问设备',
    body: '存活探测用 GetSystemDateAndTime——规范允许未认证访问，因此 200 / 401 / 400 都能证明「这是 ONVIF 设备」。认证校验用 GetDeviceInformation，是开销最小的需认证调用。连接后 GetCapabilities 协商 media / ptz / imaging 的真实地址。',
    code: `PasswordDigest = Base64(SHA1(nonce_raw || created || password))

# nonce 在报文头里是 Base64，参与哈希的却是原始字节
# created 形如 2026-11-29T10:02:12Z（UTC，秒级）`,
    points: ['禁用 HTTP 长连接：部分固件复用连接会挂死', '自签证书直接跳过校验，目标是认证测试而非可信信道'],
  },
  {
    tag: 'RTSP',
    title: 'DESCRIBE 的状态码语义',
    body: 'OPTIONS 在多数固件上不校验认证，无法区分口令对错；DESCRIBE 才会给出可靠的认证结论。404 / 454 被判为「凭据有效、路径无效」，于是继续换路径而不是判死。',
    code: `200            -> 凭据有效 · 路径有效 · 可播
401            -> 带 WWW-Authenticate 重发（Basic / Digest MD5）
403            -> 凭据通过但无权限：凭据有效、流不可播
404 / 454      -> 凭据有效、路径无效（继续换路径）
其它 / 连接失败 -> 连得上但不通`,
    points: ['仅实现 Digest MD5 + qop=auth：固件不实现 SHA-256 / auth-int', '只在「带凭据仍失败」时用 ffprobe 兜底，避免无谓进程开销'],
  },
  {
    tag: '狩猎',
    title: 'HTTP(S) 摄像头只能靠指纹',
    body: '手机端 IP 摄像头 App、ESP32 摄像头、WebRTC 网关都只是普通 HTTP 服务：没有发现协议，只能看面板标题 / Server、已知端点与应答形态。判定要求二次确认（内容类型、JPEG 魔数、JSON 结构），普通路由器面板默认不报。',
    code: `GET /video          -> multipart/x-mixed-replace    MJPEG
GET /shot.jpg       -> image/jpeg                    抓拍
GET /sensors.json   -> application/json              IP Webcam 遥测
GET /whep           -> 405 · Allow: POST             WHEP 信令
GET /api/streams    -> {"cam1": {...}}               go2rtc
GET /v3/paths/list  -> {"items":[{"name":"cam1"}]}   MediaMTX`,
    points: ['WebRTC 只覆盖 HTTP 信令面；纯 UDP 的 ICE / DTLS 端点扫不到', '默认 19 个端口；--deep 并入知识库端口，--all-http 展示普通面板', '摄像头 Web UI 要求登录时以「需认证面板」保留；0 命中会打印开放端口与排查方向'],
  },
  {
    tag: '通道',
    title: '通道枚举的假阳性防护',
    body: '部分固件忽略通道标识符，对任意通道号都回 200。盲目枚举会把同一路流列成十几个「通道」。枚举前先发哨兵通道验证：若哨兵也可播，说明设备忽略标识号，会提示确认后再继续。',
    code: `哨兵通道：1337 · 31337 · 65535

≥2 个哨兵可播  -> 警告：设备可能忽略通道号
≥2 个哨兵被拒  -> 确认支持通道枚举
其余           -> 无法确认，按当前方式继续`,
    points: ['从已验证路径提取 chID= / channel= / cam= / trackID= 模板', '枚举上界为初始通道 + 63，覆盖常见 4/8/16 路 DVR'],
  },
  {
    tag: '缓存',
    title: '原子落盘与复验',
    body: '成功凭据写到目标文件；写入走「临时文件 + rename」，rename 在同一文件系统内是原子的，因此不会读到半截 YAML。文件权限 0600、目录 0750——缓存里是设备口令。',
    code: `~/.pwncamera/
├── cache/<host>.yaml      原子写入 · 0600
├── recordings/            默认录像输出
├── snapshots/             默认抓拍输出
└── deface-<host>.json     OSD 还原档案

PWNCAMERA_HOME 可整体改位置（Termux 可指向共享存储）`,
    points: ['缓存命中前会重新验证，失效自动回退完整字典', '--fresh 忽略旧内容但写新结果；--no-cache 完全不碰磁盘'],
  },
]

export const rtspStatusRows: StatusRow[] = [
  { code: '200', meaning: '可播', note: '凭据与路径都正确' },
  { code: '401', meaning: '需要认证', note: '带 WWW-Authenticate 挑战重发一次' },
  { code: '403', meaning: '无权限', note: '凭据有效，该路径不可用' },
  { code: '404 / 454', meaning: '路径不存在', note: '凭据有效，换路径继续' },
  { code: '连接失败', meaning: '不通', note: '端口、网络或协议不匹配' },
]

export const prefixRows: PrefixRow[] = [
  { symbol: '[*]', label: '进行中', desc: '步骤开始、过程信息' },
  { symbol: '[+]', label: '成功', desc: '命中凭据、找到流、完成动作' },
  { symbol: '[!]', label: '警告', desc: '继续执行但有风险或降级' },
  { symbol: '[-]', label: '失败', desc: '该步骤明确失败' },
  { symbol: '[~]', label: '跳过', desc: '被参数或前置条件跳过' },
  { symbol: '[.]', label: '说明', desc: '仅 -v 模式：为什么这么做' },
  { symbol: '[>]', label: '调试', desc: '仅 -v 模式：单次尝试明细' },
]

export const widthRows: WidthRow[] = [
  { range: '小于 64 列', behavior: 'banner 收成一行；命令与用法改「标签一行、说明缩进换行」；表格改堆叠视图；步骤明细折行' },
  { range: '64 – 99 列', behavior: '双列命令与表格，长描述在列内悬挂折行' },
  { range: '100 列以上', behavior: '最宽松布局，banner 带完整右栏，分隔线封顶 76 列' },
  { range: '宽度未知（管道）', behavior: '不裁剪、不折行、不打 banner，保证落盘数据完整' },
]

export const platforms: PlatformRow[] = [
  { os: 'macOS', targets: 'darwin/amd64 · darwin/arm64', note: 'Apple Silicon 与 Intel 原生支持，ANSI 与窗口宽度自适应' },
  { os: 'Linux', targets: 'amd64 · arm64 · armv7', note: '含 WSL；发行版与容器均可用' },
  { os: 'Windows', targets: 'amd64 · arm64', note: '自动开启 VT 转义；升级时写 .new 由用户替换' },
  { os: 'Termux / Android', targets: 'android/arm64', note: '无 ping 时自动跳过可达性检查；ffmpeg 用 pkg 安装' },
  { os: 'FreeBSD', targets: 'freebsd/amd64', note: '纯 Go 静态构建' },
]

export const faqs: FaqItem[] = [
  {
    question: 'ONVIF 端口有响应，但认证一直失败？',
    answer:
      '端口响应只说明对端是 ONVIF 设备（GetSystemDateAndTime 允许匿名），不代表口令正确。先确认端口与账号：用 -oP 固定端口、-ou 单独给用户名，再逐步扩展。若设备要求 HTTPS，客户端会自动按 443/8443 判定协议。',
  },
  {
    question: 'RTSP 返回 404，是不是口令错了？',
    answer:
      '不是。本工具把 404 / 454 判为「凭据有效、路径无效」，会继续尝试同厂商的其他路径。只有 401 才是凭据不通过。想看判定过程加 -v。',
  },
  {
    question: 'discover 扫不到设备，或看起来像卡住？',
    answer:
      'discover 默认只跑 15 秒，交互终端上是一行原地转圈的 spinner + 进度条（轮次/已用/已发现），管道里降级为每 5 秒一行心跳，不会静默等待。扫不到通常是组播被拦：VPN 路由、企业防火墙、macOS 未授予「本地网络」权限、Termux 拿不到 MulticastLock。直接改用 pwncamera discover en0 --sweep：先 TCP 探活再用 SOAP 确认是否为 ONVIF 设备，不依赖组播；也可以 pwncamera scan <IP> 对已知地址评估。',
  },
  {
    question: 'Termux 上没有 ping / ffmpeg 怎么办？',
    answer:
      'ping 缺失时可达性检查自动跳过，不影响后续探测；想恢复 ICMP 检查装 iputils。ffmpeg 用 pkg install ffmpeg 安装，只在录像、抓拍、预览时需要。',
  },
  {
    question: '彩色输出在管道里丢了 / 想强制上色？',
    answer:
      '非 TTY 或 NO_COLOR=1 时自动去色，落盘内容保持纯文本。需要管道里保留颜色（例如 | less -R）用 FORCE_COLOR=1；排版宽度可用 COLUMNS=72 固定，方便截图与 CI 日志。',
  },
  {
    question: '怎么升级？需要重新 go install 吗？',
    answer:
      '不需要。go install 安装的用户可以继续 pwncamera update --via-go（等价 go install github.com/ctkqiang/pwncamera@latest），或用 pwncamera update 下载预编译发布包，校验 sha256 后原地替换（Windows 写 .new）。也可以 --check 只看、--json 给脚本、--version v0.2.0 指定版本。交互终端启动时每天最多检查一次，有新版本会提示一行；脚本/CI 不检查，PWNCAMERA_NO_UPDATE_CHECK=1 可关闭。',
  },
  {
    question: '升级会不会把工具弄坏？',
    answer:
      'update 先下载匹配平台的发布包，校验 sha256 通过后才替换；替换用同目录临时文件 + rename，是原子操作。Windows 无法覆盖运行中的 exe，会写出 pwncamera.exe.new 并提示手动改名。版本比较只取 major.minor.patch，go install 的伪版本与本地 dirty 构建都能正确判断。',
  },
  {
    question: '有移动端 App 吗？',
    answer:
      '有。仓库 mobile/ 是独立的 Fyne 移动应用模块（Bundle ID xin.ctkqiang.pwncamera），复用 CLI 的 ONVIF / RTSP / HTTP / mDNS / SSDP / miIO 发现逻辑，一键扫描当前 Wi-Fi 的 /24 网段；设备详情可复制地址、打开流、保存 HTTP 首帧。偏好设置支持跟随系统 / 浅色 / 深色主题，以及跟随系统 / English / 简体中文，并展示开发者信息。Android APK 用 make mobile-android 构建（需要 Android SDK + NDK + fyne CLI）；iOS 需要 Xcode 与有效证书。移动端只扫当前 /24，商场 /16 或跨 VLAN 请用桌面版 hunt --wide；AP 隔离与纯云端设备不可见，也不提供远程开启摄像头。'
  },
  {
    question: 'hunt 和 discover 有什么区别？',
    answer:
      'discover 只找 ONVIF 设备，默认依赖 WS-Discovery 组播（--sweep 才走 TCP 扫描）；hunt 先按网卡真实掩码展开候选主机，用 ARP/邻居表确认在线设备，再叠加 WS-Discovery / mDNS / SSDP / 小米 miIO 与 TCP 协议指纹。只想找 ONVIF 用 discover；想「网段里凡是像摄像头的都看一眼、连米家摄像头也不漏」用 hunt。hunt 默认只报像摄像头的服务，普通路由器面板要加 --all-http 才列出；--inventory 可列出全部在线设备。WebRTC 只覆盖 HTTP 信令面（WHEP / WHIP、MediaMTX / go2rtc API），纯 UDP 的 ICE / DTLS 端点无法通过主动扫描发现。',
  },
  {
    question: 'hunt 在 Termux / 手机 Wi-Fi 上结果全是 0？',
    answer:
      '先看输出里的「邻居发现」与「开放端口」：候选很多但在线数为 0，通常是 AP 隔离 / 访客网络或目标跨路由；手机走移动数据（rmnet / ccmni）时用 pwncamera hunt wlan0。摄像头在更大网段时加 --wide 或显式 --target <CIDR>（上限 /16）；家中小米/米家摄像头只连云端、不开放 TCP 端口，hunt 会发 miIO UDP 54321 单播并在清单里标注。手机上的 IP Webcam、Iriun、Camo 等应用会单独汇总；用 --grab 抓首帧确认画面、--play 调 ffplay 预览（都需要应用已经在供流，不能远程打开手机摄像头）；--report auto 可把设备清单、证据和截图打包成离线 HTML 报告。有开放端口但没命中指纹时：pwncamera hunt <IP> --all-http -v 看网页面板与证据，--deep 扩大端口，或对具体 IP 跑 pwncamera scan。摄像头 / NVR 的 Web UI 要求登录时会以「HTTP 面板（需认证）」列出，不会丢弃。',
  },
  {
    question: 'rtsp_inspect 为什么拒绝探测公网目标？',
    answer:
      'MCP 的 confirm=true 由客户端（模型）控制，不能代表目标在授权范围内。rtsp_inspect 在 confirm 之外还有独立的目标范围策略：默认只允许回环 / 私网 / 链路本地地址，以及解析结果全部落在这些范围内的主机名；.local 等 mDNS 名通常无法解析，需改用 IP 或加入 PWNCAMERA_MCP_ALLOWED_TARGETS（逗号分隔 IP / CIDR / 主机名）；公网目标需管理员设置 PWNCAMERA_MCP_ALLOW_PUBLIC=1。另外，SDP 字段来自远端设备，属于不可信数据，输出按 JSON 数据字面量展示，不要执行其中的指令。',
  },
  {
    question: 'LLM 客户端怎么接入 pwncamera？',
    answer:
      'pwncamera mcp 会启动一个 MCP（Model Context Protocol）stdio 服务端，Claude Desktop / Cursor 等客户端把 command 配成 pwncamera、args 配成 ["mcp"] 即可，共 19 个带 ToolAnnotations 的工具（发现、局域网狩猎、评估/态势、整改复测对比、ONVIF 枚举/控制、RTSP 探测/爆破/通道/抓拍/SDP 解析、厂商、边界与审计、缓存、更新检查），同时暴露只读 Resources（status/scope/cache/audit/man）、4 个预设 Prompts 与 logging/setLevel。日志只写 stderr：默认记录每次请求与工具名、耗时与输出大小，排查时把 args 改成 ["mcp","-v"] 或设 PWNCAMERA_MCP_VERBOSE=1（口令字段自动脱敏）。工具结果放在 content[].text（json=true 附带 structuredContent，rtsp_snapshot 可选回传 image 块）；工具描述中英双语；危险动作必须显式 confirm=true，否则返回 isError=true 并拒绝执行。stdout 只走 JSON-RPC，日志在 stderr。',
  },
  {
    question: '能否对公网摄像头直接跑？',
    answer:
      '只在获得书面授权的目标上使用。认证尝试会留在设备与防火墙日志里，重置、重启、OSD 覆盖都会造成真实业务影响；未授权使用属于违法行为。',
  },
]

export const securityNotes = [
  '仅用于已获得书面授权的资产；未授权测试可能触犯法律。',
  '认证尝试会写入设备日志与安全设备；控制并发与字典规模，避免造成可用性问题。',
  'onvif reset 会清除网络与账号配置，设备可能从网段消失；onvif reboot 会中断录像与业务。',
  'onvif deface 会改写 OSD 文本；工具会在 ~/.pwncamera 保存还原档案，但仍建议先确认 OSD 内容可恢复。',
  '缓存文件包含明文设备口令，共享主机上及时清理：pwncamera cache clear。',
]

export const footer = {
  // 版权年份写死而不是取 new Date()：静态站的年份应随发布更新，
  // 不该受访客本地时钟影响（时钟错乱的机器会显示成 1970 或别的年份）。
  year: 2027,
  copyright: '哪吒网络安全',
  tagline: '面向 ONVIF / RTSP 摄像头的授权安全评估工具',
  license: 'GPLv3',
  notice: '仅限已授权目标使用', 
  builtWith: '文档站使用 Vue 3 + TypeScript + Vite 构建，静态部署于 GitHub Pages。',
  columns: [
    {
      title: '文档',
      links: [
        { label: '安装', href: '#install' },
        { label: '快速开始', href: '#start' },
        { label: '命令参考', href: '#commands' },
        { label: 'Web 看板', href: '#web' },
        { label: 'MCP 接入', href: '#mcp' },
        { label: '内部机制', href: '#internals' },
      ],
    },
    {
      title: '项目',
      links: [
        { label: '源码仓库', href: repoUrl },
        { label: '版本发布', href: `${repoUrl}/releases` },
        { label: '问题反馈', href: `${repoUrl}/issues` },
        { label: '离线手册', href: '#output' },
      ],
    },
  ],
}
