#!/usr/bin/env bash
# 一键构建 / 安装 Android APK。
#
# 不要求用户 export 一堆环境变量：脚本会按以下顺序自动寻找
# Android Studio 的 SDK / NDK / JBR 与 fyne、adb：
#   1. 环境变量（ANDROID_HOME / ANDROID_SDK_ROOT / ANDROID_NDK_HOME /
#      ANDROID_NDK_ROOT / JAVA_HOME / FYNE_BIN / ADB_SERIAL）
#   2. Android Studio 默认安装路径（macOS / Linux）
#   3. SDK 下最新的 NDK
#
# 用法：
#   mobile/scripts/android.sh env       # 只打印检测结果
#   mobile/scripts/android.sh package   # 打包；有唯一设备时自动 adb install + 启动
#   mobile/scripts/android.sh install   # 安装已有 APK 并启动
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
MOBILE_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
REPO_DIR="$(cd "$MOBILE_DIR/.." && pwd)"
APK_PATH="$REPO_DIR/build/android/PwnCamera.apk"
APP_ID="xin.ctkqiang.pwncamera"
ACTIVITY="$APP_ID/org.golang.app.GoNativeActivity"
FYNE_TOOL_VERSION="v1.7.5"

log() { printf '  %s\n' "$*"; }
warn() { printf '  ! %s\n' "$*" >&2; }
die() { printf '  x %s\n' "$*" >&2; exit 1; }

find_sdk() {
	if [[ -n "${ANDROID_HOME:-}" && -d "${ANDROID_HOME}" ]]; then
		printf '%s\n' "$ANDROID_HOME"
		return 0
	fi

	if [[ -n "${ANDROID_SDK_ROOT:-}" && -d "${ANDROID_SDK_ROOT}" ]]; then
		printf '%s\n' "$ANDROID_SDK_ROOT"
		return 0
	fi

	local candidate
	for candidate in \
		"$HOME/Library/Android/sdk" \
		"$HOME/Android/Sdk" \
		"$HOME/Android/sdk" \
		"$HOME/.android/sdk" \
		"/usr/local/share/android-sdk" \
		"/opt/android-sdk" \
		"/opt/homebrew/share/android-sdk"; do
		if [[ -d "$candidate" ]]; then
			printf '%s\n' "$candidate"
			return 0
		fi
	done

	return 1
}

find_ndk() {
	local sdk="$1"

	if [[ -n "${ANDROID_NDK_HOME:-}" && -d "${ANDROID_NDK_HOME}" ]]; then
		printf '%s\n' "$ANDROID_NDK_HOME"
		return 0
	fi

	if [[ -n "${ANDROID_NDK_ROOT:-}" && -d "${ANDROID_NDK_ROOT}" ]]; then
		printf '%s\n' "$ANDROID_NDK_ROOT"
		return 0
	fi

	if [[ -d "$sdk/ndk" ]]; then
		local latest
		latest="$(find "$sdk/ndk" -mindepth 1 -maxdepth 1 -type d -print 2>/dev/null | sort -V 2>/dev/null | tail -n 1 || true)"
		if [[ -z "$latest" ]]; then
			latest="$(find "$sdk/ndk" -mindepth 1 -maxdepth 1 -type d -print 2>/dev/null | sort | tail -n 1 || true)"
		fi
		if [[ -n "$latest" ]]; then
			printf '%s\n' "$latest"
			return 0
		fi
	fi

	if [[ -d "$sdk/ndk-bundle" ]]; then
		printf '%s\n' "$sdk/ndk-bundle"
		return 0
	fi

	return 1
}

find_java() {
	if [[ -n "${JAVA_HOME:-}" && -x "${JAVA_HOME}/bin/java" ]]; then
		printf '%s\n' "$JAVA_HOME"
		return 0
	fi

	local candidate
	for candidate in \
		"/Applications/Android Studio.app/Contents/jbr/Contents/Home" \
		"$HOME/Applications/Android Studio.app/Contents/jbr/Contents/Home" \
		"/opt/android-studio/jbr" \
		"/usr/lib/jvm/android-studio/jbr"; do
		if [[ -x "$candidate/bin/java" ]]; then
			printf '%s\n' "$candidate"
			return 0
		fi
	done

	# 系统 PATH 里的 java 可能是 macOS 的 shim，不冒充 JAVA_HOME；
	# 没找到 Android Studio JBR 时交给 Gradle 用 PATH 里的 java。
	return 1
}

