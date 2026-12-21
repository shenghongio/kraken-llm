GO ?= go
BIN_DIR := bin
BIN := $(BIN_DIR)/kraken
PKG := ./...
GOFMT ?= gofmt

# 输出辅助：只在支持 term 的终端上着色，重定向到文件时不污染内容。
BOLD := $(shell printf '\033[1m')
DIM  := $(shell printf '\033[2m')
RED  := $(shell printf '\033[31m')
GRN  := $(shell printf '\033[32m')
YEL  := $(shell printf '\033[33m')
RST  := $(shell printf '\033[0m')

.PHONY: all build build-verbose armlinux armlinux32 test vet fmt fmt-check lint check run clean help

# 输出文件：宿主构建为 bin/kraken，交叉编译自动带上目标平台后缀。
target_name = $(BIN)$(if $(GOOS),-$(GOOS),)$(if $(GOARCH),-$(GOARCH),)

# 构建标志拆成三个变量。
# GOFLAGS 会被 go 按空格切分，含空格的值（如 -ldflags="-s -w"）会解析失败，
# 因此 -trimpath 与 -ldflags 单独管理，由 Make 的引号保护整体传入。
GOFLAGS  ?=
TRIMPATH ?=
LDFLAGS  ?=

# 根据开关拼出 -trimpath 与 -ldflags 参数，避免在命令里写冗长的 if。
build_flags = $(if $(TRIMPATH),-trimpath) $(if $(LDFLAGS),-ldflags='$(LDFLAGS)')

# Go 工具链存在性检查。没有它，fmt-check 这类依赖命令输出的目标会在工具缺失时静默通过。
define REQUIRE_GO
	@command -v $(GO) >/dev/null 2>&1 || { \
		echo "    $(RED)FAIL$(RST) 找不到 $(GO)，请确认 Go 工具链已在 PATH 中"; exit 1; \
	}
endef

all: check build

# ---------------------------------------------------------------- build
# 用法：
#   make build                                   本机构建，打印完整构建链路
#   make armlinux                                Linux ARM64（aarch64）
#   make armlinux32                              Linux ARM 32 位（ARMv7）
#   make build GOOS=linux GOARCH=arm64           显式指定平台
#   make build CLEAR=1                           先清空 Go 构建缓存，强制全量重编译
#
# go build -v -x 输出实际执行的每条命令与编译耗时，用于查看完整构建链路。
# 缓存命中时不上屏是正常现象：缓存过期请加 CLEAR=1 强制重编译。
# CGO_ENABLED=0：交叉编译无需目标平台 C 工具链，且产出静态链接二进制，
# 可避免目标设备 glibc 版本不匹配。本项目依赖均为纯 Go，不受影响。
build:
	@echo "$(BOLD)==> build$(RST)  $(DIM)cmd/kraken → $(target_name)$(RST)"
	@echo "    $(DIM)GOOS=$(if $(GOOS),$(GOOS),$(shell $(GO) env GOOS)) GOARCH=$(if $(GOARCH),$(GOARCH),$(shell $(GO) env GOARCH))$(if $(GOARM), GOARM=$(GOARM),)$(if $(TRIMPATH), trimpath,)$(if $(LDFLAGS), ldflags=$(LDFLAGS),)$(if $(CLEAR), clear-cache,)$(RST)"
	$(REQUIRE_GO)
	# 产物统一输出到 bin/；构建前删除旧的同名产物，避免残留过时二进制。
	@mkdir -p $(BIN_DIR)
	@rm -f $(target_name)
	@$(if $(CLEAR),echo "    $(DIM)$$ $(GO) clean -cache$(RST)"; $(GO) clean -cache)
	@echo "    $(DIM)$$ $(GO) build $(GOFLAGS) $(build_flags) -v -x -o $(target_name) ./cmd/kraken$(RST)"
	@CGO_ENABLED=$${CGO_ENABLED:-0} GOOS=$(GOOS) GOARCH=$(GOARCH) GOARM=$(GOARM) \
		$(GO) build $(GOFLAGS) $(build_flags) -v -x -o $(target_name) ./cmd/kraken \
	|| { echo "    $(RED)FAIL$(RST) 构建失败"; exit 1; }
	@echo "    $(GRN)PASS$(RST) $(target_name)  $$(ls -lh $(target_name) | awk '{print $$5}')"
	@$(GO) version $(target_name) 2>/dev/null | sed 's/^/    /' || true

# 兼容旧名字：与 build 行为一致，保留以避免已有脚本失效。
build-verbose: build

# Linux ARM64 便捷别名。
armlinux:
	@$(MAKE) --no-print-directory build GOOS=linux GOARCH=arm64 CGO_ENABLED=0

# Linux ARM 32 位便捷别名；GOARM=7 指定 ARMv7 指令集，
# 不指定会默认 v6，在多数现代设备上无法运行。
armlinux32:
	@$(MAKE) --no-print-directory build GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0

