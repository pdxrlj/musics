# music_demo —— 多源音乐 TUI 播放器
#
# 常用命令（详见 make help）：
#   make run                                  启动 TUI
#   make run ARGS='--volume 0.5'              带参数启动
#   make check                                接口/数据库自检
#   make play                                 自检 + 完整播放链路（会短暂出声）
#   make verify                               构建 + vet + 测试
#
# 依赖：Go 1.27+、GNU Make（Windows 可用 scoop/choco 安装 make）。

GO      ?= go
MAIN    := ./cmd/music-tui
DEMO    := ./cmd/demo
BIN_DIR := bin
ARGS    ?=

# Windows 与类 Unix 的目录命令不同；这里按操作系统而不是 shell 判断，
# 因此 cmd.exe / sh.exe 作为 SHELL 时都能正常工作。
ifeq ($(OS),Windows_NT)
EXE   := .exe
MKBIN := cmd /c "if not exist $(BIN_DIR) mkdir $(BIN_DIR)"
RMBIN := cmd /c "if exist $(BIN_DIR) rmdir /s /q $(BIN_DIR)"
else
EXE   :=
MKBIN := mkdir -p $(BIN_DIR)
RMBIN := rm -rf $(BIN_DIR)
endif

APP     := $(BIN_DIR)/music-tui$(EXE)
DEMOBIN := $(BIN_DIR)/demo$(EXE)

.DEFAULT_GOAL := help
.PHONY: help run check play demo build test test-ui vet fmt tidy verify clean

help:
	@echo "music_demo - multi-source music TUI player"
	@echo "-------------------------------------------------------------"
	@echo "Usage: make <target> [ARGS='extra flags']"
	@echo "-------------------------------------------------------------"
	@echo "  run        launch the TUI (go run $(MAIN))"
	@echo "  check      source/db self-check (--check)"
	@echo "  play       self-check + full audio pipeline (--check --play)"
	@echo "  demo       run the demo command (go run $(DEMO))"
	@echo "  build      build binaries into $(BIN_DIR)/"
	@echo "  test       go test ./... -count=1"
	@echo "  test-ui    go test ./internal/ui -count=1 -v"
	@echo "  vet        go vet ./..."
	@echo "  fmt        go fmt ./..."
	@echo "  tidy       go mod tidy"
	@echo "  verify     build + vet + test (run before committing)"
	@echo "  clean      remove $(BIN_DIR)/ and test cache"
	@echo "-------------------------------------------------------------"
	@echo "Examples:"
	@echo "  make run"
	@echo "  make run ARGS='--volume 0.5'"
	@echo "  make check"
	@echo "  make play"
	@echo "  make test-ui"

# 启动 TUI（前台运行，q 退出）
run:
	@$(GO) run $(MAIN) $(ARGS)

# 只做接口与数据库自检，不启动界面
check:
	@$(GO) run $(MAIN) --check $(ARGS)

# 自检并额外验证 取流 -> 下载缓存 -> 解码 -> 音频输出
play:
	@$(GO) run $(MAIN) --check --play

demo:
	@$(GO) run $(DEMO) $(ARGS)

# 产出可执行文件，方便脱离 go run 分发
build:
	@$(MKBIN)
	@$(GO) build -trimpath -ldflags "-s -w" -o $(APP) $(MAIN)
	@$(GO) build -trimpath -ldflags "-s -w" -o $(DEMOBIN) $(DEMO)
	@echo "built: $(APP)"
	@echo "built: $(DEMOBIN)"

test:
	@$(GO) test ./... -count=1

test-ui:
	@$(GO) test ./internal/ui -count=1 -v

vet:
	@$(GO) vet ./...

fmt:
	@$(GO) fmt ./...
	@echo "formatted"

tidy:
	@$(GO) mod tidy

# 提交前的统一校验
verify:
	@echo "== build =="
	@$(GO) build ./...
	@echo "== vet =="
	@$(GO) vet ./...
	@echo "== test =="
	@$(GO) test ./... -count=1
	@echo "== all checks passed =="

clean:
	@$(RMBIN)
	@$(GO) clean -testcache
	@echo "cleaned"
