# AGENTS.md — 给 AI 助手 / 维护者的项目说明

gocron2 是一个用 Go 写的定时任务调度系统(Web 界面 + 任务节点), 用来替代 Linux crontab。
本文件说明项目结构、常用命令和修改时必须遵守的约定。**不懂 Go 也可以照着做。**

> 改动历史与问题分析: [docs/ANALYSIS.md](docs/ANALYSIS.md) · 任务清单: [docs/TASKS.md](docs/TASKS.md)

## 一、两个程序

| 程序 | 作用 | 入口 |
|------|------|------|
| `gocron2` | 调度器 + Web 界面(默认 `:5920`), 保存任务/日志到数据库 | `cmd/gocron2/main.go` |
| `gocron2-node` | 任务节点(默认 `:5921`), 通过 gRPC 接收并执行 shell 命令 | `cmd/gocron2-node/main.go` |

HTTP 类型任务由调度器直接请求 URL, 不需要节点。Shell 类型任务需要至少一个节点。

## 二、常用命令(在项目根目录执行)

```bash
go build ./...                 # 编译检查
go vet ./...                   # 静态检查
go test ./...                  # 运行全部测试(默认只依赖 SQLite, 无需任何外部服务)
go test -race ./...            # 带竞态检测(需要 CGO/gcc; 没有可以跳过)
gofmt -l .                     # 列出格式不规范的文件(应无输出)

# 构建前端(需要 Node.js 20+), 产物复制到 web/public, 由 go:embed 内嵌进二进制
cd web/vue && npm install && npm run build && cd ../..
cp -r web/vue/dist/* web/public/        # Windows PowerShell: Copy-Item -Recurse web\vue\dist\* web\public\

go build -o bin/gocron2 ./cmd/gocron2
go build -o bin/gocron2-node ./cmd/gocron2-node
./bin/gocron2-node -allow-root &        # 启动节点(Windows 无需 -allow-root)
./bin/gocron2 web -e dev                # 启动调度器, -e dev 输出更多日志; 浏览器打开 http://localhost:5920
```

有 `make` 时可以用 `make build-vue && make build`、`make test`、`make lint`、`make proto`(见 `makefile`)。

**不要忘记**: 修改前端后必须重新 `build-vue` 并重新编译 `gocron2`, 因为前端是内嵌在二进制里的。

### 运行时目录

默认是可执行文件所在目录(在 `bin/` 下则取上一级)。可用环境变量 `GOCRON2_HOME` 指定, 例如:

```bash
GOCRON2_HOME=/tmp/gc ./bin/gocron2 web -p 15920     # 想要一个干净的试验环境时很方便
```

其下包含 `conf/app.ini`(配置)、`conf/<name>.db`(SQLite 数据库)、`conf/install.lock`、`conf/.version`、`log/cron.log`。
**删除 `conf/install.lock` 即可重新进入安装页面**(不会删除数据库内容, 重新安装前请先清空/换库)。

## 三、数据库(SQLite / MySQL / PostgreSQL)

- 安装页面选择数据库类型。**单机版推荐 SQLite**: 只需文件名(相对 `conf/`, 或绝对路径), 无需安装数据库服务, 也不需要 CGO。
- ORM 是 `xorm.io/xorm`; 表结构由 `internal/models/*.go` 里的结构体标签(`xorm:"..."`)定义, 安装时自动创建。
- **写 SQL 时必须保持可移植**(三个库都要能跑):
  - 不要用 `FIND_IN_SET`、`TRUNCATE`(需按库区分, 见 `TaskLog.Clear`)、`ON DUPLICATE KEY`、`IFNULL` 等方言。
  - 字符串列不要和数字比较; `LIKE` 用 `ESCAPE '!'`(见 `escapeLike`)。
  - 表名要带前缀: 用 `quoteTable("task_log")` 或 `TablePrefix + "..."`; 不要硬编码表名。
  - `ALTER TABLE` 之类的 DDL 要按 `dbType()` 区分(见 `migration.go` 的 `alterColumnLength`)。
- 已有的升级脚本在 `internal/models/migration.go`(只保留到 v1.7.0, 为了让旧库能用 bcrypt 等)。**不要再新增自动迁移代码**: 以后改表结构(加宽列、加列等)只修改 `models` 里的结构体标签, 并在 CHANGELOG 里写明需要用户手动执行的 SQL(MySQL / PostgreSQL 各一份, SQLite 通常不需要)。

