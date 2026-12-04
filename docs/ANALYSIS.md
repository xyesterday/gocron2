# 项目分析与问题清单

本文档记录对原项目(up9cloud/gocron2 v1.6.6)通读源码后发现的问题、处理方式与当前状态。
任务进度见 [TASKS.md](TASKS.md)。

状态: ✅ 已修复 · ⚠️ 已缓解/需要使用者注意 · 📝 已知限制(未改动)

## 一、SQLite 不可用(用户反馈的已知 Bug)

| # | 根因 | 状态 |
|---|------|------|
| 1 | 使用 `mattn/go-sqlite3`, 必须开启 CGO。`package.sh`、`Dockerfile` 都用 `CGO_ENABLED=0` 编译, 发布版二进制里 SQLite 驱动是空壳, 连接即报错 | ✅ 改用纯 Go 的 `modernc.org/sqlite`, 无需 CGO, 可交叉编译 |
| 2 | 清空日志用 `TRUNCATE TABLE`, SQLite 不支持 | ✅ 按数据库类型分别处理(SQLite `DELETE`, PostgreSQL `TRUNCATE … RESTART IDENTITY`, MySQL `TRUNCATE`) |
| 3 | 没有 `busy_timeout` / WAL, 调度器写日志与界面操作并发时会 `database is locked` | ✅ DSN 中启用 WAL、`busy_timeout=10s`、`_txlock=immediate`, 连接数上限 8 |
| 4 | 数据库文件路径固定拼成 `conf/<名称>`, 填绝对路径会得到 `conf//abs/path` | ✅ 相对路径放 `conf/`, 绝对路径原样使用, 目录自动创建 |
| 5 | 安装表单强制要求主机/端口/用户名, 前端提示"随意填" | ✅ 后端对 SQLite 不再要求这些字段, 安装页对 SQLite 隐藏无关输入, 并默认选择 SQLite |
| 6 | `FIND_IN_SET`、`dependency_task_id > 0`(字符串与数字比较)、`GROUP BY` 依赖 MySQL 宽松模式 | ✅ 全部改为可移植 SQL(见下) |

## 二、MySQL / PostgreSQL 兼容问题

| # | 问题 | 状态 |
|---|------|------|
| 7 | `FIND_IN_SET` 只有 MySQL 有, 检查"子任务是否被占用"在其他库报错 | ✅ 取出后在内存中精确匹配 |
| 8 | `t.dependency_task_id > 0` 在 PostgreSQL 报 `operator does not exist: character varying > integer` | ✅ 改为 `<> ''` |
| 9 | 任务列表 `LEFT JOIN … GROUP BY` + `Total` 把所有任务读进内存再 `len()` | ✅ 主机过滤改子查询, `Total` 使用 `COUNT` |
| 10 | 历史升级脚本全是 MySQL 语法, 且 `UPDATE ? SET …`(表名当占位符)、`upgradeFor150` 在事务里用了另一个连接(死锁)、`upgradeFor163` 成功时不打日志失败时反而打 | ✅ 修正; 1.6.3 及以前版本只存在于 MySQL, 其他数据库跳过这些步骤 |
| 11 | PostgreSQL DSN 写死 `sslmode=disable`, 忽略配置; 密码含特殊字符会破坏 DSN | ✅ 用 `net/url` 构造, 支持 `sslmode`/证书; MySQL 用 `mysql.Config.FormatDSN()` |
| 12 | 登录日志 `ip varchar(15)` 放不下 IPv6, 写入失败(MySQL 严格模式/PG) | ✅ 改为 `varchar(45)`, 升级脚本 v1.7.0 修改老表 |
| 13 | MySQL 默认字符集 `utf8`(3 字节), 任务输出含 emoji 时写入失败 | ✅ 新安装默认 `utf8mb4`(已有安装不改动配置) |
| 14 | `task` 标签统计没有排除已删除任务(软删除) | ✅ |
| 15 | `keepDbAlive` goroutine + `time.Tick` | ✅ 改为 `SetConnMaxIdleTime` |

