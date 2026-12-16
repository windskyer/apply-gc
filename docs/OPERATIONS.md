# 运维手册

以下命令在 `/opt/apply-gc` 执行，默认 `.env` 已记录当前实际 `APP_VERSION`。公网域名为 `gc.flftuu.com`，账号和路径按实际部署环境填写。

## 日常检查

```sh
docker compose ps
docker compose exec -T api ./api -healthcheck
docker compose logs --tail=100 api
curl --fail --silent --show-error http://127.0.0.1:8080/healthz
```

`/healthz` 只检查数据库连通。监控还应包含 HTTPS 可访问性、证书有效期、磁盘空间、备份成功时间、长时间待核实订单、库存余量与发送任务积压。当前没有自动告警服务，可先接入现有服务器监控。

以下只读 SQL 可供人工巡检，使用专用数据库账号执行，不导出卡密：

```sql
SELECT payment_status, delivery_status, COUNT(*) FROM orders GROUP BY payment_status, delivery_status;
SELECT id, created_at FROM orders WHERE payment_status='review' AND created_at < UTC_TIMESTAMP() - INTERVAL 1 HOUR;
SELECT kind, COUNT(*) AS pending, MAX(attempts) AS max_attempts FROM jobs WHERE done=FALSE GROUP BY kind;
SELECT product_id, COUNT(*) AS available FROM gift_cards WHERE order_id IS NULL GROUP BY product_id;
```

TG 通知失败约一分钟后重试，交付邮件失败约五分钟后重试。网络超时可能产生重复通知或邮件，订单确认保持幂等。当前没有任务重试次数上限，需要人工监控积压。

## 更新版本

1. 记录当前源码版本、镜像标签与部署时间，保存当前配置的加密备份。
2. 执行下方数据库备份并确认成功。发布期间不要同时更改商品价格、导入库存或核实订单。
3. 阅读新版本是否包含数据库变更。当前 `-migrate` 只创建初始表，不会升级已有列。
4. 更新源码，使用全新的版本标签发布，不覆盖旧标签：

```sh
make deploy VERSION=v0.1.1
```

5. 成功后脚本自动更新 `.env` 的 `APP_VERSION`，再核对健康、购买页、后台与任务交付。保留旧镜像直到观察完成，不执行会删除回滚镜像的清理命令。

此流程是单实例替换，会有短暂不可用；目前不提供零停机滚动发布。异常时发布脚本返回非零，不会自动恢复旧容器，也不会回滚数据库。

只修改 `.env` 后使用：

```sh
docker compose up -d --force-recreate api
```

只修改收款码或前端文件，需要重新构建并发布新版本。

## 回滚应用

数据库结构未发生不兼容变化时，可以恢复到保留的旧镜像：

```sh
APP_VERSION=v0.1.0 docker compose up -d --no-build api
docker compose exec -T api ./api -healthcheck
```

确认稳定后把 `.env` 中 `APP_VERSION` 改为旧版本，并恢复对应源码版本。启动前确认旧镜像仍存在；若标签配置为私有仓库路径，则需从可信仓库拉取相同版本。

应用回滚不会撤销已发生的付款、发卡或库存变动。不要为了回滚应用而直接恢复整库旧备份；这会丢失新订单，并可能把已经卖出的卡重新标成库存。结构不兼容时先进入维护状态，按该版本专门的迁移回退方案处理。

## 数据库备份

在项目外创建 MySQL 凭证文件，例如 `/etc/apply-gc/mysql-backup.cnf`，只允许备份账号读取：

```ini
[client]
host=127.0.0.1
port=3306
user=applygc_backup
password=REPLACE_WITH_BACKUP_PASSWORD
```

由数据库管理员创建专用账号，授予该库 SELECT、SHOW VIEW、TRIGGER；当前 schema 没有存储过程或事件。若未来增加这些对象，需同步扩展导出参数与权限。

```sh
chmod 600 /etc/apply-gc/mysql-backup.cnf
./deploy/backup.sh /etc/apply-gc/mysql-backup.cnf /var/backups/apply-gc applygc
```

