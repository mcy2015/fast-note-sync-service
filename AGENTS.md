# fast-note-sync-service

Obsidian 笔记同步服务端（Go 1.26 + Gin + GORM + WebSocket + MCP）。本仓库是 `mcy2015` 的 fork，`upstream` = `haierkeys/fast-note-sync-service`，默认分支 `master`。
`frontend/` 是预编译产物（无 package.json，WebGUI 源码在另一仓库），与 `docs/` 一起被 `main.go` 的 `//go:embed` 打进二进制。客户端插件 `obsidian-fast-note-sync` 也是独立仓库，协议见 `docs/SyncProtocol.md`、`docs/ws_api.md`、`docs/REST_API.md`。

## 验证口径（2026-11-30 本机实测基线全绿）

- `make test`：**排除了 `internal/app`、`internal/config`、`internal/middleware`、`cmd`**（前三个其实有测试）以及 mocks/dto/model/query；完整跑用 `go test ./...`（约 1–2 分钟）。单测：`go test ./internal/service/ -run 'TestName'`。
- `go vet ./...` 干净；`go build ./...` 通过。**`make build-*` 与 `make run` 在本 checkout 下必挂**：Makefile 的 `rootDir = $(shell pwd)` 没加引号，而 `/Volumes/Data Vault/...` 含空格。本地要二进制就直接 `CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o build/darwin_arm64/fast-note-sync-service .`（`build/` 已 ignore）。`CGO_ENABLED=0` 的产物启动会打印 sonic 回退 encoding/json 的 WARNING（Go 1.27 超出 sonic 支持范围），无害。
- **测试需要 CGO**：`internal/dao` 与 `internal/routers/api_router` 的 5 个测试文件用 `gorm.io/driver/sqlite`（mattn），`CGO_ENABLED=0 go test` 必挂。生产代码用纯 Go 的 `github.com/glebarez/sqlite`，所以 `make build-*` 里的 `CGO_ENABLED=0` 只适用于构建。
- **跑完测试会留下未跟踪文件** `pkg/app/config/.server_uuid`（跑了 middleware 测试还会多一个 `internal/middleware/config/.server_uuid`）：`pkg/util/machine.go` 的默认路径 `config/.server_uuid` 相对 cwd。提交前删掉。
- **Makefile 末尾有兜底规则 `%: @:`**：任何不存在的目标（`make lint`、`make vet`、`make build-linux`）都静默"成功"且什么都不做。仓库没有 lint/vet 目标，直接用 `go vet ./...`；`make push-online`/`push-dev` 因此依赖一个不存在的 `build-linux`，还调用根目录不存在的 `docker_image_clean.sh`——别用。
- **基线不是 gofmt-clean**（41 个文件，多为注释对齐/多余空行）：不要 `make fmt` / `gofmt -w ./...`，只格式化自己改的文件。
- 本机没有 `air`（`make dev`）、`gox`（`make gox-*`）、`protoc-gen-go`（`make proto` / `make gen` 的前置）；`make docs` 走 `go run swag@latest` 需要联网。
- `scripts/test-*.sh` 是对已运行服务发的 curl 集成测试（`./scripts/test-api.sh [base_url]`，默认 `:9000`，需要 `jq`）；`scripts/oidc-smoke-test.sh` 需要 docker 起 Dex/Keycloak/Casdoor。`internal/oidc/provider_integration_test.go` 带 `oidc_integration` 构建标签，要 `OIDC_INTEGRATION_*` 环境变量。

## 结构与请求流

