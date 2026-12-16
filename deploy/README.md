# 部署文件

`deploy/` 现在存放实际使用的部署文件；入口是 [生产部署流程](../docs/DEPLOYMENT.md)。

| 文件 | 作用 |
|---|---|
| `db-init.sh` | `make db-init` 调用，读取私密凭证和 SQL 创建独立库，不启动数据库服务 |
| `init.sh` | `make init` 调用，安全创建 .env 并生成密钥，已有配置不覆盖 |
| `preflight.sh` | 检查 Compose、Docker、收款码和必填配置；不会输出密钥，不测试真实交付 |
| `release.sh VERSION` | 构建带版本号镜像 → 预检 → 初始化表 → 启动 → 等待健康检查 |
| `backup.sh MYSQL_OPTION_FILE OUTPUT_DIR [DATABASE]` | 一致性导出 InnoDB 数据并压缩，失败时删除未完成文件 |
| `nginx/http.conf.example` | 首次申请证书前的 HTTP / ACME 配置，业务返回 503 |
| `nginx/gc.conf` | 现有 9443 / FRP 拓扑的完整站点配置，复制到 tts.conf 所在目录 |
| `nginx/production.conf.example` | gc.conf 的兼容链接，不要重复加载 |
| `nginx/proxy.conf.example` | 旧独立部署的参考片段，gc.conf 不使用 |

脚本从任意目录运行都可以，发布和预检会定位到项目根目录。发布脚本不会自动备份、修改 Nginx、签发证书或修改 novel-tts，也不会自动回滚。升级前按运维文档备份，保留旧镜像和源码版本。

`preflight.sh` 要在镜像构建完成后运行；`release.sh` 会自动处理该顺序。预检通过仅表示基础输入存在，不能代替线上验收。

## 离线验证

```sh
python3 -m unittest discover -s deploy/tests -v
```

测试覆盖发布成功、构建失败不继续启动、非法版本拒绝、缺少收款码、占位配置拒绝、备份失败清理和输出不泄露密钥。Nginx 域名已配置为 `gc.flftuu.com`。真实 MySQL / Nginx / Resend / Telegram 的验证按生产部署文档执行。

日常操作优先使用根目录 `Makefile`：`make init`、`make deploy`、`make logs`、`make status`、`make stop`。发布成功后自动记录镜像版本到 `.env`。

## 已生成的私密配置

本地配置完成后，`.env` 保存应用密码、密钥及复用的 TG / Resend 凭证；`.mysql-admin.cnf` 保存用于初始化的现有 MySQL 管理凭证；`.mysql-init.sql` 包含新账号密码。三个文件权限均为 600，均已排除出 Git 和镜像构建上下文。

将这些文件通过可信渠道安全传到同一服务器的项目根目录后，执行 `make db-init`、`make deploy`。生成配置不等于已在远端创建数据库；数据库初始化使用现有管理员权限，不修改 novel-tts 业务库，不覆盖已存在用户的密码。若同名用户已经存在且密码不同，必须先核对该用户用途。

初始化完成后可从部署目录移除 `.mysql-admin.cnf`，将其安全保管在密码管理器中；不要将管理员凭证交给应用容器。运行中的应用只使用 `.env` 里的专用账号。
