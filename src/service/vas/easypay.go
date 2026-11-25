package vas

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
)

// 易支付 (Easypay) is the most widely deployed Chinese aggregation-payment
// protocol: the merchant redirects the buyer to submit.php with an MD5 signed
// parameter set, the gateway redirects back to return_url and sends an
// asynchronous GET notification to notify_url. The protocol is documented at
// https://pay.urldwz.com/doc.html (UTF-8, MD5 signature, params sorted by name,
// sign/sign_type/empty values excluded, md5(sorted "a=b&c=d" + key) lowercase).
const (
	epayTypeAlipay  = "alipay"
	epayTypeWxpay   = "wxpay"
	epayTypeQqpay   = "qqpay"
	epayTypeCashier = ""

	epayTradeSuccess  = "TRADE_SUCCESS"
	epayTradeFinished = "TRADE_FINISHED"

	epayMapiPath     = "/mapi.php"
	epaySubmitPath   = "/submit.php"
	epayQueryPath    = "/api.php"
	epayResponseSize = 64 << 10
)

// epayConfig carries what a single gateway call needs.
type epayConfig struct {
	GatewayURL string
	PID        string
	Key        string
	PayType    string
}

// epayConfigFromProvider maps the stored provider entry onto the gateway
// parameters. The provider reuses the generic fields: endpoint is the gateway
// origin, app_id is the merchant id (pid) and secret_key is the merchant key.
// The optional channel (alipay/wxpay/qqpay) lives in the provider "config" JSON
// under "pay_type"; an empty value makes the gateway show its own cashier.
func epayConfigFromProvider(provider setting.PaymentProviderConfig) (epayConfig, error) {
	gateway := strings.TrimRight(strings.TrimSpace(provider.Endpoint), "/")
	// Merchants often paste the cashier or API endpoint instead of the gateway
	// origin; strip it so the paths we append do not get doubled.
	for _, suffix := range []string{epaySubmitPath, epayMapiPath, epayQueryPath} {
		if strings.HasSuffix(gateway, suffix) {
			gateway = strings.TrimSuffix(gateway, suffix)
			break
		}
	}
	gateway = strings.TrimRight(gateway, "/")

	cfg := epayConfig{
		GatewayURL: gateway,
		PID:        strings.TrimSpace(provider.AppID),
		Key:        strings.TrimSpace(provider.SecretKey),
	}
	if len(provider.Config) > 0 {
		var raw struct {
			PayType string `json:"pay_type"`
		}
		if err := json.Unmarshal(provider.Config, &raw); err == nil {
			cfg.PayType = strings.ToLower(strings.TrimSpace(raw.PayType))
		}
	}
	if cfg.GatewayURL == "" || cfg.PID == "" || cfg.Key == "" {
		return cfg, errors.New("easypay gateway is not configured")
	}
	return cfg, nil
}

// epayParams is the parameter set of one checkout, before signing.
type epayParams struct {
	PID        string
	PayType    string
	OutTradeNo string
	NotifyURL  string
	ReturnURL  string
	Name       string
	// Money is the amount in yuan with at most two decimals, e.g. "1.00".
	Money string
	Param string
	// ClientIP is the buyer's address, used by the gateway for risk checks.
	ClientIP string
}

func (p epayParams) values() url.Values {
	v := url.Values{}
	v.Set("pid", p.PID)
	if p.PayType != "" {
		v.Set("type", p.PayType)
	}
	v.Set("out_trade_no", p.OutTradeNo)
	v.Set("notify_url", p.NotifyURL)
	v.Set("return_url", p.ReturnURL)
	v.Set("name", p.Name)
	v.Set("money", p.Money)
	if p.Param != "" {
		v.Set("param", p.Param)
	}
	if p.ClientIP != "" {
		v.Set("clientip", p.ClientIP)
	}
	return v
}

