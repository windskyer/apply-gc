"""Copy into novel-tts/backend; does not register or change the Bot webhook."""
import hashlib
import hmac
import json
import os
import time

import httpx


async def forward_gc_callback(cq: dict) -> str:
    parts = cq.get("data", "").split(":", 2)
    if len(parts) != 3 or parts[0] != "gc" or parts[1] not in {"confirm", "reject"}:
        return "无效的礼品卡操作"
    url = os.environ.get("GC_CALLBACK_URL", "")
    secret = os.environ.get("GC_CALLBACK_SECRET", "")
    if not url or len(secret) < 32:
        return "礼品卡回调未配置，请使用礼品卡管理后台处理"
    message = cq.get("message", {})
    payload = {
        "order_id": parts[2],
        "action": parts[1],
        "actor": cq.get("from", {}).get("id", 0),
        "chat_id": str(message.get("chat", {}).get("id", "")),
    }
    body = json.dumps(payload, separators=(",", ":")).encode()
    timestamp = str(int(time.time()))
    signature = hmac.new(secret.encode(), timestamp.encode() + b"." + body, hashlib.sha256).hexdigest()
    try:
        async with httpx.AsyncClient(timeout=15) as client:
            response = await client.post(url, content=body, headers={
                "Content-Type": "application/json",
                "X-GC-Timestamp": timestamp,
                "X-GC-Signature": signature,
            })
        if response.status_code == 200:
            return "礼品卡订单已处理，请在订单后台查看结果"
        return "处理未完成，请核对订单状态或使用管理后台"
    except httpx.HTTPError:
        return "礼品卡服务暂不可用，请稍后重试"
