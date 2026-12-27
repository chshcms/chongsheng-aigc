package billing

import (
	"bytes"
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/skip2/go-qrcode"
	"gorm.io/gorm"
)

const (
	alipayGateway    = "https://openapi.alipay.com/gateway.do"
	wechatPayBaseURL = "https://api.mch.weixin.qq.com"
)

// onlinePaymentProvider 基于后台收款配置的在线支付适配器：
// 支付宝支持电脑网站 / 手机网站 / 当面付；微信支付使用 APIv3 Native 扫码。
type onlinePaymentProvider struct {
	svc *Service
}

// NewOnlinePaymentProvider 创建在线支付适配器。
func NewOnlinePaymentProvider(svc *Service) PaymentProvider { return onlinePaymentProvider{svc: svc} }

func (p onlinePaymentProvider) Name() string { return "online" }

func (p onlinePaymentProvider) Create(ctx context.Context, req PaymentRequest) (*PaymentIntent, error) {
	order := req.Order
	if order == nil {
		return nil, core.BadRequest("订单不能为空")
	}
	settingID := strings.TrimSpace(req.SettingID)
	if settingID == "" {
		settingID = paymentSettingID
	}
	cfg, version, err := p.svc.loadPaymentConfigWithVersion(ctx, settingID)
	if err != nil {
		return nil, err
	}
	if req.ConfigVer == "" {
		req.ConfigVer = version
	}
	if req.SettingID == "" {
		req.SettingID = settingID
	}
	var intent *PaymentIntent
	switch order.Channel {
	case OrderChannelAlipay:
		if !channelReady(cfg, OrderChannelAlipay) {
			return disabledIntent(order, "当前收款主体未启用支付宝收款，请线下付款后联系管理员确认到账"), nil
		}
		intent, err = p.alipay(ctx, order, cfg.Alipay, req)
	case OrderChannelWechat:
		if !channelReady(cfg, OrderChannelWechat) {
			return disabledIntent(order, "当前收款主体未启用微信收款，请线下付款后联系管理员确认到账"), nil
		}
		intent, err = p.wechat(ctx, order, cfg.Wechat, req)
	default:
		return disabledIntent(order, "请选择支付宝或微信支付"), nil
	}
	if err != nil {
		return nil, err
	}
	p.svc.savePaymentTxn(ctx, order, intent.Provider, req.SettingID, req.ConfigVer, req.Scene)
	return intent, nil
}

func disabledIntent(order *Order, remark string) *PaymentIntent {
	return &PaymentIntent{
		OrderID: order.ID, OrderNo: order.OrderNo, Amount: order.Amount,
		Channel: order.Channel, Enabled: false, Remark: remark,
	}
}

func paymentNotifyURL(base, channel, settingID string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	u := base + "/api/v1/open/payment/" + channel + "/notify"
	if strings.TrimSpace(settingID) != "" {
		u += "?sid=" + url.QueryEscape(settingID)
	}
	return u
}

func orderSubject(order *Order) string {
	if strings.TrimSpace(order.Remark) != "" {
		return order.Remark
	}
	if order.Kind == OrderKindSubscription {
		return "套餐订阅 " + order.OrderNo
	}
	return "钱包充值 " + order.OrderNo
}

func yuanAmount(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', 2, 64)
}

// qrDataURL 将二维码内容渲染为 PNG data URL，前端可直接展示。
func qrDataURL(content string) string {
	if strings.TrimSpace(content) == "" {
		return ""
	}
	png, err := qrcode.Encode(content, qrcode.Medium, 320)
	if err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
}

