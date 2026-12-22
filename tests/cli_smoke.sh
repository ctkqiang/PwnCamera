#!/bin/bash
# CLI 冒烟测试：覆盖参数校验、帮助分派、版本与缓存子命令的端到端行为。
# 用法：./tests/cli_smoke.sh [二进制路径]
# 默认用 build/pwncamera；在 CI 或本地 `make build` 后运行。

set +e

BIN="${1:-./build/pwncamera}"
export PWNCAMERA_HOME="${PWNCAMERA_HOME:-$(mktemp -d)/pwncamera-home}"
export NO_COLOR=1

if [ ! -x "$BIN" ]; then
  echo "找不到可执行文件：$BIN（先 make build）"
  exit 1
fi

failures=0

check() {
  local name="$1"
  local expected="$2"
  shift 2

  local output
  output="$("$@" 2>&1)"

  if printf '%s' "$output" | grep -Fq -e "$expected"; then
    printf '  \033[32m✓\033[0m %s\n' "$name"
  else
    failures=$((failures + 1))
    printf '  \033[31m✗\033[0m %s\n    期望包含: %s\n    实际输出: %s\n' "$name" "$expected" "$output"
  fi
}

echo "二进制: $BIN"

echo "帮助与版本"
check "bare 运行输出用法" "用法" "$BIN"
check "help 输出分组" "侦察" "$BIN" help
check "help onvif 输出动作" "deface" "$BIN" help onvif
check "help install 输出安装说明" "go install" "$BIN" help install
check "version 输出平台" "平台" "$BIN" version
check "version --json 输出结构" '"version"' "$BIN" version --json
check "全局 --version 输出版本" "版本" "$BIN" --version
check "version 非法参数" "未知参数" "$BIN" version --bogus
check "update 帮助包含 --json" "--json" "$BIN" update --help
check "mcp 帮助包含客户端配置" "mcpServers" "$BIN" mcp --help
check "mcp 帮助包含工具列表" "discover_devices" "$BIN" mcp --help
check "man 列出手册页" "install" "$BIN" man
check "man scan 输出正文" "退出码" "$BIN" man scan

echo "参数校验"
check "scan 缺目标" "缺少目标" "$BIN" scan
check "非法目标" "IP 地址或主机名" "$BIN" scan "bad..host"
check "动作互斥" "不能同时使用" "$BIN" scan 192.168.1.10 --reset --move right,2
check "动作与 skip-onvif 冲突" "不能与 --skip-onvif" "$BIN" scan 192.168.1.10 --deface hi --skip-onvif
check "非法 PTZ 方向" "方向必须是" "$BIN" scan 192.168.1.10 --move sideways,2
check "record 与 snapshot 互斥" "不能同时使用" "$BIN" scan 192.168.1.10 --record auto --snapshot auto
check "非法协议" "tcp 或 udp" "$BIN" scan 192.168.1.10 --protocol sctp
check "scan 帮助包含 --gentle" "--gentle" "$BIN" scan --help
check "scan 非法速率" "速率格式" "$BIN" scan 192.168.1.10 --rate bad-rate
check "scan 负数熔断阈值" "不能为负数" "$BIN" scan 192.168.1.10 --lockout-limit -1
check "onvif 缺目标" "缺少目标" "$BIN" onvif info
check "onvif 未知动作" "未知的 ONVIF 动作" "$BIN" onvif bogus 127.0.0.1
check "rtsp probe 缺 url" "--url" "$BIN" rtsp probe 127.0.0.1
check "rtsp inspect 缺目标" "缺少目标" "$BIN" rtsp inspect
check "rtsp 帮助包含 inspect" "inspect" "$BIN" rtsp --help
check "rtsp 未知动作" "未知的 RTSP 动作" "$BIN" rtsp bogus 127.0.0.1
check "discover 帮助包含 --sweep" "--sweep" "$BIN" discover --help
check "discover 帮助包含 --mdns" "--mdns" "$BIN" discover --help
check "discover 帮助包含 --ssdp" "--ssdp" "$BIN" discover --help
check "discover 帮助包含 --all-protocols" "--all-protocols" "$BIN" discover --help
check "discover 单轮窗口校验" "至少 1 秒" "$BIN" discover --round 0
check "discover 时长校验" "不能为负" "$BIN" discover --duration -1
check "discover 扫描目标校验" "不是合法的" "$BIN" discover --sweep-only --sweep-target not-an-ip
check "hunt 帮助包含 --all-http" "--all-http" "$BIN" hunt --help
check "hunt 帮助包含 --no-proprietary" "--no-proprietary" "$BIN" hunt --help
check "hunt 帮助包含 --mdns" "--mdns" "$BIN" hunt --help
check "hunt 帮助包含 --json" "--json" "$BIN" hunt --help
check "hunt 链路不能全关" "至少保留一种" "$BIN" hunt --no-onvif --no-rtsp --no-http --no-proprietary --no-broadcast --no-miio --no-neighbor
check "hunt 端口规格校验" "端口规格无效" "$BIN" hunt --ports nope --target 127.0.0.1
check "hunt 线程校验" "1 到 128" "$BIN" hunt --threads 999
check "locate 帮助包含 --ssid" "--ssid" "$BIN" locate --help
check "locate 帮助包含平台限制" "system_profiler" "$BIN" locate --help
check "locate 非法间隔" "--interval 必须在" "$BIN" locate --interval 99
check "locate 负间隔" "--interval 必须在" "$BIN" locate --interval -1
check "locate 拒绝位置参数" "不接受位置参数" "$BIN" locate some-network
check "help locate 输出用法" "冷热表" "$BIN" help locate
check "man locate 输出手册" "峰值信号" "$BIN" man locate
check "feeds 默认列出公开数据源" "Data.gov.sg" "$BIN" feeds
check "feeds sources 输出 OSM" "Overpass" "$BIN" feeds sources
check "feeds 帮助包含 --geojson" "--geojson" "$BIN" feeds --help
check "feeds 未知数据源报错" "未知的 feeds" "$BIN" feeds nosuchsource
check "tui 帮助包含快捷键" "快捷键" "$BIN" tui --help
check "man feeds 输出手册" "Digitraffic" "$BIN" man feeds
check "man tui 输出手册" "半块字符画" "$BIN" man tui
check "web 帮助包含 --addr" "--addr" "$BIN" web --help
check "web 帮助包含 --refresh" "--refresh" "$BIN" web --help
check "web 非法刷新间隔" "--refresh 必须在" "$BIN" web --refresh 0
check "web 未知数据源报错" "未知的公开数据源" "$BIN" web nosuchsource
check "web 拒绝多余位置参数" "只接受一个可选数据源参数" "$BIN" web sg hk
check "help web 输出用法" "Gin" "$BIN" help web
check "man web 输出手册" "api/snapshot" "$BIN" man web
check "未知子命令" "未知函数" "$BIN" nosuch
check "help 未知主题" "没有" "$BIN" help nosuch