# ----------------------------------------------------------------- test
# 直接信任 go test 的退出码，不再用 grep "FAIL" 判断：
# 后者在测试日志含 "FAIL" 字面量时会误报，且 go test 失败本就返回非零码。
test:
	@echo "$(BOLD)==> test$(RST)   $(DIM)$(PKG)$(RST)"
	$(REQUIRE_GO)
	@$(GO) test $(PKG) -count=1 -race --json
	@echo "    $(GRN)PASS$(RST) 全部测试通过"

# ------------------------------------------------------------------ vet
vet:
	@echo "$(BOLD)==> vet$(RST)    $(DIM)静态检查$(RST)"
	$(REQUIRE_GO)
	@$(GO) vet $(PKG) && echo "    $(GRN)PASS$(RST) 无问题"

# ------------------------------------------------------------------ fmt
# 与 fmt-check 同用 gofmt，只是加 -w 落盘，保证两者范围一致：
# fmt-check 报出的文件，make fmt 一定能修掉。
fmt:
	@echo "$(BOLD)==> fmt$(RST)    $(DIM)格式化代码（会修改文件）$(RST)"
	$(REQUIRE_GO)
	@out="$$($(GOFMT) -l -w .)"; \
	if [ -n "$$out" ]; then \
		echo "    $(YEL)FIXED$(RST) 已格式化："; echo "$$out" | sed 's/^/      /'; \
	else \
		echo "    $(GRN)PASS$(RST) 无需改动"; \
	fi

fmt-check:
	@echo "$(BOLD)==> fmt-check$(RST) $(DIM)只读检查，不改文件$(RST)"
	$(REQUIRE_GO)
	@out="$$($(GOFMT) -l .)"; \
	if [ -n "$$out" ]; then \
		echo "    $(RED)FAIL$(RST) 以下文件格式不规范："; \
		echo "$$out" | sed 's/^/      /'; \
		echo "    $(DIM)差异预览（可直接 make fmt 修复）：$(RST)"; \
		$(GOFMT) -d $$out | sed 's/^/      /'; \
		exit 1; \
	else \
		echo "    $(GRN)PASS$(RST) 格式规范"; \
	fi

lint: fmt-check vet

# ---------------------------------------------------------------- check
# 提交前基线：格式 → 静态检查 → 测试。
# 任一步失败即中止（make 的默认行为），并打印醒目的中断提示。
check:
	@echo "$(BOLD)================ kraken check ================$(RST)"
	@$(MAKE) --no-print-directory lint
	@$(MAKE) --no-print-directory test
	@echo "$(BOLD)================ all green =================$(RST)"

run:
	@$(GO) run ./cmd/kraken

clean:
	@rm -rf $(BIN_DIR) coverage.txt coverage.html
	@rm -f kraken kraken-linux-arm64 kraken-linux-arm kraken-linux-amd64
	@$(RM) -r dist 2>/dev/null || true
	@echo "    cleaned"

help:
	@echo "$(BOLD)kraken 常用目标$(RST)"
	@echo "  $(GRN)build$(RST)          编译本机，产物在 bin/；打印完整构建链路"
	@echo "  $(GRN)build-verbose$(RST)  等同 build（兼容旧名）"
	@echo "  $(GRN)armlinux$(RST)       交叉编译 Linux ARM64（aarch64）"
	@echo "  $(GRN)armlinux32$(RST)     交叉编译 Linux ARM 32 位（ARMv7）"
	@echo "  $(GRN)test$(RST)           运行全部测试"
	@echo "  $(GRN)vet$(RST)            静态检查"
	@echo "  $(GRN)fmt$(RST)            格式化代码（会改文件）"
	@echo "  $(GRN)fmt-check$(RST)      只读检查格式（CI 用）"
	@echo "  $(GRN)lint$(RST)           fmt-check + vet"
	@echo "  $(GRN)check$(RST)          lint + test（提交前基线，带分段与汇总）"
	@echo "  $(GRN)run$(RST)            直接运行 CLI"
	@echo "  $(GRN)clean$(RST)          清理产物"
	@echo ""
	@echo "$(BOLD)可选变量$(RST)"
	@echo "  $(GRN)GOOS/GOARCH$(RST)    目标平台，如 GOOS=linux GOARCH=arm64"
	@echo "  $(GRN)GOARM$(RST)          ARM 32 位指令集，交叉编译建议 GOARM=7"
	@echo "  $(GRN)CLEAR=1$(RST)        构建前清空 Go 缓存，强制全量重编译"
	@echo "  $(GRN)TRIMPATH=1$(RST)     去掉路径信息，产物可复现"
	@echo "  $(GRN)LDFLAGS$(RST)        链接参数，如 LDFLAGS=\"-s -w\" 剥离调试信息"
	@echo ""
	@echo "$(DIM)提示：make --help 是 GNU Make 自带帮助，本项目用 make help$(RST)"