脚本使用一致性事务导出 InnoDB 表、关闭 GTID 导出及表空间查询，独立检查导出和压缩错误，成功后打印备份路径。执行期间不要进行 DDL。备份文件权限由 `umask 077` 限制，但内容未加密，应通过已有备份系统加密并复制到另一台机器 / 对象存储。

可添加每日定时任务，时间采用服务器时区，先执行 `date` 确认；不要假设服务器与业务显示的北京时间一致：

```cron
15 3 * * * /opt/apply-gc/deploy/backup.sh /etc/apply-gc/mysql-backup.cnf /var/backups/apply-gc applygc >> /var/log/apply-gc-backup.log 2>&1
```

按业务恢复要求设置备份频率和保留期。脚本不自动删除旧备份，需由备份系统管理保留及失败告警。

`CARD_ENCRYPTION_KEY` 必须另外存入密码管理器或加密离线备份。数据库备份没有它就无法恢复卡密。不要把明文密钥、数据库密码文件与数据库备份放在同一可公开访问的位置。

## 恢复演练

先恢复到独立测试库，不覆盖线上库。使用具有建库权限的管理员凭证文件：

```sh
mysql --defaults-extra-file=/secure/mysql-admin.cnf -e 'CREATE DATABASE applygc_restore CHARACTER SET utf8mb4 COLLATE utf8mb4_bin'
umask 077
gzip -dc /secure/backups/CHOSEN_BACKUP.sql.gz > /secure/restore.sql
mysql --defaults-extra-file=/secure/mysql-admin.cnf applygc_restore < /secure/restore.sql
rm /secure/restore.sql
```

核对商品、订单及库存数量，再用隔离测试实例和原卡密密钥验证解密。隔离实例应使用不同端口、不同管理员凭证，清空 `TG_BOT_TOKEN` 和 `RESEND_API_KEY`，禁止公网访问，防止恢复出来的 jobs 自动重发真实通知。

确需恢复线上时先停止应用并用临时 Nginx 维护配置返回 503；暂停 novel-tts 礼品卡操作。恢复后必须对照微信到账、已发送邮件与已交付记录，核对备份时点之后的订单和库存，确保已售卡不会再次出售，再恢复服务。

## 常见问题

| 现象 | 检查与处理 |
|---|---|
| MySQL Access denied | 确认账号、密码、数据库、来源 host 授权和 MYSQL_HOST；不要用开放 `%` 掩盖来源配置问题 |
| MySQL connection refused | 检查现有 MySQL 是否运行、监听地址和端口；本项目不会启动数据库容器 |
| Table doesn't exist | 用当前镜像执行 `docker compose run --rm api ./api -migrate`，确认目标库正确 |
| Healthy 但公网 502 | 检查 Nginx proxy_pass、LISTEN_ADDR、端口冲突，查看 Nginx error log |
| 公网后台或回调 404 | 模板的预期行为；后台走 SSH 隧道，novel-tts 回调走 localhost |
| 所有用户很快被限流 | 核对 Nginx 覆盖 X-Real-IP，以及 TRUSTED_PROXY_CIDRS 仅包含真实代理地址 |
| TG 没有礼品卡通知 | 用户是否点击已付款、jobs 是否积压、TG Bot / Chat 配置及网络出口是否可用 |
| TG 按钮未处理 | 检查小说项目分流部署、GC_CALLBACK_URL、两端 secret、管理员 ID、Chat ID 和服务器时间 |
| 小说项目按钮失效 | 检查是否错误覆盖了 Bot Webhook、分流位置是否在原订单 ID 拆分之前 |
| 邮件一直重试 | 检查 STARTTLS、发件邮箱授权、端口和服务商限制；465 隐式 TLS 当前不支持 |
| 卡密解密失败 | 检查是否更换或丢失 CARD_ENCRYPTION_KEY；保留数据，恢复正确密钥后再处理 |
| 已付款但过期 / 金额不符 | 人工核对微信记录并联系买家；当前没有自动补确认和退款能力 |

健康检查和日志排查不需要输出完整环境变量。不要把卡密、管理员凭证、Bot Token、验证码或订单访问凭证贴到日志与工单。
