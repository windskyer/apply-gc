package main

import (
	"strings"
	"testing"
)

func TestTelegramCallbackAuthorization(t *testing.T) {
	a := &app{chat: "-123", admins: map[int64]bool{42: true}}
	var c telegramCallback
	c.From.ID = 42
	c.Message.Chat.ID = -123
	c.Data = "gc:confirm:" + strings.Repeat("a", 24)
	if v, ok := a.callbackReview(c); !ok || v.Actor != 42 || v.Action != "confirm" {
		t.Fatal("valid callback rejected")
	}
	c.From.ID = 7
	if _, ok := a.callbackReview(c); ok {
		t.Fatal("unauthorized actor accepted")
	}
	c.From.ID = 42
	c.Message.Chat.ID = -456
	if _, ok := a.callbackReview(c); ok {
		t.Fatal("wrong chat accepted")
	}
	c.Message.Chat.ID = -123
	for _, data := range []string{"confirm:123", "gc:delete:" + strings.Repeat("a", 24), "gc:confirm:"} {
		c.Data = data
		if _, ok := a.callbackReview(c); ok {
			t.Fatal("invalid callback accepted")
		}
	}
}