- 入口 `main.go` → cobra `cmd/`：`run` 子命令（`cmd/run.go` + `cmd/run_server.go`）组装 `Server`。配置查找顺序：`config/config-dev.yaml`（gitignore，**存在即优先**）→ `config.yaml` → `config/config.yaml` → 都没有就把内嵌默认写成 `config/config.yaml`。配置文件被监听，改动即关闭并重建整个 Server。
- `internal/app` 是 DI 容器：`AppConfig`（`config.go`）/ `Infra` / `Repositories` / `Services`，`App` 内嵌后三者，handler 通过内嵌 `*Handler` 持有 `*app.App` 直接取 `XxxService`。单测用 `app.NewTestApp(services, db)`。
- 分层：`internal/routers/api_router`（REST handler，swagger 注解写在方法上）→ `internal/service` → `internal/dao`（GORM 仓储）+ `internal/domain`（接口与实体）；`internal/dto` 是请求/响应结构；`pkg/` 是无业务依赖的通用库。
- 另外三类入口：WebSocket 同步——服务端在 `pkg/app/websocket.go`，消息处理在 `internal/routers/websocket_router`，路由 `/api/user/sync`；MCP——`internal/routers/mcp_router`，`/api/mcp`（StreamableHTTP）与 `/api/mcp/sse`；定时任务——`internal/task`，各任务在 `init()` 里 `Register`/`RegisterWithApp`。
- 多租户 DB：主库 `database`、用户库 `user-database`；`Dao.ResolveDB(key)`/`GetOrCreateDB` 按 key 路由——sqlite 是 `<db>_<key>.sqlite3` 文件后缀，MySQL 是 `user_<uid>` 库，Postgres 是 `user_<uid>` schema。写操作走 `ExecuteWrite`（write queue 串行化）配合 `WithRetry`（SQLite `database is locked`）。
- **生成代码**：`internal/model/*.gen.go` 与 `internal/query/` 由 gorm.io/gen 生成（DO NOT EDIT），表由 `model.AutoMigrate` 启动时创建。`make gen` 需要一个含全量表结构的 `storage/database/db_full.sqlite3`（不在仓库里）和 `protoc-gen-go`。版本化数据/文件迁移放 `internal/upgrade/`：实现 `Migration` 接口并加进 `NewMigrationManager` 的列表，启动时与 `config/lastVersion` 比较。
- mocks 是**手写**的 testify mock（`internal/service/mocks`、`internal/domain/mocks`，没有 `go:generate`/mockgen）：改接口必须同步改对应 mock。dao 测试的惯例是 `os.MkdirTemp` + `os.Chdir` 进去 + 打开 sqlite 文件、`EnableWriteQueue=false`（同步执行，不需要 writequeue.Manager）。**`internal/service/mocks` 导入 `internal/service`：service 包自己的单测若要用这些 mock 必须写成外部测试包 `package service_test`**（内部包会 import cycle not allowed in test；`note_service_test.go` 已有先例），只用 `internal/domain/mocks` 的可留在内部包。
- 改了 handler 的 swagger 注解后跑 `make docs` 重生成 `docs/docs.go`、`docs/swagger.json`、`docs/swagger.yaml`；`/docs` UI 只在 `run-mode` 非 release 时注册（默认配置是 release）。

## 版本与发布

- 版本号唯一来源 `internal/app/version.go`（`make ver patch|x.y.z` 改它）。
- CI（`.github/workflows/release.yml`、`alpha-release.yml`）靠「push 改了 version.go 且版本变大」触发，但**所有 job 都 `if: github.actor == 'haierkeys'`**，`mirror-to-cnb.yml` 同理——在 fork 上推送不会发布任何东西。
- 构建注入 `-X internal/app.Version=$(git describe --tags --abbrev=0)`：`make build-*` 产物的 Version 来自最新 tag，不是 version.go 的字面值；不带 ldflags 的 `go build`/`go run` 才是字面值。
- **本机出 linux/amd64 镜像的口径（2026-11-30 实测）**：`make push-online` 不可用（见上）。① 宿主机交叉编译 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-s -w -X github.com/haierkeys/fast-note-sync-service/internal/app.Version=<上游tag> -X ….GitTag=<短sha> -X ….BuildTime=$(date +%FT%T%z)" -o build/linux_amd64/fast-note-sync-service .`；② 建精简构建上下文 `build/ctx/`（只放 `build/linux_amd64/fast-note-sync-service` 与 `docker/entrypoint.sh`，避免把 289M 的 `.git` 发给 daemon），`docker build --platform linux/amd64 -f docker/Dockerfile build/ctx`（colima VM 是 aarch64 但 QEMU 可跑 amd64 容器，`apk add` 那层 4 秒）；③ colima 用 containerd snapshotter，`docker save` 产物是 OCI layout + `manifest.json`（82M gz）。冒烟：`--user 1000:100` + 空挂载目录起容器，5 秒内 9000 端口应答；`--entrypoint /fast-note-sync/fast-note-sync-service <img> version` 打印版本。冒烟挂载目录必须放在 `/Volumes/Data Vault` 下（`/tmp` 没挂进 VM，会变成 root 属主的空目录 → Permission denied）。

## 文档可信度

- `docs/API-EXTENSIONS.md`、`docs/PR-DESCRIPTION.md` 是某次已合并 PR 的描述，引用的文件（如 `internal/domain/repository.go`）已不存在；`scripts/gormgen.sh` 引用的 `cmd/gen`、`cmd/db_gen` 也不存在。以代码为准。
- `.gitignore` 忽略了 `CLAUDE.md`/`.claude/`（上游作者的私有文件），`AGENTS.md` 未忽略。
