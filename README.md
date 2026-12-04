# gocron2

定时任务管理系统

## 项目简介

使用 Go 语言开发的轻量级定时任务集中调度和管理系统, 用于替代 Linux-crontab。

原项目 [https://github.com/ouqiang/gocron](https://github.com/ouqiang/gocron) 的作者不更新了, 本项目基于 [up9cloud/gocron2](https://github.com/up9cloud/gocron2) 继续维护。
详细的改动与问题分析见 [docs/ANALYSIS.md](docs/ANALYSIS.md), 开发/维护说明见 [AGENTS.md](AGENTS.md)。

## 功能特性

- Web界面管理定时任务
- crontab时间表达式, 精确到秒, **必须 6 段: `秒 分 时 日 月 周`**(例如每天 9 点整 `0 0 9 * * *`); 任务编辑页自带 Cron 助手(在线生成、校验、预览下次执行时间)
- 任务执行失败可重试
- 任务执行超时, 强制结束
- 任务依赖配置, A任务完成后再执行B任务
- 账户权限控制(普通用户 / 管理员 / 超级管理员)
- 任务类型
  - shell任务
  > 在任务节点上执行shell命令, 支持任务同时在多个节点上运行
  - HTTP任务
  > 访问指定的URL地址, 由调度器直接执行, 不依赖任务节点
- 查看任务执行结果日志: 任务列表里弹窗查看, **shell 任务执行期间实时显示输出**(节点流式推送)
- 任务执行结果通知, 支持邮件、Slack、Webhook
- **数据库: SQLite(单机版, 零依赖) / MySQL / PostgreSQL**

## 截图

![列表](./assets/screenshot/task.png)

![日志](./assets/screenshot/task-log.png)

![节点](./assets/screenshot/node.png)

![webhook](./assets/screenshot/webhook.png)

## 流程图

![流程图](./assets/screenshot/scheduler.png)

## 支持平台

> Windows、Linux、Mac OS

## 环境要求

- 运行: 无。默认使用 SQLite, 不需要安装任何数据库(也不需要 CGO)。要用 MySQL / PostgreSQL 时准备好对应的库即可。
- 从源码构建: Go 1.26+; 构建前端还需要 Node.js 20+。

## 安装

### 二进制安装

- 解压压缩包
- `cd 解压目录`
- 启动
  - 调度器启动
    - Windows: `gocron2.exe web`
    - Linux、Mac OS:  `./gocron2 web`
  - 任务节点启动, 默认监听 0.0.0.0:5921
    - Windows:  `gocron2-node.exe`
    - Linux、Mac OS:  `./gocron2-node`
- 浏览器访问 `http://localhost:5920`, 按页面提示安装(**单机使用请选择 SQLite**, 只需填一个数据库文件名)

> ⚠️ 任务节点默认没有认证: 任何能连上 5921 端口的人都能在节点上执行命令。只在可信内网使用, 或用 `-enable-tls` 启用双向 TLS。

### 源码安装

```bash
git clone <本仓库>
cd web/vue && npm install && npm run build && cd ../..   # 构建前端
cp -r web/vue/dist/* web/public/                          # 前端内嵌进二进制
go build -o bin/gocron2 ./cmd/gocron2
go build -o bin/gocron2-node ./cmd/gocron2-node
./bin/gocron2-node &
./bin/gocron2 web
```

有 `make` 时: `make build-vue && make build`。Windows 下没有 make 就按上面的命令手动执行。

### docker

```bash
docker compose up --build      # 默认 SQLite, 安装页面选 SQLite 即可
```

配置: /app/conf/app.ini (SQLite 数据库文件也在 conf 目录), 日志: /app/log/cron.log。`conf` 与 `log` 已声明为卷。

## 配置(conf/app.ini)

安装完成后自动生成, 常用项:

| 配置项 | 说明 |
|--------|------|
| `db.engine` | `sqlite3` / `mysql` / `postgres` |
| `allow_ips` | 允许访问的客户端 IP 或 CIDR(逗号分隔), 空表示不限制 |
| `allow_localhost_bypass` | `true` 时, 本机直接访问免登录(视为超级管理员)。仅限单机可信环境 |
| `trusted_proxies` | 前面有 nginx 等反向代理时, 填写代理的 IP/CIDR, 这样 `allow_ips`、登录日志才能拿到真实客户端 IP。**不填则不采信 X-Forwarded-For / X-Real-IP** |
| `api.key` / `api.secret` / `api.sign.enable` | `/api/v1/*` 外部调用接口的签名认证 |
| `enable_tls`、`ca_file`、`cert_file`、`key_file` | 调度器连接节点使用 TLS |
| `concurrency.queue` | 同时运行的任务数上限 |
| `log.retention_days` | 任务日志保留天数, 超过的每 6 小时自动清理一次; `0`(默认)表示不自动清理。生产环境建议设置, 例如 `30` |

环境变量 `GOCRON2_HOME` 可指定应用目录(`conf/`、`log/` 所在位置)。

## 命令

- gocron2
  - -v 查看版本
- gocron2 web
  - --host 默认0.0.0.0
  - -p 端口, 指定端口, 默认5920
  - -e 指定运行环境, dev|test|prod, dev模式下可查看更多日志信息, 默认prod
  - -h 查看帮助
- gocron2-node
  - -allow-root *nix平台允许以root用户运行
  - -s ip:port 监听地址
  - -enable-tls 开启TLS
  - -ca-file   CA证书文件
  - -cert-file 证书文件
  - -key-file  私钥文件
  - -log-level 日志级别 debug|info|warn|error
  - -h 查看帮助
  - -v 查看版本

## 从旧版本升级

直接替换二进制并启动即可, 程序会自动执行数据库升级(v1.7.0 会把 `user.password`、`login_log.ip` 列加宽)。
旧用户的密码仍可正常登录, 登录成功后自动升级为 bcrypt。升级前请备份数据库。

行为变化(安全加固, 详见 CHANGELOG): 管理员(非超级管理员)不再能访问用户管理与系统设置接口;
`X-Real-IP`/`X-Forwarded-For` 默认不再被信任。

## 开发

- 安装 Go 1.26+, Node.js (Npm)
- 启动 gocron2, gocron2-node: `go run ./cmd/gocron2-node -allow-root` 与 `go run ./cmd/gocron2 web -e dev`
- 启动前端热更新: `cd web/vue && npm run dev`
  - API请求默认会转发给 `localhost:5920`, 若要代理到远端服务器, 需新增 `web/vue/.secret.config.js` 文件加参数, 详阅 `web/vue/vite.config.js`
- 测试: `go test ./...`
- 更多说明见 [AGENTS.md](AGENTS.md)

## 發布

- edit CHANGELOG.md
- edit `AppVersion` in `cmd/gocron2/main.go`
- git commit
- git tag vx.x.x
- git push && git push --tags
- wait for github action

## TODO

- [ ] Move readme commands intro to cli
- [ ] merge `https://github.com/peng49/gocron`
- [ ] Fix or remove super admin logic
- [ ] 节点端认证(token)
- [x] Support sqlite3
- [x] 版本升级
- [x] 批量开启、关闭、删除任务
- [x] 调度器与任务节点通信支持https
- [x] 任务分组
- [x] 多用户
- [x] 权限控制

## 程序使用的组件

- Web框架 [Gin](https://gin-gonic.com/)
- 定时任务调度 [robfig/cron](https://github.com/robfig/cron)
- ORM [xorm](https://xorm.io)
- 数据库驱动 [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) / [go-sql-driver/mysql](https://github.com/go-sql-driver/mysql) / [pgx](https://github.com/jackc/pgx)
- UI框架 [Element Plus](https://element-plus.org)
- RPC框架 [gRPC](https://github.com/grpc/grpc)

## Credits

- `https://github.com/ouqiang/gocron/pull/375`
- `https://github.com/gaowei-space/gocron`
- `https://github.com/ghostong/gocron.git`
