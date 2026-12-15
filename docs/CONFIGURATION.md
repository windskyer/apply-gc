# 配置说明

配置模板是根目录 `.env.example`。Compose 同时读取它用于变量插值，并将 `.env` 注入容器；Go 进程本身不会读取 dotenv 文件。改动后用 `docker compose up -d --force-recreate api` 重建容器，单纯 `restart` 不会重新注入配置。

用单引号包裹含 `$`、`#` 的密码，例如 `MYSQL_PASSWORD='实际密码'`。不要执行 `source .env`，不要把完整 `docker compose config` 输出贴到日志或工单；该输出可能展开密钥。验证配置使用 `docker compose config --quiet`。

## 环境变量

| 变量 | 默认 / 要求 | 说明 |
|---|---|---|
| `APP_IMAGE` | `apply-gc` | 本地镜像名，也可填写私有仓库镜像路径 |
| `APP_VERSION` | `local` | 镜像标签；发布脚本参数优先，成功后自动将实际版本记入 `.env` |
| `LISTEN_ADDR` | `127.0.0.1:8080` | HTTP 监听地址；生产保持回环地址，通过 Nginx 访问 |
| `TRUSTED_PROXY_CIDRS` | 代码默认为空；模板配置本机回环 | 仅这些代理的 `X-Real-IP` 参与客户端限流；没有代理时留空 |
| `MYSQL_HOST` | `127.0.0.1` | 现有 MySQL 地址 |
| `MYSQL_PORT` | `3306` | MySQL 端口 |
| `MYSQL_DATABASE` | `applygc` | 独立业务库 |
| `MYSQL_USER` | `applygc` | 专用账号 |
| `MYSQL_PASSWORD` | 必填 | 数据库密码 |
| `MYSQL_TLS` | 空 | 远程 MySQL 建议 `true`，校验服务器证书和主机名；本机连接可留空 |
| `CARD_ENCRYPTION_KEY` | 必填，64 位十六进制 | AES-256-GCM 密钥，丢失后卡密无法解密 |
| `ADMIN_TOKEN` | 必填，至少 32 字符 | 管理页面与管理 API 的 Bearer 凭证 |
| `GC_CALLBACK_SECRET` | 必填，至少 32 字符 | 与 novel-tts 转发模块一致的 HMAC 密钥 |
| `TG_BOT_TOKEN` | 上线必填 | 与 novel-tts 共用现有 Bot |
| `TG_CHAT_ID` | 上线必填 | 与小说项目相同的通知会话 ID，群聊可能为负数 |
| `TG_ADMIN_IDS` | 上线必填 | 允许确认收款的用户 ID，逗号分隔；不是群 ID 或用户名 |
| `SMTP_HOST` | 上线必填 | 邮件服务器 |
| `SMTP_PORT` | `587` | 当前实现要求 STARTTLS，不支持 465 隐式 TLS |
| `SMTP_USER` | 由服务商决定 | SMTP 登录名 |
| `SMTP_PASSWORD` | 由服务商决定 | SMTP 密码 / 应用专用密码 |
| `SMTP_FROM` | 上线必填 | 服务商允许发送的邮箱地址 |

Go 驱动负责构造 MySQL DSN，不需要 `DATABASE_URL`。数据库连接强制 UTC 会话时区，时间解析为 UTC，页面显示北京时间。连接池最多 20 个打开连接、5 个空闲连接，连接最大生命周期 3 分钟。

## 密钥与文件

分别运行三次 `openssl rand -hex 32`，生成卡密密钥、管理员凭证、回调密钥，不要共用。`.env` 权限保持 600。密钥和值应从服务器或密码管理器读取，不粘贴进代码仓库。

`CARD_ENCRYPTION_KEY` 目前没有自动轮换功能。直接更换会导致现有库存无法解密；只能在完成专门的重加密迁移后切换。更换 `GC_CALLBACK_SECRET` 时，两服务必须一起更新并重新部署。更换 Bot Token 后两个项目也需同步更新。

`web/qr.jpg` 是公开收款码，构建时打包进镜像，更换后需要重新构建发布。`.env`、备份、MySQL 凭证文件不应进入镜像。

## 网络与代理

当前生产路径：浏览器 → 现有公网入口 → Nginx `127.0.0.1:9443` → `frps:8080` → 应用机器 `127.0.0.1:8080` → MySQL。novel-tts 直接通过 `http://127.0.0.1:8080/internal/telegram/callback` 转发。

Nginx 必须覆盖 `X-Real-IP`，不能照搬客户端传入值。应用仅信任 `TRUSTED_PROXY_CIDRS` 中的直接连接方。不要设置成 `0.0.0.0/0`。当前限流是单进程内每来源地址、每 POST 路径每分钟 15 次，重启会清零；Nginx 对公网接口另有限流。

修改端口时同步检查 `LISTEN_ADDR`、Nginx `proxy_pass`、novel-tts `GC_CALLBACK_URL`、SSH 隧道和运维命令。容器健康检查自动使用 `LISTEN_ADDR`。

若两个项目不在同一台服务器，本机回环地址不可互通；需另行设置专用网络 / VPN、回调访问限制及 MySQL TLS，不把内部回调直接加入公网 Nginx 配置。

## 复用 novel-tts 邮件凭证

如果小说项目使用 Resend API，可把现有 API Key 作为 `SMTP_PASSWORD`，主机设为 `smtp.resend.com`、端口 `587`、用户名 `resend`，发件地址沿用已验证域名的地址。配置依据 [Resend SMTP 官方说明](https://resend.com/docs/send-with-smtp)。是否能实际发信仍需部署后验证；不会为了验证自动给真实买家发送邮件。