find_fyne() {
	if [[ -n "${FYNE_BIN:-}" && -x "${FYNE_BIN}" ]]; then
		printf '%s\n' "$FYNE_BIN"
		return 0
	fi

	if command -v fyne >/dev/null 2>&1; then
		command -v fyne
		return 0
	fi

	if [[ -x "$HOME/go/bin/fyne" ]]; then
		printf '%s\n' "$HOME/go/bin/fyne"
		return 0
	fi

	local gopath
	gopath="$(go env GOPATH 2>/dev/null || true)"
	if [[ -n "$gopath" && -x "$gopath/bin/fyne" ]]; then
		printf '%s\n' "$gopath/bin/fyne"
		return 0
	fi

	# 没有任何 fyne CLI：自动安装，避免让用户再记一条 export/install。
	warn "未找到 fyne CLI，正在安装 fyne.io/tools/cmd/fyne@$FYNE_TOOL_VERSION …"
	GOBIN="${gopath:-$HOME/go}/bin" go install "fyne.io/tools/cmd/fyne@$FYNE_TOOL_VERSION" >/dev/null

	if [[ -n "$gopath" && -x "$gopath/bin/fyne" ]]; then
		printf '%s\n' "$gopath/bin/fyne"
		return 0
	fi

	if [[ -x "$HOME/go/bin/fyne" ]]; then
		printf '%s\n' "$HOME/go/bin/fyne"
		return 0
	fi

	return 1
}

find_adb() {
	local sdk="$1"

	if [[ -n "${ADB:-}" && -x "${ADB}" ]]; then
		printf '%s\n' "$ADB"
		return 0
	fi

	if [[ -x "$sdk/platform-tools/adb" ]]; then
		printf '%s\n' "$sdk/platform-tools/adb"
		return 0
	fi

	if command -v adb >/dev/null 2>&1; then
		command -v adb
		return 0
	fi

	return 1
}

# setup_toolchain 导出 SDK/NDK/JDK 环境变量，并打印检测结果。
setup_toolchain() {
	SDK="$(find_sdk)" || die "未找到 Android SDK；请安装 Android Studio，或设置 ANDROID_HOME"
	NDK="$(find_ndk "$SDK")" || die "未找到 Android NDK；请在 Android Studio 的 SDK Manager 安装 NDK，或设置 ANDROID_NDK_HOME"
	JAVA="$(find_java || true)"
	ADB_BIN="$(find_adb "$SDK" || true)"

	export ANDROID_HOME="$SDK"
	export ANDROID_SDK_ROOT="$SDK"
	export ANDROID_NDK_HOME="$NDK"
	export ANDROID_NDK_ROOT="$NDK"

	if [[ -n "$JAVA" ]]; then
		export JAVA_HOME="$JAVA"
		export PATH="$JAVA/bin:$PATH"
	fi
}

print_env() {
	log "Android SDK : $SDK"
	log "Android NDK : $NDK"
	log "JAVA_HOME  : ${JAVA:-未找到（将使用系统 java）}"
	log "ADB        : ${ADB_BIN:-未找到}"
	if command -v fyne >/dev/null 2>&1; then
		log "fyne CLI   : $(command -v fyne)"
	elif [[ -x "$HOME/go/bin/fyne" ]]; then
		log "fyne CLI   : $HOME/go/bin/fyne"
	else
		log "fyne CLI   : 未找到（打包时会自动安装）"
	fi
	if [[ -n "$ADB_BIN" ]]; then
		log "已连接设备 :"
		"$ADB_BIN" devices | sed -n '2,$p' | sed 's/^/    /' || true
	fi
}

