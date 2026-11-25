package email

import (
	"strings"
	"testing"
	"text/template"

	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
)

// TestReceiptOfficialTemplateVariables renders the price/channel expressions
// used by the official receipt template and verifies amounts are no longer
// blank ("￥ 积分") for gateway-paid orders.
func TestReceiptOfficialTemplateVariables(t *testing.T) {
	payment := ReceiptPayment{
		ID:           1,
		TradeNo:      "T123",
		Name:         "分享版_10G_7天试用",
		PriceOneUnit: 199,
		PriceMark:    "¥",
		PriceUnit:    199,
		Qyt:          1,
		ProviderID:   "wxpay",
		CurrencyUnit: 100,
	}
	ctx := ReceiptContext{
		CommonContext: &CommonContext{
			SiteBasic: &setting.SiteBasic{Name: "演示站点"},
			Logo:      &setting.Logo{},
			SiteUrl:   "https://example.com",
		},
		Payment:  payment.templateData(),
		PaidWith: "微信支付",
	}
	data := ctx.templateData()

	src := `{{ .Payment.Name }} x{{ .Payment.Qyt }} | 单价 {{ .Payment.PriceMark }}{{ if not .Payment.ProviderID }}{{ .PriceSingle }} 积分{{ else }}{{ formatPrice .PriceSingle .Payment.PriceOneUnit }}{{ end }} | 总计 {{ .Payment.PriceMark }}{{ if not .Payment.ProviderID }}{{ .PriceTotal }} 积分{{ else }}{{ formatPrice .PriceTotal .Payment.PriceOneUnit }}{{ end }} | 渠道 {{ .PaidWith }}`
	tpl, err := template.New("receipt").Funcs(emailFuncMap).Parse(src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var out strings.Builder
	if err := tpl.Execute(&out, data); err != nil {
		t.Fatalf("execute: %v", err)
	}
	rendered := out.String()
	for _, want := range []string{"分享版_10G_7天试用", "x1", "¥1.99", "微信支付"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered receipt missing %q, got %q", want, rendered)
		}
	}
	if strings.Contains(rendered, "积分") {
		t.Errorf("gateway-paid receipt must not render the points branch: %q", rendered)
	}
}