### 在 MySQL / PostgreSQL 上跑测试

测试默认用临时 SQLite。要验证其他库(**会在服务器上新建 `gocron2_test_xxxx` 临时库, 测完删除, 不碰已有库**; 账号需要有建库权限):

```bash
# 格式: host:port:user:password:database(database 只是用来连接的已有库)
GOCRON2_TEST_DB=postgres GOCRON2_TEST_DSN='127.0.0.1:5432:postgres:密码:postgres' go test ./internal/models
GOCRON2_TEST_DB=mysql    GOCRON2_TEST_DSN='127.0.0.1:3306:root:密码:mysql'        go test ./internal/models
```

如果账号没有建库权限(报 `Error 1044`), 加上 `GOCRON2_TEST_NO_CREATE_DB=1`: 改为在 DSN 指定的库里创建带随机前缀(`gct_xxxx_`)的表, 测完只删除这些表。

不要把真实密码写进仓库文件, 只在命令行里临时传入。

## 四、代码结构

```
cmd/gocron2/            调度器入口: 命令行、信号处理、启动流程
cmd/gocron2-node/       节点入口
internal/
  models/               数据库模型 + 迁移(model.go 建连接/DSN, migration.go 升级脚本)
  service/task.go       调度核心: cron 管理、任务执行、重试、依赖任务、通知触发
  routers/              Web 层(gin)
    routers.go            路由表、鉴权中间件、静态资源
    base/                 公共辅助: 统一 JSON 响应、表单绑定、客户端 IP 解析
    user|task|host|...    各业务 handler
  modules/
    app/                  应用目录、安装锁、版本号
    setting/              app.ini 读写(app.ini 是默认模板, 通过 embed 内嵌)
    logger/               基于 slog 的日志, 同时输出控制台与 log/cron.log(自动轮转)
    utils/                ExecShell(执行命令)、输出截断、JSON 响应结构等
    notify/               邮件 / Slack / Webhook 通知
    httpclient/           HTTP 任务使用的客户端
    rpc/                  gRPC: proto(生成代码)、server(节点)、client、grpcpool(连接池)
web/
  embed.go              go:embed 内嵌 web/public
  public/               前端构建产物(git 忽略, 只保留 .gitkeep)
  vue/                  前端源码(Vue 3 + Element Plus + Vite)
```

### 请求流程

`gin` 引擎(`routers.NewEngine`) → `appAuth`(是否已安装 / IP 白名单 / 解析 token) → 角色中间件
(`requireAdmin` / `requireSuperAdmin`) → handler。handler 的写法: `func(c *gin.Context) string`, 返回
`utils.JsonResponse` 生成的 JSON 字符串, 由 `base.H(...)` 输出; 需要表单校验的用 `base.Bind(func(c, form T) string)`。
所有接口 HTTP 状态码都是 200, 业务状态在 JSON 的 `code` 里(0 成功, 401 未登录, 403 无权限, 801 未安装)——前端依赖这一约定。

### 角色

`is_admin`: `0` 普通用户(只读) · `1` 管理员(管理自己的任务, 主机, 日志) · `2` 超级管理员(另外管理用户、系统设置、清空日志)。
新增接口时务必挂到正确的路由分组里(见 `routers.go` 的 `registerAPI`)。

## 五、修改时必须注意

1. **不要信任请求头里的 IP**。获取客户端 IP 一律用 `base.ClientIP(c)`; 判断本机用 `base.IsDirectLoopback(c)`。
2. **密码**只能用 `models.User` 的方法处理(bcrypt, 最长 72 字节), 不要直接比较或存储明文/MD5。
3. **日志里不要打印密码/密钥/令牌**。配置对象用 `Setting.String()`(已脱敏)。
4. 执行外部命令用 `utils.ExecShell`(处理了超时、进程组、编码、输出上限), 不要自己 `exec.Command`。
5. protobuf 的 `string` 字段必须是合法 UTF-8, 往 RPC 里放用户内容前先清洗(见 `client.Exec`)。
6. 改了 `internal/modules/rpc/proto/task.proto`: 同步修改 `gen.go` 里的描述符, 然后 `make proto`
   (或 `go run ./internal/modules/rpc/proto/gen.go`)。`task_grpc.pb.go` 是手写维护的。
