package billing

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

// AlipayNotify 支付宝异步通知：验签通过后确认订单到账。
func (h *Handler) AlipayNotify(c *gin.Context) {
	ctx := c.Request.Context()
	_ = c.Request.ParseForm()
	form := c.Request.PostForm
	orderNo := form.Get("out_trade_no")
	if orderNo == "" {
		c.String(http.StatusOK, "failure")
		return
	}
	settingID := c.Query("sid")
	if settingID == "" {
		// 兼容旧通知地址：按交易记录绑定的收款配置读取。
		var txn PaymentTxn
		if err := h.svc.db.WithContext(ctx).Where("order_no = ?", orderNo).First(&txn).Error; err == nil && txn.SettingID != "" {
			settingID = txn.SettingID
		}
	}
	cfg, err := h.svc.loadPaymentConfig(ctx, settingID)
	if err != nil {
		c.String(http.StatusOK, "failure")
		return
	}
	if !verifyAlipayNotify(cfg.Alipay, form) {
		// 未配置支付宝公钥或验签失败时，改用主动查单确认，避免伪造通知。
		paid, _, err := h.svc.AlipayQuery(ctx, cfg.Alipay, orderNo)
		if err != nil || !paid {
			c.String(http.StatusOK, "failure")
			return
		}
		if err := h.svc.ConfirmPaidOrder(ctx, orderNo, form.Get("trade_no")); err != nil {
			c.String(http.StatusOK, "failure")
			return
		}
		c.String(http.StatusOK, "success")
		return
	}
	status := form.Get("trade_status")
	if status != "TRADE_SUCCESS" && status != "TRADE_FINISHED" {
		c.String(http.StatusOK, "success")
		return
	}
	if err := h.svc.ConfirmPaidOrder(ctx, orderNo, form.Get("trade_no")); err != nil {
		c.String(http.StatusOK, "failure")
		return
	}
	c.String(http.StatusOK, "success")
}

// WechatNotify 微信支付 APIv3 回调：验签、解密后确认订单到账。
func (h *Handler) WechatNotify(c *gin.Context) {
	ctx := c.Request.Context()
	settingID := c.Query("sid")
	cfg, err := h.svc.loadPaymentConfig(ctx, settingID)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"code": "FAIL", "message": "配置读取失败"})
		return
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "请求体读取失败"})
		return
	}
	if !verifyWechatNotify(cfg.Wechat,
		c.GetHeader("Wechatpay-Timestamp"), c.GetHeader("Wechatpay-Nonce"), c.GetHeader("Wechatpay-Signature"), body) {
		c.JSON(http.StatusUnauthorized, gin.H{"code": "FAIL", "message": "签名验证失败"})
		return
	}
	var notify wechatNotifyBody
	if err := json.Unmarshal(body, &notify); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "通知数据格式错误"})
		return
	}
	if notify.EventType != "" && notify.EventType != "TRANSACTION.SUCCESS" {
		c.JSON(http.StatusOK, gin.H{"code": "SUCCESS", "message": "成功"})
		return
	}
	plain, err := decryptWechatResource(cfg.Wechat.APIKey, notify.Resource.Ciphertext, notify.Resource.Nonce, notify.Resource.AssociatedData)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "通知数据解密失败"})
		return
	}
	var res wechatNotifyResource
	if err := json.Unmarshal(plain, &res); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "通知数据解析失败"})
		return
	}
	if res.TradeState != "" && res.TradeState != "SUCCESS" {
		c.JSON(http.StatusOK, gin.H{"code": "SUCCESS", "message": "成功"})
		return
	}
	if err := h.svc.ConfirmPaidOrder(ctx, res.OutTradeNo, res.TransactionID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": "FAIL", "message": "订单更新失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": "SUCCESS", "message": "成功"})
}