// PayChannels 返回平台已启用且配置完整的在线支付渠道。
func (s *Service) PayChannels(ctx context.Context) map[string]bool {
	out := map[string]bool{"alipay": false, "wechat": false}
	tenantID := ""
	if tc := core.TenantFrom(ctx); tc != nil {
		tenantID = tc.ID
	}
	// 站点自建收款配置优先，未启用时回退平台配置。
	if tenantID != "" {
		if cfg, err := s.loadPaymentConfig(ctx, tenantPaymentSettingID(tenantID)); err == nil {
			out[OrderChannelAlipay] = channelReady(cfg, OrderChannelAlipay)
			out[OrderChannelWechat] = channelReady(cfg, OrderChannelWechat)
		}
	}
	if cfg, err := s.loadPaymentConfig(ctx, paymentSettingID); err == nil {
		if !out[OrderChannelAlipay] {
			out[OrderChannelAlipay] = channelReady(cfg, OrderChannelAlipay)
		}
		if !out[OrderChannelWechat] {
			out[OrderChannelWechat] = channelReady(cfg, OrderChannelWechat)
		}
	}
	return out
}

// EnsurePayChannel 校验在线支付渠道是否可用，避免未开启时生成无效订单。
func (s *Service) EnsurePayChannel(ctx context.Context, channel string) error {
	channel = strings.TrimSpace(channel)
	if channel != OrderChannelAlipay && channel != OrderChannelWechat {
		return nil
	}
	if s.PayChannels(ctx)[channel] {
		return nil
	}
	if channel == OrderChannelAlipay {
		return core.BadRequest("当前收款主体未开启支付宝收款，请选择线下转账或联系管理员")
	}
	return core.BadRequest("当前收款主体未开启微信收款，请选择线下转账或联系管理员")
}

// ---------- 支付宝 ----------

// alipay 生成支付宝支付意图。
func (p onlinePaymentProvider) alipay(ctx context.Context, order *Order, cfg PaymentChannelConfig, req PaymentRequest) (*PaymentIntent, error) {
	method := cfg.Method
	if method == "" || method == AlipayMethodAuto {
		if req.ClientType == "mobile" {
			method = AlipayMethodWap
		} else {
			method = AlipayMethodPage
		}
	}
	expire := nowUTC().Add(30 * time.Minute)
	intent := &PaymentIntent{
		Provider: "alipay", OrderID: order.ID, OrderNo: order.OrderNo, Amount: order.Amount,
		Channel: OrderChannelAlipay, Enabled: true, ExpiresAt: &expire,
		Remark: "支付完成后自动到账",
	}
	params := map[string]string{
		"app_id":     cfg.AppID,
		"charset":    "utf-8",
		"format":     "JSON",
		"sign_type":  "RSA2",
		"timestamp":  time.Now().Format("2006-01-02 15:04:05"),
		"version":    "1.0",
		"notify_url": paymentNotifyURL(req.NotifyBaseURL, "alipay", req.SettingID),
	}
	biz := map[string]any{
		"out_trade_no": order.OrderNo,
		"total_amount": yuanAmount(order.Amount),
		"subject":      orderSubject(order),
	}
	if method == AlipayMethodFace {
		params["method"] = "alipay.trade.precreate"
		biz["timeout_express"] = "30m"
		raw, _ := json.Marshal(biz)
		params["biz_content"] = string(raw)
		resp, err := alipayRequest(ctx, cfg, params)
		if err != nil {
			return nil, err
		}
		var out struct {
			Code   string `json:"code"`
			Msg    string `json:"msg"`
			QRCode string `json:"qr_code"`
		}
		if err := json.Unmarshal(resp, &out); err != nil {
			return nil, core.Internal(err)
		}
		if out.Code != "10000" || out.QRCode == "" {
			return nil, core.BadRequest("支付宝下单失败：" + out.Msg)
		}
		intent.QRContent = out.QRCode
		intent.QRCode = qrDataURL(out.QRCode)
		return intent, nil
	}
	if method == AlipayMethodWap {
		params["method"] = "alipay.trade.wap.pay"
		biz["product_code"] = "QUICK_WAP_WAY"
	} else {
		params["method"] = "alipay.trade.page.pay"
		biz["product_code"] = "FAST_INSTANT_TRADE_PAY"
	}
	raw, _ := json.Marshal(biz)
	params["biz_content"] = string(raw)
	signed, err := alipaySignParams(cfg.PrivateKey, params)
	if err != nil {
		return nil, core.Internal(err)
	}
	intent.PayURL = alipayGateway + "?" + encodeParams(signed)
	return intent, nil
}

