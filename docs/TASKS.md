# 任务清单 (TASKS)

> 本文件记录本次现代化改造的所有任务与进度。原始代码备份:`../gocron2_original_backup.tar.gz`(项目上一级目录)。
> 问题的详细分析见 [ANALYSIS.md](ANALYSIS.md)。

状态: `[ ]` 未开始 · `[~]` 进行中 · `[x]` 完成

## 阶段 A — 基础设施 / 依赖现代化

- [x] **T01** 重置 `go.mod`(Go 版本、模块依赖),改用 `embed` 取代 `statik`
- [x] **T02** `logger`:seelog → 标准库 `log/slog` + lumberjack 日志轮转;配置日志不再输出密码
- [x] **T03** `utils`:修复 `ExecShell`(nil 指针 / goroutine 泄漏 / 无 bash)、mahonia → `x/text`、输出截断、`net/context` → `context`
- [x] **T04** `setting`/`app`:`ioutil` 清理、ini.v1 升级、配置校验

## 阶段 B — 数据库(SQLite / MySQL / PostgreSQL)

- [x] **T05** `go-xorm/xorm` → `xorm.io/xorm`
- [x] **T06** 驱动:SQLite 改用纯 Go `modernc.org/sqlite`(无需 CGO);MySQL 驱动升级;PostgreSQL 驱动升级
- [x] **T07** 修复 SQLite 问题:DSN、路径、WAL + busy_timeout、`TRUNCATE`、安装流程
- [x] **T08** 修复 MySQL 专有 SQL:`FIND_IN_SET`、`dependency_task_id > 0`、`ALTER TABLE` 迁移、`GROUP BY` 兼容 PG
- [x] **T09** 用户密码 MD5+salt → bcrypt(兼容旧密码,登录时自动升级)
- [x] **T10** 字段修复:`login_log.ip` 长度、`ChildrenExist` 逻辑、`upgradeFor163/155/150` 的缺陷

## 阶段 C — RPC / 通知 / 调度

- [x] **T11** gRPC + protobuf 升级并重新生成 `task.pb.go`;`grpc.NewClient`;IPv6 地址处理
- [x] **T12** `notify`:gomail → `wneessen/go-mail`;Slack/Webhook 用 `encoding/json` 拼装;模板转义修复
- [x] **T13** `httpclient`:限制响应大小、Content-Type 规范
- [x] **T14** `service`:cron → `robfig/cron/v3`;panic 视为失败;`Multi` 竞态;无效协议空指针

## 阶段 D — Web

- [x] **T15** macaron → `gin`;路由、表单绑定、统一 JSON 响应;静态资源 `embed`
- [x] **T16** 安全:不再信任可伪造的 `X-Real-IP`、角色鉴权(超级管理员/管理员/普通用户)、JWT v5、API 签名
- [x] **T17** 前端:安装页对 SQLite 友好;依赖升级并确认能构建

## 阶段 E — 入口 / 构建 / 文档

- [x] **T18** `cmd/*`:urfave/cli v3、移除 goutil、优雅退出
- [x] **T19** `makefile` / `Dockerfile` / CI / `package.sh` 更新(不再依赖 statik,CGO_ENABLED=0 可用)
- [x] **T20** 测试:单元测试 + SQLite 端到端冒烟 + PostgreSQL、MySQL 真实服务器验证(均通过)
- [x] **T21** 文档:`AGENTS.md`、`README.md`、`CHANGELOG.md`
- [x] **T22** cron 强制 6 段 + Cron 助手(后端预览接口 + 前端组件, 已在真实浏览器里验证)
- [x] **T23** 任务列表内弹窗查看日志/结果 + 节点实时日志(gRPC 流式, 已在真实浏览器验证)
- [x] **T24** 任务列表页调整(列宽、按钮顺序、最后执行时间/结果)+ N+1 查询优化 + 可选日志自动清理
- [x] **T25** 克隆任务 / 任务导出导入(预览 + 确认)/ 顶部节点在线指示灯(已在真实浏览器验证)
