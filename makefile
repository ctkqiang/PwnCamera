.PHONY: all build rebuild install clean clean-all tidy format fmt-check check \
	test test-cover bench vet lint govulncheck run \
	help version env discover scan onvif rtsp vendors cache man update \
	termux install-termux cross-build release compile mcp \
	mobile mobile-build mobile-run mobile-test mobile-fmt mobile-fmt-check \
	mobile-vet mobile-check mobile-lint mobile-clean \
	mobile-android mobile-android-env mobile-install mobile-ios \
	check-all \
	docs docs-build docs-clean

# 裸跑 `make` 不再沉默地只 build，而是先看到所有可用命令。
.DEFAULT_GOAL := help

MAIN_PATH   := ./cmd/pwncamera
MCP_PATH    := ./cmd/mcp
BUILD_PATH  := build
APP_NAME    := pwncamera
MOBILE_PATH := mobile
FYNE        ?= fyne

# GO 可被外部覆盖（如 CI 里用 pinned 工具链：make test GO=go1.22.5）。
GO      ?= go
GOFLAGS ?=

VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X github.com/ctkqiang/pwncamera/internal/constants.BuildVersion=$(VERSION)

# 运行期变量：各子命令 target 从这里取值，避免文档与 Makefile 两套写法。
TARGET  ?=
ACTION  ?=
IFACE   ?=
PAGE    ?=
KEYWORD ?=
ARGS    ?=

RUN := $(GO) run $(MAIN_PATH)

