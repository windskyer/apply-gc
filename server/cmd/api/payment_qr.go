package main

import "regexp"

var paymentQRPath = regexp.MustCompile(`^/qr/[A-Za-z0-9_-]+\.(jpg|jpeg|png|webp)$`)

func validPaymentQR(value string) bool { return paymentQRPath.MatchString(value) }
