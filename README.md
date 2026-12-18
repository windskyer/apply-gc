# GC 礼品卡商店

Next.js + React + TypeScript + Tailwind CSS 前端，Go + MySQL 后端，微信付款，自己的 Telegram Bot 确认到账后发卡，Resend 发邮件。

## 项目结构

```text
backend/      Go API、业务逻辑、数据库迁移和应用镜像 Dockerfile
frontend/     Next.js 页面、React 组件、样式与 API 客户端
deploy/       Nginx 配置、发布和备份脚本、部署测试
web/          Go 静态文件目录：前端构建产物及商品收款码
compose.yaml  容器配置
Makefile      构建、部署、测试入口
```

请求经 Nginx 转发到 Go 服务；`/api/` 由后端处理，页面和 `/qr/` 从静态目录提供。
前端源码仅维护在 `frontend/`，静态构建输出到 `frontend/out/`。
本地 `make frontend` 将产物复制到 `web/`；Docker 构建在镜像中完成同样的组合。

后端开发命令在 `backend/` 中执行，例如 `cd backend && go run ./cmd/api`；运行前需配置应用环境变量。
由于默认静态目录为 `../web`，本地启动时请保持工作目录为 `backend/`。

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

Bot 由本服务直接接收消息，无需 Webhook 或修改 novel-tts。其余配置保留默认；MySQL 不在本机时再修改地址和端口。自动生成的卡密加密密钥不要改，备份好 `.env`。

### 3. 启动

```sh
make deploy
make status
make logs
```

部署命令会自动构建镜像、建表、启动和检查健康。
默认使用 `.env` 中的 `APP_VERSION` 作为镜像版本，不生成时间戳版本。
例如设置 `APP_VERSION=v0.1.0` 后执行 `make deploy`；也可用 `make deploy VERSION=v0.1.1` 指定版本，部署成功后会将该版本写回 `.env`。

上线前请完成商品收款码配置，并使用测试订单验证付款、人工审核和发卡流程。

### 4. 配置域名和商品

将 `deploy/nginx/gc.conf` 放到现有 Nginx 的 `tts.conf` 同目录，确保 `gc.flftuu.com` 的 DNS、证书和 FRP 8080 转发就绪，检查 Nginx 配置后重载。

打开 `https://gc.flftuu.com/#admin`，输入 `.env` 中自行设置的 `ADMIN_USERNAME` 和 `ADMIN_PASSWORD`（至少 8 个字符），添加商品和库存。售价单位是人民币分，兑换码每行一个，每批最多 1,000 条。系统去除空白并转为大写后，要求以 X 开头，共 16 位英文字母或数字。格式错误或重复时整批取消导入。格式检查无法确认是否已兑换。

也可以在自己的电脑建立后台访问隧道：

```sh
ssh -N -L 18080:127.0.0.1:8080 用户名@服务器
```

建立隧道后，打开 `http://127.0.0.1:18080/#admin`。

## 以后怎么用

- 更新代码或收款图片：`make deploy`。
- 只修改 `.env`：`docker compose up -d --force-recreate apply-gc`。
- 看日志：`make logs`；看状态：`make status`；停止：`make stop`。
- 新提交的付款通知从提交时开始计时，预计 5～15 分钟完成核实。启用 Telegram 后，仍待核实的订单满 5 分钟和 15 分钟各催办一次。升级时运行数据库迁移，旧订单无提交时间，不补发催办。
- 买家点「我已付款」后，在 Telegram 核实微信到账，再点「确认收款」发卡。
- 未付款订单 30 分钟后释放库存；待核实订单在付款截止后继续保留库存 24 小时，随后释放库存并保留人工核实记录。逾期确认收款时重新分配同款库存，库存不足需先补货再确认。

数据库和 `.env` 都要备份，丢失卡密加密密钥就无法解密库存。首次上线先用测试商品完整验证付款通知、发卡和邮件。

## 前端开发

前端采用 Next.js 16、React 19、TypeScript、Tailwind CSS 4 和 Lucide 图标，源码位于 `frontend/`。
商城为 `/`，后台为 `/#admin`。Next.js 静态导出后仍由 Go 服务提供页面，不需要额外运行 Node 服务。

```sh
cd frontend
npm ci
npm run typecheck
npm run build
```

本地联调：在项目根目录运行 `make frontend`，再启动 Go 服务。该命令会安装依赖、构建前端并复制到 `web/`，保留 `web/qr/` 中的商品收款码。
`npm run dev` 启动前端开发服务，自动将 API 与收款码请求代理到 `http://127.0.0.1:8080`，可通过 `GC_API_ORIGIN` 覆盖后端地址。
Docker 构建会自动完成前端编译，日常继续使用 `make deploy`。