## 三、安全问题

| # | 问题 | 状态 |
|---|------|------|
| 16 | **登录绕过**: `allow_localhost_bypass` 开启时, 来源 IP 取自 macaron 的 `RemoteAddr()`, 它优先读 `X-Real-IP`/`X-Forwarded-For` 请求头, 外部客户端带上 `X-Real-IP: 127.0.0.1` 即可免登录成为超级管理员; `allow_ips` 白名单同样可被伪造绕过 | ✅ 默认只信任 TCP 对端地址; 新增 `trusted_proxies` 配置, 仅来自这些代理的请求才采信转发头; bypass 仅限"对端是回环且没有任何转发头"的请求 |
| 17 | **越权**: 管理员(1)通过 API 可以创建/修改用户(包括把自己设为超级管理员)、修改系统设置、清空日志; 界面上这些入口只对超级管理员显示 | ✅ 路由按角色分组: 普通用户只读; 管理员管理任务/主机/日志; 超级管理员管理用户和系统设置 |
| 18 | 用户被禁用/删除/降权后, 已签发的 JWT 仍然有效到过期(4 小时), 角色也取自 token | ✅ 每次请求以数据库中的用户状态与角色为准 |
| 19 | 密码是 `MD5(密码+6位盐)` | ✅ 改用 bcrypt; 旧密码仍可登录, 登录成功后自动升级(无需用户重置) |
| 20 | `jwt-go`(dgrijalva, 已停止维护并有 CVE); 解析时不限定签名算法 | ✅ 换 `golang-jwt/jwt/v5`, 限定 HS256 并要求 `exp` |
| 21 | 登录没有暴力破解防护; 用户不存在时不做哈希, 响应时间可判断用户名是否存在 | ✅ 同一 来源IP+用户名 10 分钟内失败 5 次即暂时拒绝; 用户不存在时也做等价哈希 |
| 22 | 启动时把完整配置(含数据库密码)用 `%#v` 写进日志 | ✅ 只输出脱敏摘要 |
| 23 | API 签名只检查时间戳"不能太旧", 未来时间戳永不过期; 签名比较非常量时间 | ✅ 双向 ±30 分钟, `subtle.ConstantTimeCompare` |
| 24 | `/api/v1/*` 通过 API 调用后没有身份, 无法操作其他用户创建的任务 | ✅ 签名验证通过后视为超级管理员 |
| 25 | `RestoreToken` 对 claims 做无检查的类型断言, 畸形 token 会 panic | ✅ |
| 26 | 安装接口未认证(设计如此), 并发请求会同时安装; 表前缀直接拼进 SQL | ✅ 安装加互斥锁; 表前缀限定为字母数字下划线 |
| 27 | gocron2-node 未开启 TLS 时, 任何能访问 5921 端口的人都能在节点上执行任意命令 | ⚠️ 仍是设计如此; 监听非本机地址且未启用 TLS 时启动会输出醒目警告。**请只在可信内网使用, 或启用 `-enable-tls`(双向证书)** |
| 28 | SMTP 密码明文保存在数据库, 且 `GET /system/mail` 原样返回 | ⚠️ 现在只有超级管理员能看到密码; 仍是明文存储(📝) |
| 29 | HTTP 任务会请求任意 URL(含内网地址) | 📝 功能本身如此, 创建任务需要管理员权限 |

## 四、逻辑 Bug