// alipayRequest 以表单方式调用支付宝网关并提取业务响应体。
func alipayRequest(ctx context.Context, cfg PaymentChannelConfig, params map[string]string) ([]byte, error) {
	signed, err := alipaySignParams(cfg.PrivateKey, params)
	if err != nil {
		return nil, core.Internal(err)
	}
	form := url.Values{}
	for k, v := range signed {
		form.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, alipayGateway, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, core.Internal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=utf-8")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, core.BadRequest("支付宝接口请求失败：" + err.Error())
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, core.Internal(err)
	}
	return extractAlipayResponse(body, params["method"])
}

// extractAlipayResponse 提取 gateway.do 响应中对应业务节点的内容。
func extractAlipayResponse(body []byte, method string) ([]byte, error) {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(body, &all); err != nil {
		return nil, core.Internal(err)
	}
	key := strings.ReplaceAll(method, ".", "_") + "_response"
	raw, ok := all[key]
	if !ok {
		return nil, core.BadRequest("支付宝返回数据异常")
	}
	return raw, nil
}

func alipaySignParams(privateKey string, params map[string]string) (map[string]string, error) {
	signed := make(map[string]string, len(params)+1)
	for k, v := range params {
		if k == "sign" || v == "" {
			continue
		}
		signed[k] = v
	}
	sign, err := rsaSignBase64(privateKey, signContent(signed))
	if err != nil {
		return nil, err
	}
	signed["sign"] = sign
	return signed, nil
}

func signContent(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if k == "sign" || v == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+params[k])
	}
	return strings.Join(parts, "&")
}

func encodeParams(params map[string]string) string {
	values := url.Values{}
	for k, v := range params {
		values.Set(k, v)
	}
	return values.Encode()
}

// verifyAlipayNotify 使用支付宝公钥校验异步通知签名。
func verifyAlipayNotify(cfg PaymentChannelConfig, form url.Values) bool {
	sign := strings.TrimSpace(form.Get("sign"))
	if sign == "" || cfg.PublicKey == "" {
		return false
	}
	params := make(map[string]string, len(form))
	for k, v := range form {
		if k == "sign" || k == "sign_type" || len(v) == 0 {
			continue
		}
		params[k] = v[0]
	}
	pub, err := parseRSAPublicKey(cfg.PublicKey)
	if err != nil {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(sign)
	if err != nil {
		return false
	}
	sum := sha256.Sum256([]byte(signContent(params)))
	return rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig) == nil
}

// AlipayQuery 主动查询支付宝交易状态，用于支付后轮询兜底。
func (s *Service) AlipayQuery(ctx context.Context, cfg PaymentChannelConfig, orderNo string) (bool, string, error) {
	params := map[string]string{
		"app_id":      cfg.AppID,
		"charset":     "utf-8",
		"format":      "JSON",
		"sign_type":   "RSA2",
		"timestamp":   time.Now().Format("2006-01-02 15:04:05"),
		"version":     "1.0",
		"method":      "alipay.trade.query",
		"biz_content": `{"out_trade_no":"` + orderNo + `"}`,
	}
	resp, err := alipayRequest(ctx, cfg, params)
	if err != nil {
		return false, "", err
	}
	var out struct {
		Code        string `json:"code"`
		TradeStatus string `json:"trade_status"`
		TradeNo     string `json:"trade_no"`
	}
	if err := json.Unmarshal(resp, &out); err != nil {
		return false, "", err
	}
	paid := out.Code == "10000" && (out.TradeStatus == "TRADE_SUCCESS" || out.TradeStatus == "TRADE_FINISHED")
	return paid, out.TradeNo, nil
}

