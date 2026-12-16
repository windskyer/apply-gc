package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateRejectsQuantityOtherThanOne(t *testing.T) {
	for _, quantity := range []int{-1, 0, 2, 5} {
		t.Run(fmt.Sprint(quantity), func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/orders", strings.NewReader(fmt.Sprintf(`{"product_id":"us25","email":"buyer@example.com","quantity":%d}`, quantity)))
			w := httptest.NewRecorder()
			// Invalid quantities must be rejected before accessing the database.
			(&app{}).create(w, r)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", w.Code)
			}
		})
	}
}