// epaySign computes the MD5 signature of a parameter set. sign, sign_type and
// empty values never take part; values are used raw (already decoded).
func epaySign(values map[string]string, key string) string {
	keys := make([]string, 0, len(values))
	for k, v := range values {
		if k == "sign" || k == "sign_type" || v == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(values[k])
	}
	b.WriteString(key)

	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// epayCheckout is a signed checkout form ready to be submitted by the browser.
type epayCheckout struct {
	URL    string
	Params map[string]string
}

func epayBuildCheckout(cfg epayConfig, p epayParams) (*epayCheckout, error) {
	if p.OutTradeNo == "" || p.Money == "" {
		return nil, errors.New("easypay checkout requires out_trade_no and money")
	}
	if p.PayType == "" {
		p.PayType = cfg.PayType
	}
	p.PID = cfg.PID

	values := p.values()
	flat := make(map[string]string, len(values))
	for k := range values {
		flat[k] = values.Get(k)
	}
	flat["sign"] = epaySign(flat, cfg.Key)
	flat["sign_type"] = "MD5"

	return &epayCheckout{
		URL:    strings.TrimRight(cfg.GatewayURL, "/") + epaySubmitPath,
		Params: flat,
	}, nil
}

// epayOrder is the payable handle returned by mapi.php: at most one of qrcode,
// payurl and urlscheme is set.
type epayOrder struct {
	TradeNo   string
	Qrcode    string
	PayURL    string
	URLScheme string
}

type epayMapiResponse struct {
	Code      epayInt `json:"code"`
	Msg       string  `json:"msg"`
	TradeNo   string  `json:"trade_no"`
	PayURL    string  `json:"payurl"`
	Qrcode    string  `json:"qrcode"`
	URLScheme string  `json:"urlscheme"`
}

// epayCreateOrder posts the signed parameter set to mapi.php and returns the
// payable handle the storefront can show in the payment dialog.
func epayCreateOrder(ctx context.Context, cfg epayConfig, p epayParams) (*epayOrder, error) {
	if p.OutTradeNo == "" || p.Money == "" {
		return nil, errors.New("easypay checkout requires out_trade_no and money")
	}
	if p.PayType == "" {
		p.PayType = cfg.PayType
	}
	p.PID = cfg.PID

	values := p.values()
	flat := make(map[string]string, len(values))
	for k := range values {
		flat[k] = values.Get(k)
	}
	flat["sign"] = epaySign(flat, cfg.Key)
	flat["sign_type"] = "MD5"

	form := url.Values{}
	for k, v := range flat {
		form.Set(k, v)
	}

	endpoint := strings.TrimRight(cfg.GatewayURL, "/") + epayMapiPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := paymentHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("easypay request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, epayResponseSize))
	if err != nil {
		return nil, err
	}

	var r epayMapiResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("unexpected easypay reply: %w", err)
	}
	if int(r.Code) != 1 {
		return nil, fmt.Errorf("easypay order creation failed: code=%d msg=%s", int(r.Code), r.Msg)
	}
	if r.Qrcode == "" && r.PayURL == "" && r.URLScheme == "" {
		return nil, errors.New("easypay order creation returned no payment handle")
	}
	return &epayOrder{TradeNo: r.TradeNo, Qrcode: r.Qrcode, PayURL: r.PayURL, URLScheme: r.URLScheme}, nil
}

// epayNotify is a verified notification (or browser return) payload.
type epayNotify struct {
	PID         string
	TradeNo     string
	OutTradeNo  string
	Type        string
	Name        string
	Money       string
	TradeStatus string
	Param       string
}

func (n *epayNotify) Paid() bool {
	// Some gateway builds only send TRADE_FINISHED (settled) instead of
	// TRADE_SUCCESS; both mean the money was taken, and ignoring the latter would
	// leave a paid order unfulfilled until the background re-check runs.
	return n.TradeStatus == epayTradeSuccess || n.TradeStatus == epayTradeFinished
}

// epayParseNotify verifies the signature of an incoming notify payload. The
// signature covers every supplied parameter except sign, sign_type and empty
// values, so extra parameters cannot ride along unauthenticated.
func epayParseNotify(values map[string]string, key string) (*epayNotify, error) {
	if key == "" {
		return nil, errors.New("easypay key is not configured")
	}
	sign := values["sign"]
	if sign == "" {
		return nil, errors.New("notification carried no signature")
	}
	if st := values["sign_type"]; st != "" && !strings.EqualFold(st, "MD5") {
		return nil, fmt.Errorf("unsupported sign_type %q", st)
	}
	if expected := epaySign(values, key); !strings.EqualFold(expected, sign) {
		return nil, errors.New("notification signature mismatch")
	}
	if values["out_trade_no"] == "" {
		return nil, errors.New("notification carried no out_trade_no")
	}
	return &epayNotify{
		PID:         values["pid"],
		TradeNo:     values["trade_no"],
		OutTradeNo:  values["out_trade_no"],
		Type:        values["type"],
		Name:        values["name"],
		Money:       values["money"],
		TradeStatus: values["trade_status"],
		Param:       values["param"],
	}, nil
}

// epayInt accepts both a JSON number and a JSON string holding one, because
// gateway builds are inconsistent about it.
type epayInt int

func (i *epayInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		*i = 0
		return nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		*i = 0
		return nil
	}
	*i = epayInt(n)
	return nil
}

