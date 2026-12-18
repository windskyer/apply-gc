package main

import (
	"strings"
	"testing"
)

func TestRefundTransitions(t *testing.T) {
	for _, tc := range []struct {
		from, to, detail string
		ok               bool
	}{
		{"none", "pending", "申请", true}, {"pending", "pending", "申请", false}, {"none", "pending", strings.Repeat("字", 301), false},
		{"pending", "approved", "", true}, {"pending", "rejected", "", false}, {"pending", "rejected", "未到账", true},
		{"pending", "refunded", "123456", false}, {"approved", "refunded", "", false}, {"approved", "refunded", "123456", true},
		{"refunded", "refunded", "123456", false}, {"approved", "rejected", "原因", false},
	} {
		if (refundChange{tc.to, tc.detail}).allowed(tc.from) != tc.ok {
			t.Errorf("unexpected transition %v", tc)
		}
	}
}

func TestTelegramRefundPayload(t *testing.T) {
	for delivery, want := range map[string]string{"pending": "未发卡 · 已暂停发卡", "delivered": "已发卡", "unknown": "发卡状态待核实"} {
		p := telegramRefundPayload("-123", "M7M0NF", "A & B", 14005, delivery, "购买有误 <b>x</b>")
		body := p["text"].(string)
		for _, part := range []string{want, "¥ 140.05", "<code>M7M0NF</code>", "A &amp; B", "&lt;b&gt;x&lt;/b&gt;", "微信手动退款"} {
			if !strings.Contains(body, part) {
				t.Errorf("missing %q in %s", part, body)
			}
		}
		buttons := p["reply_markup"].(map[string]any)["inline_keyboard"].([][]map[string]string)[0]
		if buttons[0]["callback_data"] != "rf:approved:M7M0NF" || buttons[1]["callback_data"] != "rf:rejected:M7M0NF" {
			t.Fatal(buttons)
		}
	}
}
