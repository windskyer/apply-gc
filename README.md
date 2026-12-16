# GC 礼品卡商店

Go + MySQL，微信付款，自己的 Telegram Bot 确认到账后发卡，Resend 发邮件。

## 部署流程

服务器需安装 Docker Compose、Make、OpenSSL，并有 MySQL 8.0.16+。

### 1. 创建数据库（只做一次）

用 MySQL 管理员登录，执行以下 SQL。将示例密码换成自己的密码，下一步填入 `.env`。

```sql
CREATE DATABASE IF NOT EXISTS applygc CHARACTER SET utf8mb4 COLLATE utf8mb4_bin;
CREATE USER 'applygc'@'localhost' IDENTIFIED BY '换成自己的数据库密码';
GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, REFERENCES, ALTER ON applygc.* TO 'applygc'@'localhost';
```

账号已存在就跳过 `CREATE USER`，使用现有密码。应用默认连接本机 MySQL。

### 2. 填写配置

在项目目录执行：

```sh
make init
```

只需编辑 **`.env`**：

```dotenv
MYSQL_PASSWORD='上一步的数据库密码'
TG_BOT_TOKEN=自己的礼品卡Bot的Token
TG_CHAT_ID=接收订单通知的会话ID
TG_ADMIN_IDS=允许确认收款的用户ID
RESEND_API_KEY=novel-tts使用的ResendKey
RESEND_FROM_EMAIL="GC <noreply@flftuu.com>"
```

Telegram Bot 在 `@BotFather` 用 `/newbot` 创建。先打开新 Bot 点击 Start；私聊通知时，`TG_CHAT_ID` 和 `TG_ADMIN_IDS` 都填自己的用户 ID。群通知则将 Bot 加入群，`TG_CHAT_ID` 填群 ID，`TG_ADMIN_IDS` 仍填操作人的用户 ID，多人用逗号分隔。

Bot 由本服务直接接收消息，无需 Webhook 或修改 novel-tts。其余配置保留默认；MySQL 不在本机时再修改地址和端口。自动生成的两个密钥不要改，备份好 `.env`。

### 3. 启动

```sh
make deploy
make status
make logs
```

部署命令会自动构建镜像、建表、启动和检查健康。

**当前按商品配置收款码的功能仍未完成，完成前不要开放真实付款。**

### 4. 配置域名和商品

将 `deploy/nginx/gc.conf` 放到现有 Nginx 的 `tts.conf` 同目录，确保 `gc.flftuu.com` 的 DNS、证书和 FRP 8080 转发就绪，检查 Nginx 配置后重载。

在自己的电脑建立后台访问隧道：

```sh
ssh -N -L 18080:127.0.0.1:8080 用户名@服务器
```

打开 `http://127.0.0.1:18080/admin.html`，输入 `.env` 中的 `ADMIN_TOKEN`，添加商品和库存。售价单位是人民币分，卡密一行一个。

## 以后怎么用

- 更新代码或收款图片：`make deploy`。
- 只修改 `.env`：`docker compose up -d --force-recreate api`。
- 看日志：`make logs`；看状态：`make status`；停止：`make stop`。
- 买家点「我已付款」后，在 Telegram 核实微信到账，再点「确认收款」发卡。
- 未付款订单 30 分钟后释放库存；待核实订单需人工处理。

数据库和 `.env` 都要备份，丢失卡密加密密钥就无法解密库存。首次上线先用测试商品完整验证付款通知、发卡和邮件。
