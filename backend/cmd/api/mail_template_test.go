package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestDeliveryTemplate(t *testing.T) {
	text, html, err := renderDeliveryMail("ABC123", "Apple US $20 <script>alert(1)</script>", 2, 28001, []string{"CARD-ONE", "CARD<TWO>"})
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"ABC123", "280.01", "2 张", "CARD-ONE"} {
		if !strings.Contains(text, value) || !strings.Contains(html, value) {
			t.Fatalf("missing %s", value)
		}
	}
	if strings.Contains(html, "<script>") || strings.Contains(html, "CARD<TWO>") || !strings.Contains(html, "CARD&lt;TWO&gt;") {
		t.Fatal("dynamic HTML was not escaped")
	}
	if strings.Contains(text, `\n`) || !strings.Contains(text, "\n\n") {
		t.Fatal("plaintext newlines broken")
	}
	if !strings.Contains(html, "max-width:600px") || !strings.Contains(html, "打开邮件查看兑换码") {
		t.Fatal("missing responsive layout or safe preheader")
	}
}
func TestDeliveryMailIncludesHTMLAndPlainText(t *testing.T) {
	t.Setenv("RESEND_API_KEY", "test-key")
	t.Setenv("RESEND_FROM_EMAIL", "GC <sender@example.com>")
	old := mailClient
	t.Cleanup(func() { mailClient = old })
	text, html, err := renderDeliveryMail("ABC123", "Apple $20", 1, 14000, []string{"CARD-ONE"})
	if err != nil {
		t.Fatal(err)
	}
	mailClient = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
		var payload struct {
			Text, HTML  string
			Attachments []struct {
				ContentID string `json:"content_id"`
				Content   []byte
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Attachments) != 1 || payload.Attachments[0].ContentID != "gc-banner" || !bytes.Equal(payload.Attachments[0].Content, telegramBanner) || !strings.Contains(payload.HTML, "cid:gc-banner") {
			t.Fatal("missing shared notification banner")
		}
		if payload.Text != text || payload.HTML != html {
			t.Fatal("missing multipart alternatives")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"test"}`))}, nil
	})}
	if err := sendMail(context.Background(), "buyer@example.com", "礼品卡已送达", text, html); err != nil {
		t.Fatal(err)
	}
}

func TestVerificationMailTemplate(t *testing.T) {
	text, html, err := renderVerificationMail("012345")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"012345", "10 分钟", "查询订单"} {
		if !strings.Contains(text, want) || !strings.Contains(html, want) {
			t.Fatalf("missing %s", want)
		}
	}
	if !strings.Contains(html, "cid:gc-banner") || !strings.Contains(html, "GC") || !strings.Contains(html, "max-width:600px") || !strings.Contains(html, "letter-spacing:6px") {
		t.Fatal("verification template layout missing")
	}
	start := strings.Index(html, "display:none")
	if start < 0 {
		t.Fatal("missing preheader")
	}
	end := strings.Index(html[start:], "</div>")
	if start < 0 || end < 0 || strings.Contains(html[start:start+end], "012345") {
		t.Fatal("code in inbox preheader")
	}
	for _, invalid := range []string{"12345", "1234567", "<code>", "ABCDEF"} {
		if _, _, err := renderVerificationMail(invalid); err == nil {
			t.Fatal("invalid verification code accepted")
		}
	}
}

func TestRefundMail(t *testing.T) {
	for state, title := range map[string]string{"refunded": "已完成全额退款", "rejected": "退款申请未通过"} {
		subject, text, body, err := renderRefundMail("ABC123", "A & B", state, "核对 <付款>", 14005)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{subject, text, body} {
			if !strings.Contains(s, title) || !strings.Contains(s, "ABC123") {
				t.Errorf("missing refund summary for %s", state)
			}
		}
		if !strings.Contains(body, "cid:gc-banner") || !strings.Contains(body, "A &amp; B") || !strings.Contains(text, "140.05") || !strings.Contains(body, "140.05") {
			t.Error("missing refund details")
		}
		if strings.Contains(body, "<付款>") || strings.Contains(body, "&lt;付款&gt;") != (state == "rejected") || strings.Contains(text, "核对 <付款>") != (state == "rejected") {
			t.Error("wrong reason or unsafe markup")
		}
	}
	if _, _, _, err := renderRefundMail("ABC123", "GC", "approved", "", 14005); err == nil {
		t.Error("approval is not a completed refund")
	}
}
