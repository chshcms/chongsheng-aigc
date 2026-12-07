package billing_test

import (
	"context"
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/billing"
)

func TestPaymentConfigRoundTrip(t *testing.T) {
	svc, db, _ := setupBilling(t)
	cipher, err := core.NewCipher([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	svc.SetCipher(cipher)

	// 未配置时返回空视图。
	view, err := svc.PaymentConfigView(context.Background())
	if err != nil || view.Alipay.Enabled || view.Wechat.Enabled {
		t.Fatalf("empty config: %+v err=%v", view, err)
	}

	view, err = svc.SavePaymentConfig(context.Background(), billing.PaymentConfig{
		Alipay: billing.PaymentChannelConfig{Enabled: true, AppID: "2021000000", PrivateKey: "alipay-key", PublicKey: "alipay-pub"},
		Wechat: billing.PaymentChannelConfig{Enabled: true, MchID: "1900000", AppID: "wx000", APIKey: "wx-key", PrivateKey: "wx-private"},
	})
	if err != nil {
		t.Fatalf("save config: %v", err)
	}
	if !view.Alipay.Enabled || !view.Alipay.HasPrivateKey || view.Alipay.AppID != "2021000000" {
		t.Fatalf("alipay view unexpected: %+v", view.Alipay)
	}
	if !view.Wechat.HasAPIKey || !view.Wechat.HasPrivateKey || view.Wechat.MchID != "1900000" {
		t.Fatalf("wechat view unexpected: %+v", view.Wechat)
	}

	// 密钥留空时保留原值。
	view, err = svc.SavePaymentConfig(context.Background(), billing.PaymentConfig{
		Alipay: billing.PaymentChannelConfig{Enabled: true, AppID: "2021000001"},
		Wechat: billing.PaymentChannelConfig{Enabled: true, MchID: "1900001"},
	})
	if err != nil {
		t.Fatalf("save again: %v", err)
	}
	if !view.Alipay.HasPrivateKey || view.Alipay.AppID != "2021000001" || !view.Wechat.HasAPIKey {
		t.Fatalf("secrets should be kept: %+v", view)
	}

	// 启用但缺少必填项时拒绝保存。
	if _, err := svc.SavePaymentConfig(context.Background(), billing.PaymentConfig{
		Alipay: billing.PaymentChannelConfig{Enabled: true, AppID: "", PrivateKey: ""},
	}); err == nil {
		t.Fatal("enabled alipay without appId should fail")
	}

	// 加密落库：直接读表不应出现明文密钥。
	var row billing.PaymentSetting
	if err := db.Where("id = ?", "default").First(&row).Error; err != nil {
		t.Fatalf("load row: %v", err)
	}
	if row.ConfigEnc == "" || row.ConfigEnc == "alipay-key" {
		t.Fatalf("config should be encrypted, got %q", row.ConfigEnc)
	}
}