在后台「商品设置」上传 PNG 或 JPG 收款码（最多 1 MB，单边最多 4096 像素，最多 800 万像素），核对预览后保存商品。图片上传后即存入 MySQL 的 `payment_qr_images` 表，升级时先执行数据库迁移。相同图片复用地址，更换图片保留旧订单的收款码。也可以继续将图片放在 `web/qr/`，手动填写 `/qr/us25.png`。
商品售价在新后台以人民币元输入，提交时自动转为 API 所需的分。

管理员登录通过 HTTPS 提交账号和密码，后续请求使用 HttpOnly、SameSite=Strict 会话 Cookie。默认会话最长 8 小时。勾选「保存密码并保持登录 7 天」后，浏览器可通过密码管理器保存密码，Cookie 有效期为 7 天。网站不会将密码写入 localStorage。退出会撤销当前会话，已保存的密码可在浏览器中单独删除。会话保存在单个服务进程内，服务重启后需重新登录。

管理员账号使用邮箱地址，忽略大小写。`.env` 中的 `ADMIN_USERNAME` 留空或未设置时默认使用 `suifeng10078@gmail.com`。原来使用 `admin` 的部署请改为邮箱地址。设置 `ADMIN_PASSWORD=你的密码`（至少 8 个字符），执行 `docker compose up -d --force-recreate apply-gc` 生效。旧的 `ADMIN_TOKEN` 仅在未设置 `ADMIN_PASSWORD` 时兼容使用；设置密码后旧 Token 不再有效。

Go 后端使用 `log/slog` 统一输出结构化日志，默认 `LOG_FORMAT=text`、`LOG_LEVEL=info`；需要结构化采集时可改为 `json`，排查时可设 `debug`。日志输出到标准错误，由 Docker 收集和轮转。请求日志包含 `request_id`、路由、状态码、耗时和响应字节数，响应头 `X-Request-ID` 可用于关联业务日志；健康检查成功日志仅在 debug 级别输出。订单创建、付款通知入队、Telegram 发送及重试、人工审核、邮件发卡和过期库存释放均有关键日志。不记录请求/响应正文、Authorization、查询参数、验证码或卡密；已配置的密钥、邮箱及数据库重复键值会脱敏。

```bash
docker compose logs --since=10m apply-gc
# 按订单号追踪通知和审核
docker compose logs --since=10m apply-gc | rg 'ABC123'
```

后台默认显示最近 200 笔未归档订单，勾选「含归档」显示含归档在内的最近 200 笔。已收款、未通过和已过期订单可以归档。归档保留付款和交付记录，买家仍可按购买邮箱查询最近 100 笔订单。

确认收款后自动将兑换码邮件发送至购买邮箱，需配置 `RESEND_API_KEY` 和已验证发件地址 `RESEND_FROM_EMAIL`。后台“发卡邮件”列展示队列和发送状态，已收款订单可点击“发送邮件/重发邮件”补发原兑换码。已提交邮件服务只表示接口接受请求，不代表客户邮箱已送达；发送失败会自动重试，可查看 `mail_job.failed` 日志。

库存概览包含已下架商品，按可售、锁定和已发统计当前记录。点击商品行查看兑换码明细，每页 20 条。默认只显示尾号，点击眼睛查看单条完整兑换码。仅未分配给订单的兑换码可以删除，确认后永久移除，库存和当前记录数同步减少。

默认 text 日志采用紧凑彩色格式，例如 `13:01:58.314 | INF | http | POST /api/orders 201 12ms`；请求 ID 和响应字节数在 `LOG_LEVEL=debug` 时显示，JSON 格式始终保留结构化字段。设置 `LOG_COLOR=never` 或非空 `NO_COLOR` 可关闭颜色，JSON 不输出颜色。

Telegram 订单确认：买家点击“我已付款”后推送带“✅ 确认收款 / ❌ 未收款”按钮的订单通知。仅 `TG_ADMIN_IDS` 中的用户在 `TG_CHAT_ID` 会话里可操作；确认后交付兑换码并创建邮件任务，拒绝后释放库存。成功后更新原消息为处理结果并移除按钮，同一结果重复操作不会重复发卡，相反结果会拒绝。项目使用长轮询，Bot 不应与其他应用或 Webhook 共用。当前没有账号注册或套餐系统，因此没有注册通知或套餐激活入口。

邮件发送失败日志包含发送尝试次数、Resend HTTP 状态、错误类型和错误说明，以及服务返回的请求追踪 ID、Retry-After（如有）。只读取限定大小的结构化错误字段，不记录原始响应、邮件正文或密钥；401 会提示检查 Key 并重建容器。HTTP 日志中的订单路由显示实际订单号。

发卡邮件同时包含 HTML 和纯文本版本。HTML 模板位于 `backend/cmd/api/templates/delivery.html`，采用与商城一致的绿色样式，展示兑换码、商品、数量、实付金额、订单号及兑换说明；不依赖外部图片或脚本，动态内容自动转义。升级后可在后台重发邮件查看新格式。

