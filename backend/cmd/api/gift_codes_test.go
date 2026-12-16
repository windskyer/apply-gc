package main

import (
	"strings"
	"testing"
)

func TestNormalizeGiftCodes(t *testing.T) {
	codes := []string{" x7k9 m2np\t4q8r 5t6v "}
	if err := normalizeGiftCodes(codes); err != nil || codes[0] != "X7K9M2NP4Q8R5T6V" {
		t.Fatalf("normalization failed: %v", err)
	}
	for _, invalid := range []string{"", "ABCDEF1234567890", "X123", "X1234567890123456", "X123-56789012345", "X12345678901234ß"} {
		if err := normalizeGiftCodes([]string{codes[0], invalid}); err == nil || !strings.Contains(err.Error(), "第 2 行") {
			t.Fatal("invalid code not flagged on second line")
		}
	}
	if err := normalizeGiftCodes([]string{codes[0], "x7k9m2np 4q8r5t6v"}); err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatal("duplicate not detected")
	}
}
