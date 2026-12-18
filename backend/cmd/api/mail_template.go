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
	data := deliveryMail{mailBrand: mailBrand{Title: "您的 Apple 礼品卡已送达", Preheader: "您的礼品卡已准备好，请打开邮件查看兑换码与订单详情。", Intro: "付款已核实。请使用美国地区 Apple 账户兑换下方礼品卡。"}, ID: id, Product: product, Quantity: quantity, Amount: fmt.Sprintf("%d.%02d", cents/100, cents%100), Codes: codes}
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
	}{mailBrand{Title: "验证购买邮箱", Preheader: "您正在验证购买邮箱，请打开邮件获取验证码。", Intro: "请在 10 分钟内返回商城，输入下方验证码查询订单。"}, code}
	html, err = renderMailTemplate("verification", data)
	if err != nil {
		return "", "", err
	}
	text = fmt.Sprintf("GC · 订单查询验证码\n\n%s\n\n10 分钟内有效。返回商城“查询订单”输入以上验证码，即可查看订单和已交付的礼品卡。\n请勿向他人透露。如非本人操作，请忽略本邮件。", code)
	return text, html, nil
}

func renderRefundMail(id, product, state, decision string, cents int64) (subject, text, body string, err error) {
	data := struct {
		mailBrand
		ID, Product, Amount, Decision, Guide string
	}{ID: id, Product: product, Amount: fmt.Sprintf("%d.%02d", cents/100, cents%100)}
	switch state {
	case "refunded":
		data.Title = "已完成全额退款"
		data.Intro = "商家已完成微信退款，请在微信账单中核对退款记录。"
		data.Guide = "如未查到退款记录，请提供订单号联系商家核对。"
	case "rejected":
		data.Title = "退款申请未通过"
		data.Intro = "商家已审核您的申请，订单已恢复正常处理。"
		data.Decision = decision
		data.Guide = "您可以在商城查询订单状态。如有疑问，请提供订单号联系商家。"
	default:
		return "", "", "", fmt.Errorf("unexpected refund mail status %q", state)
	}
	data.Preheader = data.Title + "。" + data.Guide
	subject = "GC · " + data.Title + " · " + id
	text = fmt.Sprintf("%s\n%s\n\n订单号：%s\n商品：%s\n申请金额：¥ %s", data.Title, data.Intro, id, product, data.Amount)
	if data.Decision != "" {
		text += "\n\n未通过原因：" + data.Decision
	}
	text += "\n\n" + data.Guide
	body, err = renderMailTemplate("refund", data)
	return
}
