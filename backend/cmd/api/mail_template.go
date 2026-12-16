package main

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"strings"
)

//go:embed templates/*.html
var mailTemplatesFS embed.FS
var mailTemplates = template.Must(template.ParseFS(mailTemplatesFS, "templates/*.html"))

type mailBrand struct{ Title, Preheader, Intro string }

func renderMailTemplate(name string, data any) (string, error) {
	var rendered bytes.Buffer
	if err := mailTemplates.ExecuteTemplate(&rendered, name, data); err != nil {
		return "", err
	}
	return rendered.String(), nil
}

type deliveryMail struct {
	mailBrand
	ID, Product, Amount string
	Quantity            int
	Codes               []string
}

func renderDeliveryMail(id, product string, quantity int, cents int64, codes []string) (text, html string, err error) {
	data := deliveryMail{mailBrand: mailBrand{Title: "您的礼品卡，已送达。", Preheader: "您的礼品卡已准备好，请打开邮件查看兑换码与订单详情。", Intro: "付款已核实，兑换码已为您准备好。感谢您选择 GC，祝您使用愉快。"}, ID: id, Product: product, Quantity: quantity, Amount: fmt.Sprintf("%d.%02d", cents/100, cents%100), Codes: codes}
	html, err = renderMailTemplate("delivery", data)
	if err != nil {
		return "", "", err
	}
	text = fmt.Sprintf("您的 Apple 礼品卡已送达\n\n订单号：%s\n商品：%s\n数量：%d 张\n实付金额：¥ %s\n\n礼品卡兑换码：\n%s\n\n仅适用于美国地区 Apple 账户。打开 App Store 个人账户，选择兑换礼品卡或代码。\n请妥善保管兑换码，勿转发或向他人透露。\n如遇问题，请保留订单号并联系商家，也可使用购买邮箱在商城查单。", id, product, quantity, data.Amount, strings.Join(codes, "\n"))
	return text, html, nil
}

func renderVerificationMail(code string) (text, html string, err error) {
	if len(code) != 6 {
		return "", "", fmt.Errorf("verification code must contain six digits")
	}
	for _, digit := range code {
		if digit < '0' || digit > '9' {
			return "", "", fmt.Errorf("verification code must contain six digits")
		}
	}
	data := struct {
		mailBrand
		Code string
	}{mailBrand{Title: "查看订单，只差一步。", Preheader: "您正在验证购买邮箱，请打开邮件获取验证码。", Intro: "我们收到了您的订单查询请求。请使用下方验证码完成邮箱验证。"}, code}
	html, err = renderMailTemplate("verification", data)
	if err != nil {
		return "", "", err
	}
	text = fmt.Sprintf("GC · 订单查询验证码\n\n%s\n\n10 分钟内有效。返回商城“查询订单”输入以上验证码，即可查看订单和已交付的礼品卡。\n请勿向他人透露。如非本人操作，请忽略本邮件。", code)
	return text, html, nil
}
