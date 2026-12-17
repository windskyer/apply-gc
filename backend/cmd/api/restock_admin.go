package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type progress struct {
	Revision int    `json:"revision"`
	Stage    string `json:"stage"`
	ETA      string `json:"eta"`
	Note     string `json:"note"`
}

type reservation struct {
	progress
	ID        int64      `json:"id"`
	Product   string     `json:"product"`
	Email     string     `json:"email"`
	Quantity  int        `json:"quantity"`
	Created   time.Time  `json:"created"`
	Updated   *time.Time `json:"updated"`
	Sent      *time.Time `json:"sent"`
	Attempts  int        `json:"attempts"`
	Available int        `json:"available"`
}

const stockSQL = "(SELECT COUNT(*) FROM gift_cards c JOIN products p ON p.id=c.product_id WHERE p.active AND c.product_id=r.product_id AND c.order_id IS NULL)"

func (a *app) reservations(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	stage := r.URL.Query().Get("stage")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 0 || page > 1000000 {
		fail(w, 400, "页码无效")
		return
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT r.id,r.product_name,r.email,r.quantity,r.created_at,
 COALESCE(g.revision,0),COALESCE(g.stage,'new'),COALESCE(g.eta,''),COALESCE(g.note,''),g.updated_at,g.sent_at,COALESCE(g.attempts,0),`+stockSQL+`
 FROM restock_requests r LEFT JOIN restock_progress g ON g.request_id=r.id
 WHERE (?='' OR COALESCE(g.stage,'new')=?) AND (?='' OR LOCATE(?,r.email)>0 OR LOCATE(?,r.product_name)>0 OR CONCAT('R',r.id)=UPPER(?) OR CAST(r.id AS CHAR)=?)
 ORDER BY r.id DESC LIMIT 31 OFFSET ?`, stage, stage, q, q, q, q, q, page*30)
	if err != nil {
		fail(w, 500, "预约读取失败")
		return
	}
	defer rows.Close()
	list := []reservation{}
	for rows.Next() {
		var v reservation
		if rows.Scan(&v.ID, &v.Product, &v.Email, &v.Quantity, &v.Created, &v.Revision, &v.Stage, &v.ETA, &v.Note, &v.Updated, &v.Sent, &v.Attempts, &v.Available) != nil {
			fail(w, 500, "预约读取失败")
			return
		}
		list = append(list, v)
	}
	if rows.Err() != nil {
		fail(w, 500, "预约读取失败")
		return
	}
	more := len(list) > 30
	if more {
		list = list[:30]
	}
	reply(w, 200, map[string]any{"items": list, "more": more, "mail": mailConfigured()})
}

var progressTitles = map[string]string{"sourcing": "补货中", "available": "已到货", "cancelled": "预约已取消"}

func (a *app) updateReservation(w http.ResponseWriter, r *http.Request) {
	var v progress
	if !decode(w, r, &v) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	v.Note = strings.TrimSpace(v.Note)
	if err != nil || id < 1 || progressTitles[v.Stage] == "" || utf8.RuneCountInString(v.Note) > 300 {
		fail(w, 400, "预约进度或留言无效")
		return
	}
	if v.ETA != "" {
		eta, e := time.ParseInLocation("2006-01-02T15:04", v.ETA, time.FixedZone("CST", 8*3600))
		if e != nil || v.Stage != "sourcing" || !eta.After(time.Now()) {
			fail(w, 400, "请填写未来的预计到货时间（北京时间）")
			return
		}
	}
	if !mailConfigured() {
		fail(w, 503, "邮件服务尚未配置")
		return
	}
	failed := func() { fail(w, 500, "预约更新失败") }
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		failed()
		return
	}
	defer tx.Rollback()
	var available int
	err = tx.QueryRowContext(r.Context(), `SELECT `+stockSQL+` FROM restock_requests r WHERE r.id=? FOR UPDATE`, id).Scan(&available)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "预约不存在")
		return
	}
	if err != nil {
		failed()
		return
	}
	var old progress
	var attempts int
	var sent bool
	err = tx.QueryRowContext(r.Context(), `SELECT revision,stage,eta,note,attempts,sent_at IS NOT NULL FROM restock_progress WHERE request_id=? FOR UPDATE`, id).Scan(&old.Revision, &old.Stage, &old.ETA, &old.Note, &attempts, &sent)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		failed()
		return
	}
	if old.Revision != v.Revision {
		fail(w, 409, "进度已更新，请刷新后重试")
		return
	}
	if old == v && (sent || attempts < 6) {
		fail(w, 409, "相同进度已提交，无需重复发送")
		return
	}
	if v.Stage == "available" && available == 0 {
		fail(w, 409, "请先上架商品并补充库存")
		return
	}
	_, err = tx.ExecContext(r.Context(), `INSERT INTO restock_progress(request_id,revision,stage,eta,note,updated_at,next_at)
 VALUES(?,1,?,?,?,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))
 ON DUPLICATE KEY UPDATE revision=revision+1,stage=?,eta=?,note=?,updated_at=UTC_TIMESTAMP(6),next_at=UTC_TIMESTAMP(6),attempts=0,sent_at=NULL`, id, v.Stage, v.ETA, v.Note, v.Stage, v.ETA, v.Note)
	if err == nil {
		// A progress email supersedes any outstanding initial confirmation.
		_, err = tx.ExecContext(r.Context(), `DELETE FROM restock_mail_queue WHERE request_id=?`, id)
	}
	if err != nil || tx.Commit() != nil {
		failed()
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

func (v reservation) notifyProgress(ctx context.Context) error {
	title := progressTitles[v.Stage]
	guide := map[string]string{
		"sourcing":  "商家正在安排补货。预计时间可能调整，请留意后续邮件，无需提前付款。",
		"available": "商品已补货，请回商城查看最新库存和售价并下单。预约不锁定库存，实际可购数量以商城为准。",
		"cancelled": "此次预约已取消，无需付款。如仍有需要，可联系商家。",
	}[v.Stage]
	data := struct {
		mailBrand
		reservation
		Time, Estimate string
	}{mailBrand{Title: "预约进度 · " + title, Preheader: v.Product + " · " + title, Intro: guide}, v, v.Updated.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04"), strings.Replace(v.ETA, "T", " ", 1)}
	body, err := renderMailTemplate("progress", data)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("%s · R%d\n%s × %d 张\n更新时间：%s（北京时间）\n%s", data.Title, v.ID, v.Product, v.Quantity, data.Time, guide)
	if data.Estimate != "" {
		text += "\n预计到货：" + data.Estimate + "（北京时间）"
	}
	if v.Note != "" {
		text += "\n商家留言：" + v.Note
	}
	return sendMail(ctx, v.Email, fmt.Sprintf("GC · R%d · %s", v.ID, title), text, body)
}

func (a *app) sendProgress(ctx context.Context) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var v reservation
	err = tx.QueryRowContext(ctx, `SELECT r.id,r.product_name,r.email,r.quantity,g.revision,g.stage,g.eta,g.note,g.updated_at
 FROM restock_progress g JOIN restock_requests r ON r.id=g.request_id
 WHERE g.next_at<=UTC_TIMESTAMP(6) AND g.attempts<6 ORDER BY g.next_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&v.ID, &v.Product, &v.Email, &v.Quantity, &v.Revision, &v.Stage, &v.ETA, &v.Note, &v.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE restock_progress SET next_at=TIMESTAMPADD(MINUTE,1 << attempts,UTC_TIMESTAMP(6)),attempts=attempts+1 WHERE request_id=?`, v.ID)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if err = v.notifyProgress(ctx); err != nil {
		return fmt.Errorf("reservation R%d: %w", v.ID, err)
	}
	_, err = a.db.ExecContext(ctx, `UPDATE restock_progress SET next_at=NULL,sent_at=UTC_TIMESTAMP(6) WHERE request_id=? AND revision=?`, v.ID, v.Revision)
	return err
}