type epayAPIResponse struct {
	Code       epayInt `json:"code"`
	Msg        string  `json:"msg"`
	TradeNo    string  `json:"trade_no"`
	OutTradeNo string  `json:"out_trade_no"`
	Money      string  `json:"money"`
	// Status is 1 for paid, 0 for unpaid.
	Status epayInt `json:"status"`
}

// epayOrderMissing reports whether a gateway query error message means the
// order simply does not exist yet (buyer has not submitted the cashier page).
// Such a state is "unpaid", never a transport failure.
func epayOrderMissing(msg string) bool {
	m := strings.ToLower(msg)
	for _, marker := range []string{"不存在", "not found", "not exist", "no such order", "订单号无效"} {
		if strings.Contains(m, marker) {
			return true
		}
	}
	return false
}

// epayOrderPaid asks the gateway whether a merchant order reference is paid.
// It is the authoritative settlement path for the status poll when the
// asynchronous notification cannot reach the server.
func epayOrderPaid(ctx context.Context, cfg epayConfig, outTradeNo string) (bool, string, error) {
	q := url.Values{}
	q.Set("act", "order")
	q.Set("pid", cfg.PID)
	q.Set("key", cfg.Key)
	q.Set("out_trade_no", outTradeNo)
	endpoint := strings.TrimRight(cfg.GatewayURL, "/") + epayQueryPath + "?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, "", err
	}
	resp, err := paymentHTTPClient().Do(req)
	if err != nil {
		return false, "", fmt.Errorf("easypay query failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, epayResponseSize))
	if err != nil {
		return false, "", err
	}
	var r epayAPIResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return false, "", fmt.Errorf("unexpected easypay reply: %w", err)
	}
	if int(r.Code) != 1 {
		// Gateways answer "order not found" until the buyer actually submits
		// the cashier page (or when checkout fell back to the signed form URL,
		// which creates the gateway order only on submit). That is a normal
		// unpaid state: report it as unpaid so polling continues instead of
		// surfacing a spurious error on the storefront.
		if epayOrderMissing(r.Msg) {
			return false, "", nil
		}
		return false, "", fmt.Errorf("easypay order query failed: code=%d msg=%s", int(r.Code), r.Msg)
	}
	if r.OutTradeNo != "" && r.OutTradeNo != outTradeNo {
		return false, "", fmt.Errorf("easypay replied for order %q, expected %q", r.OutTradeNo, outTradeNo)
	}
	return int(r.Status) == 1, r.Money, nil
}

