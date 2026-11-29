# install — 安装、升级与平台说明

`pwncamera` 是单个静态二进制，支持 Windows / macOS / Linux / FreeBSD / Termux。

## go install

```bash
go install github.com/ctkqiang/pwncamera@latest
pwncamera help
```

两条路径都能装出 `pwncamera`：

| 命令 | 说明 |
| --- | --- |
| `go install github.com/ctkqiang/pwncamera@latest` | 仓库根入口 |
| `go install github.com/ctkqiang/pwncamera/cmd/pwncamera@latest` | 命令目录入口 |
| `go install ./cmd/pwncamera` | 源码目录内安装 |

装好后二进制位于 `$(go env GOPATH)/bin`，确认该目录在 `PATH` 中。

## 预编译包

Releases 页面按 `<os>_<arch>` 提供 `tar.gz`（Windows 为 `zip`），
同时附带 `pwncamera_<版本>_checksums.txt`。解压后把可执行文件放进 `PATH`。

| 平台 | 资产名 |
| --- | --- |
| macOS arm64 | `pwncamera_<版本>_darwin_arm64.tar.gz` |
| macOS amd64 | `pwncamera_<版本>_darwin_amd64.tar.gz` |
| Linux amd64 | `pwncamera_<版本>_linux_amd64.tar.gz` |
| Linux arm64 | `pwncamera_<版本>_linux_arm64.tar.gz` |
| Windows | `pwncamera_<版本>_windows_amd64.zip` |
| Termux | `pwncamera_<版本>_android_arm64.tar.gz` |
| FreeBSD | `pwncamera_<版本>_freebsd_amd64.tar.gz` |

## Termux

```bash
pkg update && pkg install golang
go install github.com/ctkqiang/pwncamera@latest

pkg install ffmpeg          # 可选：录像/抓拍/预览
pwncamera version
pwncamera discover wlan0
```

要点：

- 默认镜像没有 `ping`，可达性检查会自动跳过（不会报错，也不影响探测）。
  想恢复 ICMP 检查：`pkg install iputils`。
- 录像与抓拍默认写 `~/.pwncamera/{recordings,snapshots}`。想落到共享存储：
  `termux-setup-storage` 后 `export PWNCAMERA_HOME=~/storage/shared/pwncamera`。
- 32 位 Android（`android/arm`）需要 cgo 外部链接，不在发布矩阵内；
  Termux 主流设备均为 `aarch64`。

## 从源码

```bash
git clone https://github.com/ctkqiang/PwnCamera
cd PwnCamera
make build          # build/pwncamera
make install        # 安装到 GOPATH/bin
make termux         # 交叉编译 Termux 产物
make cross-build    # 9 个目标
```

## 升级

```bash
pwncamera update --check    # 只查新版本
pwncamera update            # 下载 → 校验 sha256 → 原子替换
```

替换策略：

- Unix：写入同目录临时文件后 `rename` 覆盖，原子生效。
- Windows：运行中的 exe 无法覆盖，会写出 `pwncamera.exe.new`，
  关闭程序后改名替换即可。

也可继续用 `go install ...@latest` 升级。

## 外部依赖

仅拉流相关动作需要，缺失时会明确报错并给出安装方式：

| 工具 | 用途 |
| --- | --- |
| `ffmpeg` | 录像、抓拍 |
| `ffplay` | `rtsp play` / `--legacy` 预览 |
| `ffprobe` | RTSP 兼容性兜底探测 |

## 颜色与日志

- `NO_COLOR=1` 关闭颜色（banner 仍会在交互终端显示为纯文本）。
- `FORCE_COLOR=1` / `CLICOLOR_FORCE=1` 强制上色，便于 `| less -R` 或截屏。
- 输出被重定向到文件/管道时不打 banner、不带转义序列。
- `COLUMNS=<列数>` 强制排版宽度；窄屏自动切单列，宽屏才展开双列。
- `PWNCAMERA_VERBOSE=1` 等价于在每个子命令上加 `-v`。
