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