C_RESET := \033[0m
C_CYAN  := \033[36m
C_GREEN := \033[32m
C_RED   := \033[31m
C_GRAY  := \033[90m

all: build

# ---------------------------------------------------------------- 构建

build:
	@set -e; \
	start=$$(date +%s); \
	mkdir -p $(BUILD_PATH); \
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BUILD_PATH)/$(APP_NAME) $(MAIN_PATH); \
	size=$$(wc -c < "$(BUILD_PATH)/$(APP_NAME)" | tr -d ' '); \
	elapsed=$$(( $$(date +%s) - start )); \
	printf "  $(C_GREEN)✓$(C_RESET) %s  $(C_GRAY)%s · %s bytes · %ds$(C_RESET)\n" "$(BUILD_PATH)/$(APP_NAME)" "$(VERSION)" "$$size" "$$elapsed"

# 改完代码想确认产物干净时用：先清缓存再构建，不背历史包袱。
rebuild: clean build

install:
	$(GO) install -trimpath -ldflags "$(LDFLAGS)" $(MAIN_PATH)
	@printf "  $(C_GREEN)✓$(C_RESET) installed %s ($(VERSION)) → $$($(GO) env GOPATH)/bin\n" "$(APP_NAME)"

# Termux / Android：GOOS=android 是 Termux 下 go build 的目标三元组。
# 只产 arm64：32 位 android/arm 需要 cgo 外部链接，与「零依赖静态二进制」
# 的目标冲突；Termux 主流设备均为 aarch64。
termux:
	@mkdir -p $(BUILD_PATH)
	@CGO_ENABLED=0 GOOS=android GOARCH=arm64 \
		$(GO) build -trimpath -ldflags "$(LDFLAGS)" \
			-o "$(BUILD_PATH)/$(APP_NAME)-termux-arm64" $(MAIN_PATH)
	@printf "  $(C_CYAN)▸$(C_RESET) %s\n" "$(BUILD_PATH)/$(APP_NAME)-termux-arm64"
	@printf "  $(C_GREEN)✓$(C_RESET) termux 构建完成：拷到 \$$PREFIX/bin/$(APP_NAME)\n"

install-termux: termux
	@cp "$(BUILD_PATH)/$(APP_NAME)-termux-arm64" "$$PREFIX/bin/$(APP_NAME)"; \
	chmod 755 "$$PREFIX/bin/$(APP_NAME)"; \
	printf "  $(C_GREEN)✓$(C_RESET) 已安装到 \$$PREFIX/bin/$(APP_NAME)\n"

clean:
	@rm -rf $(BUILD_PATH)
	@printf "  $(C_GREEN)✓$(C_RESET) build/ cleaned\n"

# 连 go test / cover 的残留产物一起清掉。
clean-all: clean
	@rm -f coverage.out coverage.html
	@$(GO) clean -testcache
	@printf "  $(C_GREEN)✓$(C_RESET) test 缓存与覆盖率产物已清理\n"

tidy:
	$(GO) mod tidy
	@printf "  $(C_GREEN)✓$(C_RESET) go mod tidy\n"

# ---------------------------------------------------------------- 质量检查

format:
	$(GO) fmt ./...
	@printf "  $(C_GREEN)✓$(C_RESET) go fmt ./...\n"

# 只读检查，不落盘：CI 与提交前用，列出未格式化文件并失败。
fmt-check:
	@files=$$(gofmt -l .); \
	if [ -n "$$files" ]; then \
		printf "  $(C_RED)✗$(C_RESET) 以下文件未 gofmt：\n$$files\n"; \
		exit 1; \
	fi; \
	printf "  $(C_GREEN)✓$(C_RESET) gofmt 通过\n"

# 一条命令跑完提交前全量检查：格式 → vet → 测试。
check: fmt-check vet test
	@printf "  $(C_GREEN)✓$(C_RESET) all checks passed\n"

test:
	$(GO) test -race -count=1 $(GOFLAGS) ./...

# 覆盖率报告落在 build/ 下，HTML 可直接用浏览器打开。
test-cover:
	@mkdir -p $(BUILD_PATH)
	@$(GO) test -race -count=1 -coverprofile=$(BUILD_PATH)/coverage.out ./...
	@$(GO) tool cover -func=$(BUILD_PATH)/coverage.out | tail -1
	@$(GO) tool cover -html=$(BUILD_PATH)/coverage.out -o $(BUILD_PATH)/coverage.html
	@printf "  $(C_GREEN)✓$(C_RESET) 打开 %s 查看热力图\n" "$(BUILD_PATH)/coverage.html"

bench:
	@$(GO) test -run '^$$' -bench . -benchmem ./...

vet:
	$(GO) vet ./...
	@printf "  $(C_GREEN)✓$(C_RESET) go vet ./...\n"

lint: check
	@printf "  $(C_GREEN)✓$(C_RESET) lint passed\n"

# 已知漏洞扫描：未安装时温柔提示而不是让整个流水线挂掉。
govulncheck:
	@if command -v govulncheck >/dev/null 2>&1; then \
		govulncheck ./...; \
	else \
		printf "  $(C_GRAY)跳过：govulncheck 未安装$(C_RESET)\n"; \
		printf "  $(C_GRAY)安装：go install golang.org/x/vuln/cmd/govulncheck@latest$(C_RESET)\n"; \
	fi

# ---------------------------------------------------------------- 交叉编译与发布

# 交叉编译矩阵：覆盖三大桌面平台、Termux(android) 与 BSD。
# 纯 Go + 标准库，CGO_ENABLED=0 全部可静态构建。
cross-build:
	@mkdir -p $(BUILD_PATH)
	@start=$$(date +%s); count=0; \
	for target in \
		darwin/amd64 darwin/arm64 \
		linux/amd64 linux/arm64 linux/arm \
		windows/amd64 windows/arm64 \
		android/arm64 \
		freebsd/amd64; do \
		os=$${target%/*}; arch=$${target#*/}; \
		out="$(BUILD_PATH)/$(APP_NAME)-$$os-$$arch"; \
		[ "$$os" = "windows" ] && out="$$out.exe"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
			$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o "$$out" $(MAIN_PATH) \
			|| { printf "  $(C_RED)✗$(C_RESET) 构建失败：%s\n" "$$target"; exit 1; }; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
			$(GO) build -trimpath -o /dev/null $(MCP_PATH) \
			|| { printf "  $(C_RED)✗$(C_RESET) mcp 构建失败：%s\n" "$$target"; exit 1; }; \
		count=$$((count + 1)); \
		printf "  $(C_CYAN)▸$(C_RESET) %s\n" "$$out"; \
	done; \
	elapsed=$$(( $$(date +%s) - start )); \
	printf "  $(C_GREEN)✓$(C_RESET) cross-build %d targets · %ds\n" "$$count" "$$elapsed"

# 发版前一键自检：全量检查 → 交叉编译 → MCP 二进制。
release: check
	@$(MAKE) cross-build
	@$(MAKE) mcp
	@printf "  $(C_GREEN)✓$(C_RESET) release %s 就绪，产物在 %s/\n" "$(VERSION)" "$(BUILD_PATH)"

compile:
	@mkdir -p $(BUILD_PATH)
	@$(GO) build -gcflags="-S" -ldflags "$(LDFLAGS)" -o /dev/null $(MAIN_PATH) 2>&1 \
		| grep -v '<autogenerated>' | sed -E 's/\([^)]*\.go:[0-9]+\)//g' > $(BUILD_PATH)/$(APP_NAME).s
	@lines=$$(wc -l < $(BUILD_PATH)/$(APP_NAME).s | tr -d ' '); \
	printf "  $(C_GREEN)✓$(C_RESET) %s  $(C_GRAY)%s lines$(C_RESET)\n" "$(BUILD_PATH)/$(APP_NAME).s" "$$lines"

# ---------------------------------------------------------------- 运行

# 不带参数时打印总览；`make help` 与 `pwncamera help` 输出一致。
help:
	@$(RUN) help

version:
	@$(RUN) version

# 一眼看当前工具链：排查「我这边能跑你那边不行」时先看这个。
env:
	@printf "  %-10s %s\n" "go"        "$$($(GO) version 2>/dev/null || echo '未安装！')"
	@printf "  %-10s %s/%s\n" "os/arch" "$$($(GO) env GOOS)" "$$($(GO) env GOARCH)"
	@printf "  %-10s %s\n" "version"  "$(VERSION)"
	@printf "  %-10s %s\n" "gopath"   "$$($(GO) env GOPATH)"

# 例：make discover IFACE=en0
discover:
	@$(RUN) discover $(IFACE) $(ARGS)

# 例：make scan TARGET=192.168.1.10 ARGS="--record auto"
scan:
	@if [ -z "$(TARGET)" ]; then \
		printf "  $(C_GRAY)用法: make scan TARGET=192.168.1.10 [ARGS=\"--record auto\"]$(C_RESET)\n"; \
		exit 1; \
	fi
	@$(RUN) scan $(TARGET) $(ARGS)

# 例：make onvif ACTION=info TARGET=192.168.1.10 ARGS="-ou admin -op admin"
onvif:
	@if [ -z "$(TARGET)" ]; then \
		printf "  $(C_GRAY)用法: make onvif ACTION=info TARGET=192.168.1.10$(C_RESET)\n"; \
		exit 1; \
	fi
	@$(RUN) onvif $(or $(ACTION),info) $(TARGET) $(ARGS)

# 例：make rtsp ACTION=channels TARGET=192.168.1.10
rtsp:
	@if [ -z "$(TARGET)" ]; then \
		printf "  $(C_GRAY)用法: make rtsp ACTION=banner TARGET=192.168.1.10$(C_RESET)\n"; \
		exit 1; \
	fi
	@$(RUN) rtsp $(or $(ACTION),banner) $(TARGET) $(ARGS)

vendors:
	@$(RUN) vendors $(KEYWORD) $(ARGS)

cache:
	@$(RUN) cache $(or $(ACTION),list) $(ARGS)

man:
	@$(RUN) man $(PAGE)

update:
	@$(RUN) update $(ARGS)

# 透传任意参数：make run ARGS="onvif info 192.168.1.10"
run:
	@$(RUN) $(ARGS)

# 独立 MCP 服务端入口（与 `pwncamera mcp` 等价）
mcp:
	@set -e; \
	mkdir -p $(BUILD_PATH); \
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BUILD_PATH)/$(APP_NAME)-mcp $(MCP_PATH)
	@printf "  $(C_GREEN)✓$(C_RESET) %s  $(C_GRAY)%s$(C_RESET)\n" "$(BUILD_PATH)/$(APP_NAME)-mcp" "$(VERSION)"

# ---------------------------------------------------------------- 移动端（Fyne）
#
# mobile/ 是独立 Go module，桌面调试与 Android 打包都在这里完成；
# Android 打包需要 fyne CLI + Android SDK/NDK。

mobile:
	@mkdir -p $(BUILD_PATH)
	@cd $(MOBILE_PATH) && $(GO) build -trimpath -o ../$(BUILD_PATH)/$(APP_NAME)-mobile .
	@printf "  $(C_GREEN)✓$(C_RESET) %s/pwncamera-mobile  $(C_GRAY)桌面调试产物$(C_RESET)\n" "$(BUILD_PATH)"

# 显式别名：与 mobile-test / mobile-check 保持同一套命名。
mobile-build: mobile

# 桌面直接起移动端界面（需要本地图形环境；Android / iOS 用下面的打包目标）。
mobile-run:
	@cd $(MOBILE_PATH) && $(GO) run .

mobile-test:
	@cd $(MOBILE_PATH) && $(GO) test -count=1 ./...
	@printf "  $(C_GREEN)✓$(C_RESET) mobile 测试通过\n"

# 移动端 module 自己的格式化检查：根目录 fmt-check 虽然也覆盖 mobile/，
# 但单模块开发时不该被整仓检查拖慢。
mobile-fmt-check:
	@files=$$(cd $(MOBILE_PATH) && gofmt -l .); \
	if [ -n "$$files" ]; then \
		printf "  $(C_RED)✗$(C_RESET) mobile/ 下以下文件未 gofmt：\n$$files\n"; \
		exit 1; \
	fi; \
	printf "  $(C_GREEN)✓$(C_RESET) mobile gofmt 通过\n"

mobile-fmt:
	@cd $(MOBILE_PATH) && $(GO) fmt ./...
	@printf "  $(C_GREEN)✓$(C_RESET) mobile go fmt ./...\n"

mobile-vet:
	@cd $(MOBILE_PATH) && $(GO) vet ./...
	@printf "  $(C_GREEN)✓$(C_RESET) mobile go vet ./...\n"

# 提交前跑这一条：移动端格式 → vet → 单测（含 i18n 中英对照与定位页用例）。
mobile-check: mobile-fmt-check mobile-vet mobile-test
	@printf "  $(C_GREEN)✓$(C_RESET) mobile checks passed\n"

mobile-lint: mobile-check
	@printf "  $(C_GREEN)✓$(C_RESET) mobile lint passed\n"

# 清掉移动端产物（桌面调试二进制 + APK/IPA 目录）。
mobile-clean:
	@rm -f $(BUILD_PATH)/$(APP_NAME)-mobile
	@rm -rf $(BUILD_PATH)/android $(BUILD_PATH)/ios
	@printf "  $(C_GREEN)✓$(C_RESET) mobile 产物已清理\n"

# 一条命令跑完「桌面 CLI + 移动端」两套检查，CI 与发版前自检用。
check-all: check mobile-check
	@printf "  $(C_GREEN)✓$(C_RESET) 桌面 CLI 与移动端全部检查通过\n"

mobile-android:
	@$(MOBILE_PATH)/scripts/android.sh package

mobile-android-env:
	@$(MOBILE_PATH)/scripts/android.sh env

mobile-install:
	@$(MOBILE_PATH)/scripts/android.sh install

mobile-ios:
	@if ! command -v "$(FYNE)" >/dev/null 2>&1; then \
		printf "  $(C_RED)✗$(C_RESET) 未找到 fyne CLI：go install fyne.io/tools/cmd/fyne@v1.7.5\n"; \
		exit 1; \
	fi
	@cd $(MOBILE_PATH) && $(FYNE) package -os ios -app-id xin.ctkqiang.pwncamera -name PwnCamera \
		-app-version 1.0.0 -app-build 1 -icon Icon.png $(ARGS)
	@printf "  $(C_GREEN)✓$(C_RESET) iOS 打包完成（需要有效证书 / profile）\n"

# ---------------------------------------------------------------- 文档站

# 本地起 Vue 文档站的开发服务器（需要 node/npm）
# 依赖只在首次进入时安装，之后直接热启动。
docs:
	@cd docs && { [ -d node_modules ] || npm install --no-audit --no-fund --silent; } && npm run dev

# 只构建静态产物，用于本地确认 GitHub Pages 能否发布
docs-build:
	@cd docs && npm ci --no-audit --no-fund --silent && npm run build
	@printf "  $(C_GREEN)✓$(C_RESET) docs/dist 已生成（GitHub Pages 产物）\n"

# 清理文档站构建产物，node_modules 不动（下次 docs 可直接热启动）。
docs-clean:
	@rm -rf docs/dist
	@printf "  $(C_GREEN)✓$(C_RESET) docs/dist cleaned\n"
