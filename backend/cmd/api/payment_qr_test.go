package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"testing"
)

func TestQRImagePath(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 32, 32))
	var buf bytes.Buffer
	for _, format := range []string{"png", "jpeg"} {
		buf.Reset()
		var err error
		if format == "png" {
			err = png.Encode(&buf, img)
		} else {
			err = jpeg.Encode(&buf, img, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		path := qrImagePath(buf.Bytes())
		if !validPaymentQR(path) || !uploadedQRPath.MatchString(path) || path != qrImagePath(buf.Bytes()) {
			t.Fatal(path)
		}
		if qrImagePath(buf.Bytes()[:buf.Len()/2]) != "" {
			t.Fatal("truncated image accepted")
		}
	}
	buf.Reset()
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4097, 1))); err != nil {
		t.Fatal(err)
	}
	if qrImagePath(buf.Bytes()) != "" {
		t.Fatal("oversized image accepted")
	}
}

func TestRejectInvalidQRUpload(t *testing.T) {
	for _, data := range [][]byte{[]byte("<svg/>"), make([]byte, 1<<20+1)} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/admin/payment-qr", bytes.NewReader(data))
		(&app{}).uploadPaymentQR(w, r)
		if w.Code != 400 {
			t.Fatalf("status %d", w.Code)
		}
	}
}