// ---------- 微信支付（APIv3 Native） ----------

func (p onlinePaymentProvider) wechat(ctx context.Context, order *Order, cfg PaymentChannelConfig, req PaymentRequest) (*PaymentIntent, error) {
	expire := nowUTC().Add(30 * time.Minute)
	intent := &PaymentIntent{
		Provider: "wechat", OrderID: order.ID, OrderNo: order.OrderNo, Amount: order.Amount,
		Channel: OrderChannelWechat, Enabled: true, ExpiresAt: &expire,
		Remark: "请使用微信扫码支付，支付完成后自动到账",
	}
	payload := map[string]any{
		"appid":        cfg.AppID,
		"mchid":        cfg.MchID,
		"description":  orderSubject(order),
		"out_trade_no": order.OrderNo,
		"notify_url":   paymentNotifyURL(req.NotifyBaseURL, "wechat", req.SettingID),
		"amount": map[string]any{
			"total":    int(math.Round(order.Amount * 100)),
			"currency": "CNY",
		},
	}
	body, err := wechatRequest(ctx, cfg, http.MethodPost, "/v3/pay/transactions/native", payload)
	if err != nil {
		return nil, err
	}
	var out struct {
		CodeURL string `json:"code_url"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, core.Internal(err)
	}
	if out.CodeURL == "" {
		return nil, core.BadRequest("微信下单失败，请稍后重试")
	}
	intent.QRContent = out.CodeURL
	intent.QRCode = qrDataURL(out.CodeURL)
	return intent, nil
}

func wechatRequest(ctx context.Context, cfg PaymentChannelConfig, method, path string, payload any) ([]byte, error) {
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return nil, core.Internal(err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, wechatPayBaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, core.Internal(err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	auth, err := wechatAuthorization(cfg, method, path, string(body))
	if err != nil {
		return nil, core.Internal(err)
	}
	req.Header.Set("Authorization", auth)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, core.BadRequest("微信支付接口请求失败：" + err.Error())
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, core.Internal(err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, core.BadRequest(fmt.Sprintf("微信支付接口错误(%d)：%s", resp.StatusCode, strings.TrimSpace(string(data))))
	}
	return data, nil
}

func wechatAuthorization(cfg PaymentChannelConfig, method, path, body string) (string, error) {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := strings.ToUpper(core.NewID())
	message := method + "\n" + path + "\n" + timestamp + "\n" + nonce + "\n" + body + "\n"
	signature, err := rsaSignBase64(cfg.PrivateKey, message)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`WECHATPAY2-SHA256-RSA2048 mchid="%s",nonce_str="%s",signature="%s",timestamp="%s",serial_no="%s"`,
		cfg.MchID, nonce, signature, timestamp, cfg.CertSerialNo), nil
}

// WechatQuery 主动查询微信订单状态。
func (s *Service) WechatQuery(ctx context.Context, cfg PaymentChannelConfig, orderNo string) (bool, string, error) {
	path := "/v3/pay/transactions/out-trade-no/" + url.PathEscape(orderNo) + "?mchid=" + url.QueryEscape(cfg.MchID)
	body, err := wechatRequest(ctx, cfg, http.MethodGet, path, nil)
	if err != nil {
		return false, "", err
	}
	var out struct {
		TradeState    string `json:"trade_state"`
		TransactionID string `json:"transaction_id"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return false, "", err
	}
	return out.TradeState == "SUCCESS", out.TransactionID, nil
}

type wechatNotifyBody struct {
	EventType string `json:"event_type"`
	Resource  struct {
		Algorithm      string `json:"algorithm"`
		Ciphertext     string `json:"ciphertext"`
		AssociatedData string `json:"associated_data"`
		Nonce          string `json:"nonce"`
	} `json:"resource"`
}

type wechatNotifyResource struct {
	OutTradeNo    string `json:"out_trade_no"`
	TransactionID string `json:"transaction_id"`
	TradeState    string `json:"trade_state"`
}

