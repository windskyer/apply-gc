package main

import (
	"bytes"
	"database/sql"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"regexp"
)

var paymentQRPath = regexp.MustCompile(`^/qr/[A-Za-z0-9_-]+\.(jpg|jpeg|png|webp)$`)

func validPaymentQR(value string) bool { return paymentQRPath.MatchString(value) }

var uploadedQRPath = regexp.MustCompile("^/qr/upload-[0-9a-f]{64}[.](png|jpeg)$")

func qrImagePath(data []byte) string {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 8_000_000 {
		return ""
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return ""
	}
	return "/qr/upload-" + hash(string(data)) + "." + format
}

func (a *app) uploadPaymentQR(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		fail(w, 400, "图片读取失败，请上传不超过 1 MB 的图片")
		return
	}
	path := qrImagePath(data)
	if path == "" {
		fail(w, 400, "请上传有效的 PNG 或 JPG 图片，单边不超过 4096 像素，总像素不超过 800 万")
		return
	}
	_, err = a.db.ExecContext(r.Context(), "INSERT INTO payment_qr_images(path,content) VALUES(?,?) ON DUPLICATE KEY UPDATE path=path", path, data)
	if err != nil {
		fail(w, 500, "收款码保存失败，请检查数据库迁移或稍后重试")
		return
	}
	reply(w, 200, map[string]string{"path": path})
}

func (a *app) paymentQRImage(static http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !uploadedQRPath.MatchString(r.URL.Path) {
			static.ServeHTTP(w, r)
			return
		}
		var data []byte
		err := a.db.QueryRowContext(r.Context(), "SELECT content FROM payment_qr_images WHERE path=?", r.URL.Path).Scan(&data)
		if err == sql.ErrNoRows {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			fail(w, 500, "收款码暂时不可用")
			return
		}
		w.Header().Set("Content-Type", http.DetectContentType(data))
		w.Write(data)
	})
}