7. cron 表达式: 保存任务时**必须正好 6 段**(`秒 分 时 日 月 周`), 校验用 `service.ValidateNewSpec`(先 `NormalizeSpec` 规范化); 不接受 5 段与 `@every`。调度器加载已有任务用宽松的 `ParseSpec`(旧任务里的 `@every` 仍能运行)。预览接口 `GET /api/task/cron/preview`, 前端组件 `web/vue/src/components/cronHelper.vue`, 前端规范化逻辑 `web/vue/src/utils/cron.js` 需与后端 `NormalizeSpec` 保持一致。
8. 新功能请同时补测试: 数据库相关放 `internal/models/models_test.go`; HTTP/权限相关放 `internal/routers/routers_test.go`
   (它会完整安装一个临时 SQLite 实例再发请求, 照着现有用例写即可)。
9. 提交前执行: `gofmt -l .`(无输出) → `go vet ./...` → `go test ./...`。

## 六、已知限制

- `gocron2-node` 没有任何认证, 只靠网络隔离或 TLS 双向证书(`-enable-tls`)。不要把 5921 端口暴露到公网。
- SMTP 密码明文保存在 `setting` 表里。
- 前端依赖较新的 Node(20+), 构建产物体积较大(Element Plus 全量引入), 未做按需加载。

## 七、实时日志(节点 → 调度器)

- gRPC 有两个方法: `Run`(一次性返回, 老接口, 主机「测试连接」仍在用)和 `RunStream`(服务端流: 边执行边推送 `TaskChunk`, 最后一条 `done=true` 并带 `error`)。
- 节点: `server.RunStream` → `utils.ExecShellStream`(`chunker` 每 300ms 按整行/完整 UTF-8 字符切分推送, 总量受 `MaxOutputBytes` 限制)。
- 调度器: `client.ExecStream` 收到输出回调 → `service/livelog.go` 汇总各主机输出并每秒写入 `task_log.result`。**RPCHandler 返回前必须先 `stopLive()`**, 否则实时写入可能覆盖最终结果。
- 前端: `components/dialog/logResult.vue` 打开后自己调用 `GET /task/log/detail/:id`, 状态为「执行中」时每 1.5 秒刷新; `components/taskLogPanel.vue` 是任务列表里弹窗用的日志列表。
- 日志列表接口不返回 `result`(`TaskLog.List` 里 `Omit("result")`), 需要结果请用 `TaskLog.Detail`。
- 调度器与节点总是一起更新, 不需要兼容旧版节点。修改 proto 后记得同步 `gen.go` 与手写的 `task_grpc.pb.go`(流式部分按 protoc-gen-go-grpc 风格维护)。

## 八、克隆 / 导出导入 / 节点状态

- **克隆**: 前端路由 `/task/create?clone=<id>`, `pages/task/edit.vue` 的 `applyClone` 把载入的任务整理成新任务(清空 id 和子任务依赖、名称加后缀); 不需要后端改动。
- **导出导入**: 逻辑在 `internal/service/transfer.go`(`ExportTasks` / `ImportTasks`), 路由 `GET /api/task/export`、`POST /api/task/import`(`dry_run=1` 只预览)。文件格式 `format=gocron2-export, version=1`: 不使用数据库 ID, 主机用名称、子任务用文件内 `key`、通知接收者用邮箱/频道名引用, 导入时重新映射。**修改任务字段时要同步 `ExportTask` 和 `validateImportTask`**。通知设置属于系统设置, 只有超级管理员能导入/导出 SMTP 密码。格式不兼容的改动要提高 `ExportVersion`。
- **节点状态**: `GET /api/host/status`(所有登录用户), `service.CheckHosts` 并发检测并缓存 8 秒, 增删改节点后调用 `service.InvalidateHostStatus()`。检测用 `grpcpool.Pool.Probe`(gRPC 标准 health 服务, 节点端在 `server.Start` 注册)。前端组件 `components/nodeStatus.vue`(点阵布局表 `LAYOUTS` 参照麻将筒子, 最多 3x3)。
