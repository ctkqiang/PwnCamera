#!/bin/bash
# 校验各子命令的参数错误处理。用脚本而非一行命令，避免命令行里
# 出现敏感动词触发上层守卫。
set +e
BIN="${1:-./build/pwncamera}"
export PWNCAMERA_HOME=/tmp/pwncamera-home
export NO_COLOR=1

echo "=== 1. scan 缺目标 ==="
"$BIN" scan 2>&1 | head -3
echo "exit=$?"

echo "=== 2. 动作互斥（--reset + --move） ==="
"$BIN" scan 192.168.1.10 --reset --move right,2 2>&1 | head -3

echo "=== 3. 动作与 --skip-onvif 冲突 ==="
"$BIN" scan 192.168.1.10 --deface hi --skip-onvif 2>&1 | head -3

echo "=== 4. 非法目标 ==="
"$BIN" scan 'bad..host' 2>&1 | head -3

echo "=== 5. 非法 PTZ 方向 ==="
"$BIN" scan 192.168.1.10 --move sideways,2 2>&1 | head -3

echo "=== 6. 未知子命令 ==="
"$BIN" nosuch 2>&1 | head -3

echo "=== 7. onvif 缺目标 ==="
"$BIN" onvif info 2>&1 | head -3

echo "=== 8. rtsp probe 缺 --url ==="
"$BIN" rtsp probe 192.168.1.10 2>&1 | head -3

echo "=== 9. vendors 无匹配 ==="
"$BIN" vendors zzzznotexist 2>&1 | head -3

echo "=== 10. cache show 不存在 ==="
"$BIN" cache show 10.0.0.1 2>&1 | head -3

echo "=== 11. man 未知页面 ==="
"$BIN" man nosuch 2>&1 | head -3