通知样式：验证码与发卡邮件使用 `templates/shared.html` 公共页眉/页脚，各有独立内容模板，均提供 HTML 与纯文本版本；收件箱预览不主动展示验证码或卡密。Telegram 待审核、已确认和拒绝通知共用 HTML 排版，突出金额并以 code 样式显示订单号和邮箱，动态字段会转义。已确认通知区分邮件排队与未配置，避免将接口入队描述为已送达。

订单隐私：商城不再保存订单凭证到浏览器本地存储，并会清除旧版本 `gc-order` 缓存。历史查单需验证购买邮箱，关闭订单弹窗会清空当前凭证和查单结果；刚创建订单的当前页面仍可付款和查看状态。仅知道订单号或邮箱不能直接读取订单。

### 补货预约

运行数据库迁移后，配置 TG_BOT_TOKEN 和 TG_CHAT_ID 即可为已上架且无可售库存的商品开启预约。预约只登记需求，不生成订单或锁定库存。每个邮箱对每款商品 24 小时内只记录首次提交，需求量为 1～99 张。后台每 5 秒检查待发送预约，发送失败约 1 分钟后重试。Telegram 消息包含联系邮箱，建议使用仅商家可见的聊天。补货后由商家手动联系客户，客户仍需下单。

预约确认邮件复用 RESEND_API_KEY 和 RESEND_FROM_EMAIL。新预约登记时同时写入独立邮件队列，按北京时间显示预约完成时间。失败后按 1、2、4、8、16 分钟间隔重试，最多发送 6 次。重复预约不重复发信。升级需运行数据库迁移并确认邮件配置。

后台「预约管理」支持按编号、商品或邮箱搜索并筛选状态。点击「更新进度」可填写北京时间的预计到货时间和客户留言。「保存并发送邮件」将当前进度加入邮件队列。新进度替换尚未发出的旧进度或登记确认，发送中的邮件可能已经提交。到货通知要求商品已上架且有可售库存，不预留库存。进度邮件最多尝试 6 次，失败可在后台重新发送。「已发送」表示邮件服务已接受请求。启用前需运行数据库迁移并配置 Resend。

### 全额退款

升级时先构建新镜像并执行 `make migrate`，再启动新版服务。迁移增加退款记录表、订单退款状态和邮箱验证时间。申请入口依赖邮件验证码。

1. 买家验证购买邮箱后，在 30 分钟内从「我的订单」打开待核实或已确认订单，选择「申请全额退款」。每单限一次，驳回后如需复核请联系商家。
2. 审核期间暂停发卡、查看卡密和补发邮件。已经发出的邮件和买家保存的卡密无法撤回。商家须核对微信原交易，已发卡时还须人工核查兑换情况并处理卡密作废。
3. 在 Telegram 或后台「退款管理」审批。Telegram 快捷驳回适用于未核实到账，其他原因请在后台填写。驳回后恢复原订单流程。通过待核实订单的退款表示已核实收款，系统释放未发库存，已交付卡密保留原订单关联。
4. 审批通过不转账。由一名经办人核对微信退款记录，手动完成原交易退款，在后台登记唯一退款流水号。若登记失败，先核对账单和后台状态，避免重复操作微信退款。
5. 驳回和退款完成后通过邮件通知买家，发送失败的任务每 5 分钟重试。后台仍可查询归档订单的退款记录。

### Telegram 消息同步

升级前使用新版本执行数据库迁移，创建 `telegram_messages`。首次付款通知、5 分钟和 15 分钟催办以及退款通知发送成功后分别保存消息 ID。后台和 Telegram 审核共用订单状态，处理后异步编辑原消息，标明来源和北京时间。退款审核期间隐藏付款操作，退款被驳回且仍待核实时恢复按钮。

同步任务每秒检查一次，临时失败 60 秒后重试，重启后继续处理。已删除的消息不再重试。升级前已发出且未保存 ID 的旧消息无法批量回填，管理员点击旧按钮后可补登记该条消息。

### 网页人工客服

构建新版镜像后执行 `make migrate`，再执行 `make up`。复用订单机器人的 TG_BOT_TOKEN 和 TG_CHAT_ID。默认由 TG_ADMIN_IDS 中的管理员回复。可用 TG_SUPPORT_IDS 指定独立的客服用户 ID 列表（逗号分隔，设置后替代默认列表），不会授予收款权限。该会话也会收到订单信息，请限制成员范围。

顾客在商城右侧点击「咨询」发送文字。客服在 Telegram 对机器人发来的「网页咨询」原消息使用「回复」并发送文字。普通群聊、附件和回复其他消息不会回传。顾客需保留浏览器标签页，刷新可恢复，收起后有新回复提示。网页显示近 7 天最近 100 条消息，数据库每小时清理过期记录，Telegram 中的副本需另行管理。
