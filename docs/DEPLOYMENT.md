# 生产部署流程

本流程面向与 novel-tts 同一台 Linux 服务器，使用现有 MySQL、Telegram Bot 和通知会话。本项目没有独立数据库容器。部署文件已经准备好，域名已设置为 `gc.flftuu.com`，执行命令前确认服务器路径和私密配置已就绪。

## 1. 准备服务器

需要 Docker Engine、Compose v2、Make、现有 Nginx / FRP、curl、OpenSSL，以及备份用的 MySQL 8 客户端（`mysql`、`mysqldump`）。确认命令可用：

```sh
docker compose version
docker info
nginx -v
mysql --version
```

将 `gc.flftuu.com` 的 A / AAAA 解析指向服务器。若没有 IPv6 服务，不配置 AAAA。公网接入沿用现有 Nginx / FRP 拓扑，MySQL 3306 和应用 8080 保持内部访问。确认 8080 未被已有服务占用，冲突时按配置文档同步修改端口。

将源码放到 `/opt/apply-gc`（后续命令假定此路径），使用有权访问 Docker 的部署账号。保留每次部署的源码提交 / 压缩包版本；项目尚未建立 Git 仓库时也应保存可追溯的版本。

```sh
cd /opt/apply-gc
make init
```

## 2. 创建独立 MySQL 库

用数据库管理员身份连接现有 MySQL，确认版本至少 8.0.16，然后执行：

```sql
SELECT VERSION();
CREATE DATABASE applygc CHARACTER SET utf8mb4 COLLATE utf8mb4_bin;
CREATE USER 'applygc'@'localhost' IDENTIFIED BY 'REPLACE_WITH_STRONG_PASSWORD';
GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, REFERENCES ON applygc.* TO 'applygc'@'localhost';
```

用户 host 需匹配应用实际连接来源；如果 MySQL 的账号匹配策略不将本机 TCP 映射到 localhost，可按实际来源创建 `127.0.0.1` 用户。不要将用户 host 随意改成 `%`。本项目不会创建数据库，也不会读写 novel-tts 的业务表。

初始建表需要 CREATE / REFERENCES；后续只读写业务数据时可以撤回这两个权限，未来需要建表时临时授予。当前迁移不会升级已有表结构。

## 3. 配置应用

编辑 `.env`，按 [配置说明](CONFIGURATION.md) 填写真实值。特别检查：

- `MYSQL_*` 指向新建的 `applygc` 库。
- `CARD_ENCRYPTION_KEY`、`ADMIN_TOKEN`、`GC_CALLBACK_SECRET` 分别使用独立随机值（`make init` 已自动生成）。
- `TG_*` 复用现有 Bot / 会话，管理员 ID 为允许操作的用户 ID。
- Resend 配置 `RESEND_API_KEY` 和已验证域名的 `RESEND_FROM_EMAIL`。
- `LISTEN_ADDR=127.0.0.1:8080`，本机 Nginx 代理时配置回环可信 CIDR。

将真实微信收款码放在 `web/qr.jpg`，先在手机上核对收款人和金额设置。当前支付页使用同一张图片，应使用可按订单金额付款的通用收款码；不要给不同售价共用金额不匹配的固定金额码。

## 4. 发布服务

```sh
cd /opt/apply-gc
make deploy VERSION=v0.1.0
curl --fail --silent --show-error http://127.0.0.1:8080/healthz
APP_VERSION=v0.1.0 docker compose ps
```

发布脚本构建 `apply-gc:v0.1.0`，检查配置，执行 `./api -migrate`，启动服务并等待健康检查。成功后发布脚本自动将 `.env` 中 `APP_VERSION` 更新为 `v0.1.0`，后续运维命令使用该版本。

健康检查只证明服务和数据库连接可用，不验证收款、邮件、卡密解密及 Bot 接入。脚本不会自动修改 Nginx 或 novel-tts。失败排查见运维手册。

## 5. 接入共享 Telegram

按 [接入步骤](../integrations/README.md)复制模块并给 novel-tts 增加分流。两项目同机且使用 host 网络时，在 novel-tts 的运行环境加入：

```dotenv
GC_CALLBACK_URL=http://127.0.0.1:8080/internal/telegram/callback
GC_CALLBACK_SECRET=与礼品卡应用相同的独立随机值
```

如果 novel-tts 通过 Docker 镜像运行，复制 Python 文件到源码后还需重建并重新创建对应 backend 服务；仅 `restart` 不会将新源码打包进旧镜像。按 novel-tts 自己的发布流程操作，确认原有支付仍然可用。