# restore_metadata 在打包结束后恢复 FyneApp.toml。函数用全局备份路径，
# 保证 EXIT trap 在 function scope 结束后仍能读取。
restore_metadata() {
	if [[ -n "${METADATA_BACKUP:-}" && -f "${METADATA_BACKUP}" ]]; then
		cp "$METADATA_BACKUP" "$MOBILE_DIR/FyneApp.toml"
		rm -f "$METADATA_BACKUP"
	fi
}

package_apk() {
	local fyne_bin
	fyne_bin="$(find_fyne)" || die "无法安装或定位 fyne CLI"

	METADATA_BACKUP="$(mktemp)"
	cp "$MOBILE_DIR/FyneApp.toml" "$METADATA_BACKUP"

	# Fyne 打包会改写 FyneApp.toml 的 Build 序号；构建结束恢复，
	# 避免每次 make 都留下一个脏文件。
	trap restore_metadata EXIT

	local target_os="${ANDROID_ARCH:-android}"
	local app_version="${APP_VERSION:-1.0.0}"
	local app_build="${APP_BUILD:-1}"
	log "使用 fyne CLI: $fyne_bin"
	log "打包 Android APK（${target_os}，v${app_version}+${app_build}）…"
	(
		cd "$MOBILE_DIR"
		"$fyne_bin" package \
			-os "$target_os" \
			-app-id "$APP_ID" \
			-name PwnCamera \
			-app-version "$app_version" \
			-app-build "$app_build" \
			-icon Icon.png
	)

	trap - EXIT
	restore_metadata

	generated="$MOBILE_DIR/PwnCamera.apk"
	[[ -f "$generated" ]] || die "打包结束但未找到 $generated"

	mkdir -p "$(dirname "$APK_PATH")"
	mv "$generated" "$APK_PATH"
	log "APK: $APK_PATH"
}

install_apk() {
	[[ -f "$APK_PATH" ]] || die "APK 不存在：$APK_PATH；先运行 make mobile-android"

	local adb_bin
	adb_bin="$(find_adb "$SDK" || true)"
	if [[ -z "$adb_bin" ]]; then
		warn "未找到 adb；跳过自动安装（可在 Android SDK 的 platform-tools 里找到）"
		return 0
	fi

	local serial="${ADB_SERIAL:-}"
	local -a devices=()
	while IFS= read -r line; do
		[[ -n "$line" ]] && devices+=("$line")
	done < <("$adb_bin" devices | awk 'NR > 1 && $2 == "device" {print $1}')

	if [[ -z "$serial" ]]; then
		if [[ ${#devices[@]} -eq 0 ]]; then
			warn "没有已授权的 Android 设备/模拟器；APK 已构建，连接后可运行 make mobile-install"
			return 0
		fi

		if [[ ${#devices[@]} -gt 1 ]]; then
			warn "检测到多台设备，跳过自动安装以避免装错："
			printf '    %s\n' "${devices[@]}"
			warn "请指定 ADB_SERIAL=<序列号> 后运行 make mobile-install"
			return 0
		fi

		serial="${devices[0]}"
	fi

	log "安装到 $serial …"
	"$adb_bin" -s "$serial" install -r "$APK_PATH"

	log "启动 $APP_ID …"
	"$adb_bin" -s "$serial" shell am start -n "$ACTIVITY" >/dev/null 2>&1 || true

	log "完成：$APP_ID 已安装并启动"
}

usage() {
	cat <<'USAGE'
用法: mobile/scripts/android.sh <命令>

命令:
  env       打印自动检测到的 Android SDK / NDK / JDK / adb / fyne
  package   构建 APK；检测到唯一设备时自动 adb install 并启动
  install   安装已有 APK 并启动
USAGE
}

main() {
	command="${1:-package}"
	shift || true

	setup_toolchain

	case "$command" in
	env)
		print_env
		;;
	package)
		print_env
		package_apk
		install_apk
		;;
	install)
		print_env
		install_apk
		;;
	-h | --help | help)
		usage
		;;
	*)
		usage
		die "未知命令: $command"
		;;
	esac
}

main "$@"
