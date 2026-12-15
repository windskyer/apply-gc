# 部署文件

`deploy/` 现在存放实际使用的部署文件；入口是 [生产部署流程](../docs/DEPLOYMENT.md)。

| 文件 | 作用 |
|---|---|
| `init.sh` | `make init` 调用，安全创建 .env 并生成密钥，已有配置不覆盖 |
| `preflight.sh` | 检查 Compose、Docker、收款码和必填配置；不会输出密钥，不测试真实交付 |
| `release.sh VERSION` | 构建带版本号镜像 → 预检 → 初始化表 → 启动 → 等待健康检查 |
| `backup.sh MYSQL_OPTION_FILE OUTPUT_DIR [DATABASE]` | 一致性导出 InnoDB 数据并压缩，失败时删除未完成文件 |
| `nginx/http.conf.example` | 首次申请证书前的 HTTP / ACME 配置，业务返回 503 |
| `nginx/production.conf.example` | HTTPS、接口限流、屏蔽公网后台和内部回调 |
| `nginx/proxy.conf.example` | 代理头及连接设置，由 HTTPS 配置引用 |

脚本从任意目录运行都可以，发布和预检会定位到项目根目录。发布脚本不会自动备份、修改 Nginx、签发证书或修改 novel-tts，也不会自动回滚。升级前按运维文档备份，保留旧镜像和源码版本。

`preflight.sh` 要在镜像构建完成后运行；`release.sh` 会自动处理该顺序。预检通过仅表示基础输入存在，不能代替线上验收。

## 离线验证

```sh
python3 -m unittest discover -s deploy/tests -v
```

测试覆盖发布成功、构建失败不继续启动、非法版本拒绝、缺少收款码、占位配置拒绝、备份失败清理和输出不泄露密钥。真实 MySQL / Nginx / SMTP / Telegram 的验证按生产部署文档执行。

日常操作优先使用根目录 `Makefile`：`make init`、`make deploy`、`make logs`、`make status`、`make stop`。发布成功后自动记录镜像版本到 `.env`。
