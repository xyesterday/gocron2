# gocron2 构建脚本。需要: Go 1.26+ ; 构建前端还需要 Node.js 20+
# 没有 make 的 Windows 用户可以直接执行下面各目标里的命令, 详见 README.md / AGENTS.md。

VERSION    ?= $(shell git describe --tags --abbrev=0 2>/dev/null || echo dev)
GIT_COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell date '+%Y-%m-%d %H:%M:%S')
LDFLAGS     = -s -w -X 'main.AppVersion=$(VERSION)' -X 'main.GitCommit=$(GIT_COMMIT)' -X 'main.BuildDate=$(BUILD_DATE)'
EXE        := $(if $(filter Windows_NT,$(OS)),.exe,)

.PHONY: build
build: gocron2 gocron2-node

# 注意: 前端通过 go:embed 内嵌在二进制里, 所以必须先 build-vue 再编译 gocron2
.PHONY: gocron2
gocron2:
	go build $(RACE) -trimpath -ldflags "$(LDFLAGS)" -o bin/gocron2$(EXE) ./cmd/gocron2

.PHONY: gocron2-node
gocron2-node:
	go build $(RACE) -trimpath -ldflags "$(LDFLAGS)" -o bin/gocron2-node$(EXE) ./cmd/gocron2-node

.PHONY: build-race
build-race: enable-race build

# 编译并运行
.PHONY: run
run: build kill
	./bin/gocron2-node$(EXE) -allow-root &
	./bin/gocron2$(EXE) web -e dev

.PHONY: run-race
run-race: enable-race run

.PHONY: kill
kill:
	-killall gocron2-node

.PHONY: test
test:
	go test $(RACE) ./...

.PHONY: test-race
test-race: enable-race test

.PHONY: enable-race
enable-race:
	$(eval RACE = -race)

# 打包: 生成当前系统的压缩包档案
.PHONY: package
package: install-vue build-vue
	bash ./package.sh

# 打包: 生成所有系统的压缩包
.PHONY: package-all
package-all: install-vue build-vue
	bash ./package.sh -p 'linux darwin windows' -a 'amd64 arm64'

.PHONY: install-vue
install-vue:
	cd web/vue && npm install

# 构建前端并复制到 web/public(会被 go:embed 内嵌)
.PHONY: build-vue
build-vue:
	cd web/vue && npm run build
	find web/public -mindepth 1 ! -name .gitkeep -delete
	cp -r web/vue/dist/* web/public/

.PHONY: run-vue
run-vue:
	cd web/vue && npm run dev

# 重新生成 gRPC 的 protobuf 代码(不需要安装 protoc)
.PHONY: proto
proto:
	go run ./internal/modules/rpc/proto/gen.go

.PHONY: lint
lint:
	gofmt -l .
	go vet ./...

.PHONY: tidy
tidy:
	go mod tidy

.PHONY: clean
clean:
	rm -rf bin