| # | 问题 | 状态 |
|---|------|------|
| 30 | `ExecShell`: 在 goroutine 里 `cmd.CombinedOutput()` 的同时主流程读 `cmd.Process.Pid`, 超时早于进程启动会空指针; 超时后 goroutine 因无人接收而泄漏; 超时时丢弃已有输出 | ✅ 先 `Start` 再等待, 缓冲 channel, `WaitDelay`, 超时后保留已有输出; 输出限制 1MB |
| 31 | Windows 用 `exec.Command("cmd","/C",command)`, Go 会对参数里的引号转义, 带引号的命令失效 | ✅ 使用 `CmdLine: cmd /S /C "…"` |
| 32 | 没有 `/bin/bash` 的精简镜像(alpine)无法执行任务 | ✅ 找不到 bash 时退回 `/bin/sh` |
| 33 | 命令输出含非法 UTF-8(二进制、GBK)时, protobuf 序列化失败, 整个任务报错 | ✅ 节点端替换非法字节; 客户端发送前也清洗命令 |
| 34 | `execJob` 里 handler panic 后 `recover` 返回零值结果(`Err == nil`), 任务被记录为"成功" | ✅ panic 记录为失败 |
| 35 | RPC 客户端 `Exec` 与节点 `Run` 的 panic 同样被当成成功 | ✅ |
| 36 | `multi=0`(不允许并发)的"检查-标记"不是原子操作, 两次触发同时到达会并发执行 | ✅ `LoadOrStore` 原子占位 |
| 37 | 任务关联多台主机时, `hostname varchar(128)` 超长使日志写入失败, 任务**静默不执行** | ✅ 截断并保证日志写入 |
| 38 | `Exec` 直接修改共享的请求对象(`Timeout`), 多主机 goroutine 数据竞争 | ✅ 复制请求 |
| 39 | **新建带子任务的任务永远失败**: `ChildrenExist` 在 `id == 0` 时直接返回 `true` | ✅ |
| 40 | 手动运行遇到不支持的协议时 `go nil()` 崩溃 | ✅ 返回错误 |
| 41 | RPC 任务没有关联主机时"成功"且无输出 | ✅ 明确报错 |
| 42 | `HostForm`/`MailServerForm` 的 `Range(1-65535)` 写法无效, 端口实际没有校验 | ✅ `min=1,max=65535` |
| 43 | 主机保存时不检查被编辑的主机是否存在; 主机地址用 `%s:%d` 拼接, IPv6 错误 | ✅ `net.JoinHostPort` |
| 44 | `RemoveDay`(按天删除日志)限制 1-12 天(复制自"月"的校验) | ✅ 1-365 |
| 45 | 依赖任务页 `total` 与列表使用的过滤条件不一致 | ✅ `DependencyTotal` |
| 46 | `ActiveList` 分页没有 `ORDER BY`, 页间可能重复/遗漏 | ✅ |
| 47 | `Slack`/`Webhook` 手工拼接 JSON, 输出里的 ANSI 控制字符、备注里的引号会让消息体非法; 只转义了部分字段; 只认 200 | ✅ `encoding/json`、全部变量转义、接受 2xx; 重试最后一次失败不再多睡 2 秒并记录日志 |
| 48 | 通知邮件没有收件人时仍尝试发送 | ✅ |
| 49 | `Setting` 更新方法忽略数据库错误, 配置行不存在时更新静默无效; `formatMail` 的 `mailUser` 变量在循环外, 字段残留 | ✅ upsert + 返回错误 |
| 50 | 日志写在相对路径 `log/cron.log`(与工作目录有关), 且从不轮转 | ✅ 写到应用目录下的 `log/`, 50MB 自动轮转 |
| 51 | `parsePort` 把 65535 判为非法 | ✅ |
| 52 | HTTP 任务响应体不限大小, 全部读入内存与数据库 | ✅ 限制 1MB |
| 53 | 退出时只能等所有任务结束, 收到第二次信号也不会强制退出; `TaskCount` 重复调用会 panic | ✅ 优雅退出, 再次 Ctrl+C 强制退出 |
| 54 | 原单元测试 `TestRandNumber` 条件写成 `num <= 0 && num >= 10000`(永远为假) | ✅ 重写测试 |

