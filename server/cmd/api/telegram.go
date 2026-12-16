package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type telegramCallback struct {
	ID   string `json:"id"`
	Data string `json:"data"`
	From struct {
		ID int64 `json:"id"`
	} `json:"from"`
	Message struct {
		Chat struct {
			ID int64 `json:"id"`
		} `json:"chat"`
	} `json:"message"`
}

func (a *app) callbackReview(c telegramCallback) (review, bool) {
	parts := strings.Split(c.Data, ":")
	if !a.admins[c.From.ID] || strconv.FormatInt(c.Message.Chat.ID, 10) != a.chat || len(parts) != 3 || parts[0] != "gc" || (parts[1] != "confirm" && parts[1] != "reject") || len(parts[2]) != 24 {
		return review{}, false
	}
	return review{parts[2], parts[1], c.From.ID}, true
}

// Never log transport errors: Telegram URLs contain the Bot token.
func (a *app) telegramCall(ctx context.Context, method string, payload any, result any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.telegram.org/bot"+a.bot+"/"+method, strings.NewReader(string(body)))
	if err != nil {
		return errors.New("invalid Telegram request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 40 * time.Second}).Do(req)
	if err != nil {
		return errors.New("Telegram connection failed")
	}
	defer resp.Body.Close()
	var envelope struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&envelope) != nil || resp.StatusCode != 200 || !envelope.OK {
		return errors.New("Telegram API rejected request")
	}
	if result != nil {
		return json.Unmarshal(envelope.Result, result)
	}
	return nil
}

func (a *app) telegramPoll(ctx context.Context) {
	if a.bot == "" {
		return
	}
	var offset int64
	for ctx.Err() == nil {
		var updates []struct {
			ID       int64             `json:"update_id"`
			Callback *telegramCallback `json:"callback_query"`
		}
		err := a.telegramCall(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 25, "allowed_updates": []string{"callback_query"}}, &updates)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Print("Telegram polling failed; check dedicated Bot token, webhook and network")
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		for _, update := range updates {
			if c := update.Callback; c != nil {
				text := "无权操作或按钮无效"
				if v, ok := a.callbackReview(*c); ok {
					if err := a.review(ctx, v); err != nil {
						text = "处理未完成，请核对订单状态或稍后重试"
					} else {
						text = "订单已处理"
					}
				}
				_ = a.telegramCall(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": c.ID, "text": text}, nil)
			}
			offset = update.ID + 1
		}
	}
}