// epayParseMoneyCents converts an easypay "money" string (yuan, at most two
// decimals) into cents. Malformed input is an error rather than a silent
// rounding, because the value is compared against the charged amount.
func epayParseMoneyCents(money string) (int64, error) {
	money = strings.TrimSpace(money)
	if money == "" {
		return 0, errors.New("empty amount")
	}
	neg := false
	if strings.HasPrefix(money, "-") {
		neg = true
		money = money[1:]
	}
	intPart := money
	fracPart := ""
	if i := strings.IndexByte(money, '.'); i >= 0 {
		intPart, fracPart = money[:i], money[i+1:]
	}
	// A negative fractional part ("1.-2") would otherwise be parsed as a subtraction
	// and silently yield 0.98; reject anything that is not plain digits.
	for _, c := range intPart {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("malformed amount %q", money)
		}
	}
	for _, c := range fracPart {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("malformed amount %q", money)
		}
	}
	if len(fracPart) > 2 {
		// Two decimals is the protocol. Extra zeros ("1.000") are tolerated, but a
		// truncated non-zero value would silently compare against a different
		// amount, so it is rejected instead.
		for _, c := range fracPart[2:] {
			if c != '0' {
				return 0, fmt.Errorf("malformed amount %q: more than two decimals", money)
			}
		}
		fracPart = fracPart[:2]
	}
	for len(fracPart) < 2 {
		fracPart += "0"
	}
	if intPart == "" {
		intPart = "0"
	}
	whole, err := strconv.ParseInt(intPart, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("malformed amount %q: %w", money, err)
	}
	frac, err := strconv.ParseInt(fracPart, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("malformed amount %q: %w", money, err)
	}
	total := whole*100 + frac
	if neg {
		total = -total
	}
	return total, nil
}

// epayCallbackURL rewrites the generic callback URL into the two endpoints
// easypay needs: an unauthenticated GET notification and the browser return
// that lands on the finance tab.
func epayCallbackURLs(callbackURL string) (notify string, returnURL string) {
	// The marker includes the /api/v4 prefix: the browser return has to land on
	// the storefront page (/settings), not on an API route. A site mounted under
	// a sub path keeps its prefix because only this segment is replaced.
	const marker = "/api/v4/vas/payment/callback/"
	notify = strings.Replace(callbackURL, marker, "/api/v4/vas/payment/callback_epay/", 1)
	returnURL = strings.Replace(callbackURL, marker, "/settings?tab=finance&trade_no=", 1)
	if !strings.Contains(notify, "callback_epay") || !strings.Contains(returnURL, "/settings?tab=finance") {
		// The callback path is built by paymentCallbackURL, but a customised
		// API prefix would defeat the string replacement; derive both endpoints
		// from the origin instead of handing the gateway an API URL.
		if parsed, err := url.Parse(callbackURL); err == nil && parsed.Host != "" {
			origin := parsed.Scheme + "://" + parsed.Host
			tradeNo := path.Base(parsed.Path)
			notify = origin + "/api/v4/vas/payment/callback_epay/" + tradeNo
			returnURL = origin + "/settings?tab=finance&trade_no=" + tradeNo
		}
	}
	return notify, returnURL
}

// epayPaymentAdapter implements the 易支付 aggregation gateway.
type epayPaymentAdapter struct{}