## 五、过时依赖(已全部升级/替换)

| 原依赖 | 现在 | 说明 |
|--------|------|------|
| `go-xorm/xorm` v0.7.1 | `xorm.io/xorm` v1.4 | 原仓库已归档 |
| `mattn/go-sqlite3` | `modernc.org/sqlite` | 纯 Go, 无需 CGO |
| `lib/pq` v1.1 | `jackc/pgx/v5` | `lib/pq` 官方已进入维护模式 |
| `go-sql-driver/mysql` v1.4.1 | v1.10 | |
| `macaron.v1` 及 binding/gzip/toolbox/inject | `gin-gonic/gin` + `gin-contrib/gzip` + validator | macaron 已停止维护 |
| `dgrijalva/jwt-go` | `golang-jwt/jwt/v5` | 有已知漏洞, 项目已归档 |
| `cihub/seelog`, `logrus` | 标准库 `log/slog` + `lumberjack` | |
| `go-gomail/gomail` | `wneessen/go-mail` | gomail 已停止维护 |
| `grpc` v1.21 / `golang/protobuf` v1.3 | `grpc` v1.85 / `google.golang.org/protobuf` | 重新生成了 pb 代码 |
| `jakecoffman/cron` | `robfig/cron/v3` | 表达式语法保持兼容(秒 分 时 日 月 [周], `@every`) |
| `urfave/cli` v1 | `urfave/cli/v3` | |
| `rakyll/statik` | 标准库 `embed` | 不再需要 `go generate` 与额外工具 |
| `ouqiang/goutil`, `mahonia`, `x/net/context` | 标准库 / `x/text` | |
| 前端 axios 1.7 / element-plus 2.7 / vue 3.4 / vite 5 | 最新 | `npm audit` 0 个漏洞 |

## 六、未处理 / 建议

- ✅ **MySQL 实机验证**: 已在真实 MySQL 服务器上通过全部模型层测试(含 v1.7.0 的 `ALTER … MODIFY`、`TRUNCATE`、软删除、子查询等); PostgreSQL 与 SQLite 同样通过。
- 📝 `GET /api/task/run/:id` 是修改状态的 GET 请求(靠自定义头 `Auth-Token` 认证, 不存在 CSRF 问题), 保留以兼容前端。
- 📝 HTTP 任务只把状态码 200 视为成功(204 等视为失败), 沿用原行为。
- 📝 SMTP 密码明文存储(同上)。

## 七、后续修复

| # | 问题 | 状态 |
|---|------|------|
| 55 | **crontab 输入"有时通过有时不通过"**: 从聊天/文档复制的表达式常夹带肉眼看不见的字符(零宽空格、BOM、全角 `＊` `，`、不换行空格), 解析直接失败; 5 段写法 `0 9 * * *` 会被静默当成"秒 分 时 日 月", 变成每小时第 9 分钟执行 | ✅ 保存时先规范化; **强制正好 6 段**, 不再接受 5 段与 `@every`; 错误提示指出具体哪一段及合法范围; 新增「Cron 助手」(在线生成 + 实时校验 + 各段含义 + 下次执行时间)。已有任务里的 `@every` 仍会被调度, 但重新保存时需改成 6 段 |

## 八、功能改进

| # | 改进 | 状态 |
|---|------|------|
| 56 | 任务日志需要跳转页面查看, 来回切换不便 | ✅ 任务列表里弹窗查看日志、再弹窗查看结果 |
| 57 | 看不到任务是否在跑: 节点只在命令结束后一次性返回输出, 执行中的日志是空的 | ✅ 新增 `RunStream` 流式接口, 输出实时写入日志并在结果窗口自动刷新 |
| 58 | 日志列表每次返回全部 result(最多 1MB/条 × 每页 20 条), 自动刷新时流量很大 | ✅ 列表不再返回 result, 通过详情接口单独获取 |
