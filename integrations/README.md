# 共用 novel-tts Bot

礼品卡服务本身使用 Go。`novel_tts_gc.py` 是放入 novel-tts Python 后端的接入模块，不由本项目运行，也不要求礼品卡服务安装 Python。

本项目不注册 Telegram Webhook，现有 novel-tts Webhook 保持不变。

1. 将 `novel_tts_gc.py` 复制到 `novel-tts/backend/`。
2. 在 novel-tts 的部署环境加入：

```dotenv
GC_CALLBACK_URL=http://礼品卡服务内部地址:8080/internal/telegram/callback
GC_CALLBACK_SECRET=与礼品卡服务完全相同的独立随机密钥
```

3. 在 `backend/routers/payment_route.py` 导入：

```python
from novel_tts_gc import forward_gc_callback
```

4. 在 `tg_callback` 中，现有 Webhook secret 校验之后、`action, order_id = callback_data.split(":", 1)` **之前**加入：

```python
    if callback_data.startswith("gc:"):
        result = await forward_gc_callback(cq)
        await tg_answer_callback(callback_id, result)
        return {"ok": True}
```

5. 重启 novel-tts，礼品卡服务配置同一 `TG_BOT_TOKEN`、`TG_CHAT_ID`，并配置实际操作人的 `TG_ADMIN_IDS`（逗号分隔）。务必从可信部署配置读取凭证，不复制到仓库。

转发通过 HMAC-SHA256 验证原始请求体和五分钟时间窗；Go 同时检查管理员和会话白名单。重复事件由订单事务幂等处理。Telegram 发送在网络超时后可能重发，但不会重复发卡。按钮处理后目前保留原消息，最终状态以订单后台为准。

原项目采用固定 Webhook secret，建议另行迁移到环境变量；该调整未在此项目自动实施。

## 同机生产部署

当两项目都按 novel-tts 的 host 网络部署在同一台 Linux 服务器时，使用：

```dotenv
GC_CALLBACK_URL=http://127.0.0.1:8080/internal/telegram/callback
```

礼品卡服务继续仅监听本机回环地址；公网 Nginx 模板会屏蔽 `/internal/`，这不影响小说服务直接访问 localhost。若更改礼品卡监听端口，同时更改此 URL。

源码与镜像的生效步骤不同：把模块复制到 novel-tts/backend，并加入路由分支后，需按小说项目自己的流程重建 backend 镜像、重新创建容器。仅重启旧镜像不会带入新文件。设置环境变量后也需重新创建容器。

## 接入验证与撤回

先使用测试商品提交一次付款通知，核对同一会话中显示的是礼品卡通知，再由允许操作的管理员确认。重复点击应保持幂等；非管理员点击应被拒绝。随后验证 novel-tts 原有支付流程仍然可用。

如果接入异常，可暂时撤回小说路由中的 `gc:` 分流分支并恢复旧镜像；礼品卡订单仍可通过其独立管理后台核实。不要改 Bot 的 Webhook 来切换项目，也不要直接修改订单支付状态来代替业务确认。

本项目提供的是独立接入模块和操作说明，没有自动修改 novel-tts 源码或线上配置。