echo "离线凭据破解"
check "help crack 输出用法" "离线破解" "$BIN" help crack
check "crack 未知模式" "未知的 crack 模式" "$BIN" crack bogus
check "crack digest 缺挑战来源" "--challenge" "$BIN" crack digest --passwords admin
check "crack wsse 缺 Nonce" "--nonce" "$BIN" crack wsse --created 2026-01-02T03:04:05Z --digest ZGVhZA==
check "crack wsse 缺 Digest" "--digest" "$BIN" crack wsse --nonce bm9uY2U= --created 2026-01-02T03:04:05Z
check "crack 帮助包含三种模式" "wordlist" "$BIN" crack --help
check "man crack 输出手册" "离线凭据破解" "$BIN" man crack
check "crack wsse 离线命中" "命中口令" "$BIN" crack wsse \
  --nonce "$(printf 'nonce-16-bytes!!' | base64)" \
  --created 2026-01-02T03:04:05Z \
  --digest "$(printf 'nonce-16-bytes!!2026-01-02T03:04:05Zs3cr3t' | openssl sha1 -binary | base64)" \
  --passwords s3cr3t
check "scan 接受 IPv6 目标" "目标" "$BIN" scan "[::1]" --help

echo "数据与缓存"
check "vendors 关键词匹配" "Hikvision" "$BIN" vendors hik
check "vendors MAC-OUI 反推" "Axis" "$BIN" vendors --mac AC:CC:8E:11:22:33
check "vendors 非法 MAC 拒绝" "非法的 MAC" "$BIN" vendors --mac bad-mac
check "vendors 无匹配" "没有匹配" "$BIN" vendors zzzznotexist
check "cache path 输出目录" "cache" "$BIN" cache path
check "cache status 显示加密状态" "AES-256-GCM" "$BIN" cache status
check "cache lock 缺密钥提示" "PWNCAMERA_VAULT_KEY" "$BIN" cache lock
check "cache list 空缓存" "为空" "$BIN" cache list
check "cache show 不存在" "读取缓存失败" "$BIN" cache show 10.0.0.1
check "cache clear 空缓存" "没有缓存条目" "$BIN" cache clear
check "diff 帮助" "基线" "$BIN" diff --help
check "diff 缺参数报错" "用法" "$BIN" diff only-one.json
check "man diff 输出手册" "整改复测" "$BIN" man diff

echo "被动安全态势与 CVE 评估"
check "audit 帮助" "被动" "$BIN" audit --help
check "audit 离线缺画像参数报错" "至少需要提供" "$BIN" audit --offline
check "audit 离线 CVE 命中（文本）" "CVE-2021-36260" "$BIN" audit --offline --vendor Hikvision --model DS-2CD2042WD --firmware V5.4.3
check "audit 离线 CVE 命中（JSON）" '"risk_level"' "$BIN" audit --offline --vendor Hikvision --firmware V5.4.3 --json
check "audit 高版本不误报" "未检测到明显的配置缺陷" "$BIN" audit --offline --vendor Hikvision --firmware V5.7.15
check "scan 帮助包含 --audit" "--audit" "$BIN" scan --help
check "man audit 输出手册" "置信度约定" "$BIN" man audit

echo "授权边界与审计日志"
check "scope 帮助" "授权边界" "$BIN" scope --help
check "scope 默认未启用" "未启用" "$BIN" scope show
check "scope set 写入规则" "已保存授权边界" "$BIN" scope set "192.168.1.0/24,!192.168.1.1" --note "冒烟测试"
check "scope check 放行" "允许访问" "$BIN" scope check 192.168.1.20
check "scope check 拦截排除" "超出授权范围" "$BIN" scope check 192.168.1.1
check "scan 越界拦截并记审计" "超出授权范围" "$BIN" scan 10.0.0.99 --audit-log auto
check "scope log 读取审计记录" "越界拦截" "$BIN" scope log --limit 5
check "man scope 输出手册" "授权边界" "$BIN" man scope

echo
if [ "$failures" -eq 0 ]; then
  printf '\033[32m全部通过\033[0m\n'
  exit 0
fi

printf '\033[31m%d 项失败\033[0m\n' "$failures"
exit 1