不要给礼品卡应用注册 Webhook。Bot 唯一 Webhook 继续由 novel-tts 持有。服务器需要能向 `api.telegram.org:443` 发起连接，两服务时间保持同步。

## 6. 配置 Nginx 与 FRP

沿用已有 `tts.conf` 的接入方式，不另起 443 监听或单独申请证书：

```text
现有公网入口 → Nginx 127.0.0.1:9443（gc.flftuu.com）
             → frps:8080 → 应用机器 127.0.0.1:8080
```

完整配置为 [`deploy/nginx/gc.conf`](../deploy/nginx/gc.conf)，直接放入与 `tts.conf` 相同的 `/data/web_blog/nginx/conf/` 目录。`production.conf.example` 是该文件的兼容链接，不要重复安装两份。配置不依赖 snippets。

1. 在现有 FRP 配置中，为礼品卡增加独立转发，确保 `frps:8080` 可以到达应用；不要覆盖小说已有的 8000 / 3000 端口转发。FRP 客户端示意（仅为新增代理项，合并进已有客户端配置）：

```toml
[[proxies]]
name = "apply-gc"
type = "tcp"
localIP = "127.0.0.1"
localPort = 8080
remotePort = 8080
```

如果已有相同 remotePort，需选择空闲端口并同步修改 `gc.conf` 的 upstream。frps 的 8080 只应供 Nginx 所在网络访问，不开放为绕过 Nginx 的公网业务入口。

2. 确认证书 `/etc/letsencrypt/live/flftuu.com/` 覆盖 `gc.flftuu.com`（例如包含 `*.flftuu.com` 的证书），并已挂载进 Nginx 容器。仅凭证书目录名不能判断域名覆盖范围。证书续期继续使用现有管理流程。
3. 确认现有公网入口允许 `gc.flftuu.com` 到达 9443，DNS 指向现有入口。应用只有一个 Go upstream，前台与 API 都走 `gc_backend`。
4. 复制文件（从应用源码目录执行，若不在同机请安全传输该文件）：

```sh
cp deploy/nginx/gc.conf /data/web_blog/nginx/conf/gc.conf
```

5. 在现有 Nginx 容器执行 `nginx -t`，通过后执行 `nginx -s reload`。例如在已有 Nginx Compose 目录中，服务名为 `nginx` 时：

```sh
docker compose exec -T nginx nginx -t
docker compose exec -T nginx nginx -s reload
```

该配置使用与现有站点相同的 `main` 日志格式，Nginx 容器需能解析 `frps` 并访问其 8080 端口。模板不额外创建 HTTP 跳转，沿用现有公网入口规则。

后台、`/healthz` 和 `/internal/` 仍对公网返回 404。novel-tts 在应用机器上直接访问 localhost 回调，后台通过应用机器 SSH 隧道访问。FRP 客户端若在同机转发，Go 看到的是回环连接，保留回环可信代理即可；若跨机器转发，应仅将实际可信代理来源加入 `TRUSTED_PROXY_CIDRS`。

旧 `http.conf.example` / `proxy.conf.example` 是独立 Nginx 部署的参考文件，本接入方式不使用它们，也不要额外加载旧 HTTPS 配置。

## 7. 管理后台和上线验收

在自己电脑建立 SSH 隧道：

```sh
ssh -N -L 18080:127.0.0.1:8080 deploy-user@your-server
```

访问 `http://127.0.0.1:18080/admin.html`，输入 `ADMIN_TOKEN`。创建商品（售价单位为分），导入少量库存；正式卡密不要作为测试数据。

公网启用前用专门测试商品和测试卡密走一遍：

1. HTTPS 首页、商品、收款码正常；账号适用地区、交付时间及售后联系方式已填写清楚。
2. 下单金额由服务端决定，缺货不能下单，刷新可继续查看订单。
3. 点击「我已付款」后 TG 收到礼品卡通知，订单仍未交付。
4. 人工核对收款后确认，订单页可取卡，邮件收到同一卡密。
5. 重复确认不会重复分配；「未收到款」会释放预留库存。
6. 邮箱验证码可查询订单，旧访问凭证在查询验证后失效。
7. 未付款订单超过 30 分钟后自动释放库存；待核实订单不会超时释放。
8. novel-tts 原有支付按钮仍能正常处理。
9. 公网访问 `/admin.html`、`/api/admin/orders`、`/internal/telegram/callback`、`/healthz` 返回 404；SSH 隧道内后台可用。
10. 已建立数据库及卡密密钥的独立备份，并在测试库验证恢复。

确认这些结果后再开启正式商品。退款、晚付款、待核实超时等异常目前需要人工处理；不要把关闭订单或改数据库状态当成实际退款。
