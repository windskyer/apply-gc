# 生产部署流程

本流程面向与 novel-tts 同一台 Linux 服务器，使用现有 MySQL、Telegram Bot 和通知会话。本项目没有独立数据库容器。部署文件已经准备好，执行生产命令前需替换域名、密码和路径。

## 1. 准备服务器

需要 Docker Engine、Compose v2、Make、Nginx、Certbot、curl、OpenSSL，以及备份用的 MySQL 8 客户端（`mysql`、`mysqldump`）。确认命令可用：

```sh
docker compose version
docker info
nginx -v
certbot --version
mysql --version
```

准备域名 A / AAAA 解析指向服务器。若没有 IPv6 服务，不配置 AAAA。Nginx 模板默认仅监听 IPv4；使用 IPv6 时同步增加对应 listen。公网开放 80、443 和你实际使用的 SSH 端口，MySQL 3306 和应用 8080 保持内部访问。确认 8080 未被已有服务占用，冲突时按配置文档同步修改端口。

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
- SMTP 使用支持 STARTTLS 的端口（通常为 587），配置允许使用的发件地址。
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

## 6. 配置 HTTPS

以下步骤假设 Nginx 已运行，`/etc/nginx/conf.d/*.conf` 被包含在 `http` 上下文中。模板域名 `gift.example.com` 必须全部替换为实际域名；如果使用站点管理工具，应放到该工具指定的配置位置，避免同名 server 冲突。

首次签发证书，先安装只提供 ACME 验证的 HTTP 模板：

```sh
sudo mkdir -p /var/www/acme /etc/nginx/snippets
sudo cp deploy/nginx/http.conf.example /etc/nginx/conf.d/apply-gc.conf
# 编辑 server_name，设置实际域名。
sudo nginx -t
sudo systemctl reload nginx
sudo certbot certonly --webroot -w /var/www/acme -d gift.example.com
```

证书申请成功后安装 HTTPS 配置：

```sh
sudo cp deploy/nginx/proxy.conf.example /etc/nginx/snippets/apply-gc-proxy.conf
sudo cp deploy/nginx/production.conf.example /etc/nginx/conf.d/apply-gc.conf
# 编辑全部域名及证书路径，端口需与 LISTEN_ADDR 一致。
sudo nginx -t
sudo systemctl reload nginx
sudo certbot renew --dry-run
```

确认服务器已有证书自动续期任务，并在续期成功后 reload Nginx；可在 `/etc/letsencrypt/renewal-hooks/deploy/` 放置可执行脚本运行 `nginx -t && systemctl reload nginx`。已有统一证书系统时使用它管理证书，不重复创建续期任务。

模板屏蔽公网管理入口、内部回调及健康接口。不要为了让 TG 转发可用而开放 `/internal/`，转发使用 localhost。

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