// verifyWechatNotify 校验回调签名；未配置微信支付公钥时跳过（仍需 APIv3 密钥解密）。
func verifyWechatNotify(cfg PaymentChannelConfig, timestamp, nonce, signature string, body []byte) bool {
	if cfg.PublicKey == "" {
		return true
	}
	if timestamp == "" || nonce == "" || signature == "" {
		return false
	}
	pub, err := parseRSAPublicKey(cfg.PublicKey)
	if err != nil {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return false
	}
	message := timestamp + "\n" + nonce + "\n" + string(body) + "\n"
	sum := sha256.Sum256([]byte(message))
	return rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig) == nil
}

// decryptWechatResource 使用 APIv3 密钥解密回调资源。
func decryptWechatResource(apiKey, ciphertext, nonce, associatedData string) ([]byte, error) {
	key := []byte(apiKey)
	if len(key) != 32 {
		return nil, errors.New("APIv3 密钥长度需为 32 字节")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, []byte(nonce), data, []byte(associatedData))
}

// ---------- 密钥解析 ----------

func rsaSignBase64(privateKey, content string) (string, error) {
	key, err := parseRSAPrivateKey(privateKey)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(content))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

func parseRSAPrivateKey(raw string) (*rsa.PrivateKey, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("未配置应用私钥")
	}
	block := decodePEM(raw, "PRIVATE KEY")
	if block == nil {
		block = decodePEM(raw, "RSA PRIVATE KEY")
	}
	if block == nil {
		return nil, errors.New("应用私钥格式不正确")
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if rsaKey, ok := key.(*rsa.PrivateKey); ok {
			return rsaKey, nil
		}
		return nil, errors.New("应用私钥不是 RSA 密钥")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, errors.New("应用私钥解析失败")
}

func parseRSAPublicKey(raw string) (*rsa.PublicKey, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("未配置支付公钥")
	}
	block := decodePEM(raw, "PUBLIC KEY")
	if block == nil {
		return nil, errors.New("支付公钥格式不正确")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		if rsaKey, rerr := x509.ParsePKCS1PublicKey(block.Bytes); rerr == nil {
			return rsaKey, nil
		}
		return nil, err
	}
	rsaKey, ok := key.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("支付公钥不是 RSA 密钥")
	}
	return rsaKey, nil
}

// decodePEM 兼容带/不带 PEM 头的密钥文本。
func decodePEM(raw, typ string) *pem.Block {
	if strings.Contains(raw, "-----BEGIN") {
		block, _ := pem.Decode([]byte(raw))
		return block
	}
	compact := strings.Join(strings.Fields(raw), "")
	if compact == "" {
		return nil
	}
	var lines []string
	for len(compact) > 64 {
		lines = append(lines, compact[:64])
		compact = compact[64:]
	}
	lines = append(lines, compact)
	text := "-----BEGIN " + typ + "-----\n" + strings.Join(lines, "\n") + "\n-----END " + typ + "-----"
	block, _ := pem.Decode([]byte(text))
	return block
}

// ---------- 交易记录与到账确认 ----------

func (s *Service) savePaymentTxn(ctx context.Context, order *Order, provider, settingID, configVer, scene string) {
	now := nowUTC()
	db := s.db.WithContext(ctx)
	var txn PaymentTxn
	err := db.Where("order_no = ?", order.OrderNo).First(&txn).Error
	if err != nil {
		txn = PaymentTxn{ID: core.NewID(), OrderNo: order.OrderNo, Status: OrderPending, CreatedAt: now}
	}
	txn.OrderID = order.ID
	txn.TenantID = order.TenantID
	txn.Channel = order.Channel
	txn.Provider = provider
	txn.SettingID = settingID
	txn.ConfigVer = configVer
	txn.Scene = scene
	txn.Amount = order.Amount
	txn.UpdatedAt = now
	_ = db.Save(&txn).Error
}

