# Apple 美区礼品卡商店

站点域名：**https://gc.flftuu.com**（上线地址）。

第三方 Apple 美区礼品卡购买服务。Go 提供接口和页面，MySQL 保存商品、订单与加密卡密；微信收款码收款，管理员通过共享的 Telegram Bot 确认到账后自动发卡。

## 文档导航

| 文档 | 内容 |
|---|---|
| [生产部署](docs/DEPLOYMENT.md) | MySQL 初始化、环境配置、HTTPS、发布和上线验收 |
| [配置说明](docs/CONFIGURATION.md) | 环境变量、端口、密钥、邮件及代理配置 |
| [运维手册](docs/OPERATIONS.md) | 升级、回滚、备份恢复、监控及故障处理 |
| [Telegram 接入](integrations/README.md) | 与 novel-tts 共用 Bot 的回调分流 |
| [部署文件](deploy/README.md) | Nginx 模板、预检、发布与备份脚本 |

## 实际技术栈

- Go 1.25，标准库 HTTP 服务、database/sql、MySQL 驱动。
- MySQL 8.0.16+ / 8.4，InnoDB 事务、行锁和唯一约束。
- HTML / CSS / JavaScript 响应式前台与后台，由 Go 同源托管。
- Docker Compose host 网络，连接已有 MySQL，部署方式与 novel-tts 一致。
- PostgreSQL、Next.js、Gin、sqlc、goose 均未用于当前实现。

## 交易流程

选择面额和数量 → 邮箱下单 → 预留库存 → 微信付款 → 点击「我已付款」 → 管理员核对实际到账 → 确认收款 → 页面取卡及邮件交付。

用户提交付款通知不会自动确认到账。未提交付款的订单 30 分钟后由定时任务释放库存；待核实订单保留库存，必须人工处理。重复收款确认不会重复发卡。

## 快速启动

需要 Linux、Docker Engine + Compose v2、Make、OpenSSL、已有 MySQL、专用数据库账号。完整公网部署请按[生产部署](docs/DEPLOYMENT.md)执行。

```sh
make init
# 编辑 .env：填写 MySQL、TG、Resend；三个密钥已自动生成。
# 放入收款码 web/qr.jpg，先创建独立 applygc 数据库和账号。
make deploy
```

查看日志用 `make logs`，查看状态用 `make status`，停止用 `make stop`。`make help` 查看全部命令；指定发布版本用 `make deploy VERSION=v0.1.0`。

服务默认仅监听 `127.0.0.1:8080`。打开 `http://127.0.0.1:8080/admin.html` 创建商品、导入库存，售价单位是人民币分。不要把 `.env` 当作 shell 脚本执行。

## 项目目录

```text
compose.yaml                 服务部署与镜像版本
server/cmd/api/              API、任务处理与命令入口
server/internal/database/    MySQL 连接配置
server/migrations/           内嵌初始建表脚本
web/                         购买页和管理页
integrations/                novel-tts 回调分流模块
deploy/                      Nginx 模板和部署脚本
docs/                        部署、配置和运维文档
```

## 本地开发与测试

环境变量通过 IDE 或进程管理工具注入，进入 `server/` 后执行：

```sh
go run ./cmd/api -migrate
go run ./cmd/api
```

另一个终端执行健康检查：`go run ./cmd/api -healthcheck`。

```sh
cd server
go test -race ./...
go vet ./...
```

MySQL 集成测试需要单独的测试服务器账号，具有创建、删除测试数据库权限：

```sh
TEST_MYSQL_DSN='测试用户:密码@tcp(127.0.0.1:3306)/' go test ./... -run TestPurchaseTransaction -v
```

测试会创建随机 `test_*` 库并在结束后删除。未设置 `TEST_MYSQL_DSN` 时跳过，不能据此认为真实数据库联调已通过。系统若全局设置了 Go 交叉编译目标，运行测试时应使用本机 GOOS / GOARCH。

前端检查：`node --check web/app.js`、`node --check web/admin.js`。

部署脚本离线测试（使用模拟 Docker / MySQL，不接触真实服务）：

```sh
python3 -m unittest discover -s deploy/tests -v
```

Nginx 配置 [gc.conf](deploy/nginx/gc.conf) 已按现有 9443 / FRP 拓扑配置 `gc.flftuu.com`，安装后运行 `nginx -t` 验证；离线测试不能代替真实服务器配置加载。

## 当前边界

已实现商品管理、库存加密导入、下单预留、人工确认、自动发卡、邮件交付、邮箱验证码查询和任务重试。数据库中只保存订单访问凭证摘要；卡密使用 AES-256-GCM 加密。

尚未实现退款记录、补货订单、超时付款补确认、后台多账号及二次验证。Telegram 处理后原消息暂不自动更新。生产环境首次启用前，需要完成真实 MySQL、Resend、微信收款和 Telegram 的端到端验收。

初始 `-migrate` 只创建缺失的表，不升级已有表结构，不迁移旧 PostgreSQL 数据。数据库和卡密加密密钥必须独立备份。
