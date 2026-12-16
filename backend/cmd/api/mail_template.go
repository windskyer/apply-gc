package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"strings"
)

//go:embed templates/delivery.html
var deliveryHTML string
var deliveryTemplate = template.Must(template.New("delivery").Parse(deliveryHTML))

type deliveryMail struct {
	ID, Product, Amount string
	Quantity            int
	Codes               []string
}

func renderDeliveryMail(id, product string, quantity int, cents int64, codes []string) (text, html string, err error) {
	data := deliveryMail{ID: id, Product: product, Quantity: quantity, Amount: fmt.Sprintf("%d.%02d", cents/100, cents%100), Codes: codes}
	var rendered bytes.Buffer
	if err = deliveryTemplate.Execute(&rendered, data); err != nil {
		return "", "", err
	}
	text = fmt.Sprintf("您的 Apple 礼品卡已送达\n\n订单号：%s\n商品：%s\n数量：%d 张\n实付金额：¥ %s\n\n礼品卡兑换码：\n%s\n\n仅适用于美国地区 Apple 账户。打开 App Store 个人账户，选择兑换礼品卡或代码。\n请妥善保管兑换码，勿转发或向他人透露。\n如遇问题，请保留订单号并联系商家，也可使用购买邮箱在商城查单。", id, product, quantity, data.Amount, strings.Join(codes, "\n"))
	return text, rendered.String(), nil
}