// ConfirmPaidOrder 支付回调/查单成功后将订单置为已支付并入账。
func (s *Service) ConfirmPaidOrder(ctx context.Context, orderNo, tradeNo string) error {
	var txn PaymentTxn
	if err := s.db.WithContext(ctx).Where("order_no = ?", orderNo).First(&txn).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("支付交易不存在")
		}
		return core.Internal(err)
	}
	if txn.Status == OrderPaid {
		return nil
	}
	tc, err := s.tenantContext(ctx, txn.TenantID)
	if err != nil {
		return err
	}
	tctx := core.WithTenant(ctx, tc)
	if txn.Scene == "app_order" {
		if s.appConfirm == nil {
			return core.BadRequest("应用订单支付确认未配置")
		}
		if err := s.appConfirm(tctx, txn.TenantID, txn.OrderID, txn.OrderNo, tradeNo); err != nil {
			return err
		}
		return s.markTxnPaid(ctx, &txn, tradeNo)
	}
	var order Order
	if err := s.conn(tctx).Where("id = ?", txn.OrderID).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// 订单号同时可能属于 C 端充值 / 会员订单。
			return s.confirmPaidClientOrder(tctx, ctx, txn, tradeNo)
		}
		return core.Internal(err)
	}
	if order.Status == OrderPaid {
		return s.markTxnPaid(ctx, &txn, tradeNo)
	}
	if order.Status != OrderPending {
		return core.Conflict("订单状态不允许确认")
	}
	if err := s.confirmOrder(tctx, &order, nowUTC(), ""); err != nil {
		return err
	}
	return s.markTxnPaid(ctx, &txn, tradeNo)
}

// confirmPaidClientOrder 支付回调命中 C 端订单时确认到账并发放权益。
func (s *Service) confirmPaidClientOrder(tctx, ctx context.Context, txn PaymentTxn, tradeNo string) error {
	var order ClientOrder
	if err := s.conn(tctx).Where("id = ?", txn.OrderID).First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("订单不存在")
		}
		return core.Internal(err)
	}
	if order.Status == OrderPaid {
		return s.markTxnPaid(ctx, &txn, tradeNo)
	}
	if order.Status != OrderPending {
		return core.Conflict("订单状态不允许确认")
	}
	if err := s.conn(tctx).Transaction(func(tx *gorm.DB) error {
		return s.settleClientOrderTx(tx, &order, nowUTC())
	}); err != nil {
		return err
	}
	return s.markTxnPaid(ctx, &txn, tradeNo)
}

func (s *Service) markTxnPaid(ctx context.Context, txn *PaymentTxn, tradeNo string) error {
	now := nowUTC()
	txn.Status = OrderPaid
	txn.TradeNo = tradeNo
	txn.PaidAt = &now
	txn.UpdatedAt = now
	if err := s.db.WithContext(ctx).Save(txn).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// syncOrderPayment 对待支付订单主动查单，作为异步通知的兜底。
func (s *Service) syncOrderPayment(ctx context.Context, order *Order) {
	if order.Status != OrderPending {
		return
	}
	var txn PaymentTxn
	if err := s.db.WithContext(ctx).Where("order_no = ?", order.OrderNo).First(&txn).Error; err != nil {
		return
	}
	if txn.Status == OrderPaid {
		return
	}
	cfg, err := s.loadPaymentConfig(ctx, txn.SettingID)
	if err != nil {
		return
	}
	var paid bool
	var tradeNo string
	switch txn.Provider {
	case "alipay":
		paid, tradeNo, err = s.AlipayQuery(ctx, cfg.Alipay, order.OrderNo)
	case "wechat":
		paid, tradeNo, err = s.WechatQuery(ctx, cfg.Wechat, order.OrderNo)
	}
	if err != nil || !paid {
		return
	}
	_ = s.ConfirmPaidOrder(ctx, order.OrderNo, tradeNo)
}