func (epayPaymentAdapter) Create(ctx context.Context, provider setting.PaymentProviderConfig,
	order *inventory.Payment, currency string, callbackURL string) (*PaymentSession, error) {
	cfg, err := epayConfigFromProvider(provider)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(currency, "CNY") {
		return nil, errors.New("easypay only settles in CNY")
	}

	notifyURL, returnURL := epayCallbackURLs(callbackURL)
	params := epayParams{
		OutTradeNo: order.TradeNo,
		NotifyURL:  notifyURL,
		ReturnURL:  returnURL,
		Name:       order.Name,
		Money:      formatMinorAmount(order.PriceUnit, 2),
		Param:      order.PriceID,
	}
	if gc, ok := ctx.(*gin.Context); ok {
		params.ClientIP = gc.ClientIP()
	}

	created, err := epayCreateOrder(ctx, cfg, params)
	if err != nil {
		// Gateways without mapi.php still accept a signed submit.php form; the
		// browser can open it directly as a cashier page.
		checkout, fallbackErr := epayBuildCheckout(cfg, params)
		if fallbackErr != nil {
			return nil, err
		}
		query := url.Values{}
		for k, v := range checkout.Params {
			query.Set(k, v)
		}
		return &PaymentSession{
			ProviderReferenceID: order.TradeNo,
			PaymentURL:          checkout.URL + "?" + query.Encode(),
		}, nil
	}

	session := &PaymentSession{ProviderReferenceID: created.TradeNo}
	if session.ProviderReferenceID == "" {
		session.ProviderReferenceID = order.TradeNo
	}
	switch {
	case created.Qrcode != "":
		session.QRCode = created.Qrcode
	case created.PayURL != "":
		session.PaymentURL = created.PayURL
	case created.URLScheme != "":
		session.PaymentURL = created.URLScheme
	}
	return session, nil
}

func (epayPaymentAdapter) Query(ctx context.Context, provider setting.PaymentProviderConfig,
	order *inventory.Payment, currency string) (*PaymentQueryResult, error) {
	cfg, err := epayConfigFromProvider(provider)
	if err != nil {
		return nil, err
	}

	paid, money, err := epayOrderPaid(ctx, cfg, order.TradeNo)
	if err != nil {
		return nil, err
	}
	result := &PaymentQueryResult{
		Paid:     paid,
		Currency: "CNY",
		TradeNo:  order.TradeNo,
	}
	switch {
	case !paid:
		// Unpaid: leave the amount zero, it is not validated.
	case money == "":
		// Some gateway builds omit money on the status query. The status flag
		// already confirms settlement, so fall back to the order amount instead of
		// failing validation with zero, which would strand a paid order.
		result.Amount = order.PriceUnit
	default:
		cents, parseErr := epayParseMoneyCents(money)
		if parseErr != nil {
			return nil, fmt.Errorf("easypay returned malformed amount %q: %w", money, parseErr)
		}
		result.Amount = cents
	}
	return result, nil
}

// parseEpayCallback verifies an asynchronous notification (GET) or the browser
// return (POST) and turns it into a payment query result.
func parseEpayCallback(provider setting.PaymentProviderConfig, request *http.Request,
	payment *inventory.Payment) (*PaymentQueryResult, error) {
	cfg, err := epayConfigFromProvider(provider)
	if err != nil {
		return nil, err
	}

	values := map[string]string{}
	for k, v := range request.URL.Query() {
		if len(v) > 0 {
			values[k] = v[0]
		}
	}
	if len(values) == 0 {
		if err := request.ParseForm(); err != nil {
			return nil, err
		}
		for k, v := range request.PostForm {
			if len(v) > 0 {
				values[k] = v[0]
			}
		}
	}

	notify, err := epayParseNotify(values, cfg.Key)
	if err != nil {
		return nil, err
	}
	if notify.OutTradeNo != payment.TradeNo {
		return nil, errors.New("easypay notification order mismatch")
	}
	if notify.PID != "" && cfg.PID != "" && notify.PID != cfg.PID {
		return nil, errors.New("easypay notification merchant mismatch")
	}
	cents, err := epayParseMoneyCents(notify.Money)
	if err != nil {
		return nil, err
	}
	return &PaymentQueryResult{
		Paid:                notify.Paid(),
		ProviderReferenceID: notify.TradeNo,
		Amount:              cents,
		Currency:            "CNY",
		TradeNo:             notify.OutTradeNo,
	}, nil
}
