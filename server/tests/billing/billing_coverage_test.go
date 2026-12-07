package billing_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/ai"
	"github.com/chongsheng-aigc/server/internal/module/billing"
	"github.com/gin-gonic/gin"
)

// callBilling 以给定的上下文调用 handler，便于构造租户/主体身份。
func callBilling(t *testing.T, h gin.HandlerFunc, ctx context.Context, method, target, body string, params gin.Params) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	c.Request = req.WithContext(ctx)
	c.Params = params
	h(c)
	return w
}

func decodeData(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var resp struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v, body=%s", err, w.Body.String())
	}
	if resp.Code != 0 {
		t.Fatalf("unexpected code %d, body=%s", resp.Code, w.Body.String())
	}
	out := map[string]any{}
	if len(resp.Data) > 0 && string(resp.Data) != "null" {
		if err := json.Unmarshal(resp.Data, &out); err != nil {
			t.Fatalf("decode data: %v, data=%s", err, string(resp.Data))
		}
	}
	return out
}

func decodeList(t *testing.T, w *httptest.ResponseRecorder) []any {
	t.Helper()
	var resp struct {
		Code int   `json:"code"`
		Data []any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode list: %v, body=%s", err, w.Body.String())
	}
	if resp.Code != 0 {
		t.Fatalf("unexpected code %d, body=%s", resp.Code, w.Body.String())
	}
	return resp.Data
}

func decodePage(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	return decodeData(t, w)
}

func clientCtx(ctx context.Context) context.Context {
	return core.WithAuth(ctx, &core.AuthContext{SubjectType: core.SubjectEndUser, SubjectID: "u1", Name: "User One"})
}

// TestBillingPlanHandlers 覆盖套餐 CRUD 的 HTTP 入口与校验分支。
func TestBillingPlanHandlers(t *testing.T) {
	svc, _, ctx := setupBilling(t)
	h := billing.NewHandler(svc)

	if got := callBilling(t, h.PlatformPlans, ctx, http.MethodGet, "/plans", "", nil); got.Code != http.StatusOK {
		t.Fatalf("list plans: %s", got.Body.String())
	}
	if got := callBilling(t, h.SavePlan, ctx, http.MethodPost, "/plans", "{bad", nil); got.Code != http.StatusBadRequest {
		t.Fatalf("invalid body should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.SavePlan, ctx, http.MethodPost, "/plans",
		`{"code":"9bad","name":"x"}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("invalid code should 400: %s", got.Body.String())
	}
	created := callBilling(t, h.SavePlan, ctx, http.MethodPost, "/plans",
		`{"code":"growth","name":"成长版","price":199,"periodDays":30,"quota":{"chat":10000},"features":["专属"]}`, nil)
	if created.Code != http.StatusOK {
		t.Fatalf("create plan: %s", created.Body.String())
	}
	data := decodeData(t, created)
	planID, _ := data["id"].(string)
	if planID == "" {
		t.Fatalf("missing plan id: %v", data)
	}
	if got := callBilling(t, h.SavePlan, ctx, http.MethodPost, "/plans",
		`{"code":"growth","name":"重复"}`, nil); got.Code != http.StatusConflict {
		t.Fatalf("duplicate code should 409: %s", got.Body.String())
	}
	if got := callBilling(t, h.SavePlan, ctx, http.MethodPut, "/plans/"+planID,
		`{"code":"growth","name":"成长版2","price":209,"periodDays":60,"status":"disabled"}`, gin.Params{{Key: "id", Value: planID}}); got.Code != http.StatusOK {
		t.Fatalf("update plan: %s", got.Body.String())
	}
	if got := callBilling(t, h.SavePlan, ctx, http.MethodPut, "/plans/missing",
		`{"code":"ghost","name":"幽灵"}`, gin.Params{{Key: "id", Value: "missing"}}); got.Code != http.StatusNotFound {
		t.Fatalf("update missing plan should 404: %s", got.Body.String())
	}
	if got := callBilling(t, h.DeletePlan, ctx, http.MethodDelete, "/plans/"+planID, "", gin.Params{{Key: "id", Value: planID}}); got.Code != http.StatusOK {
		t.Fatalf("delete plan: %s", got.Body.String())
	}
	if got := callBilling(t, h.DeletePlan, ctx, http.MethodDelete, "/plans/missing", "", gin.Params{{Key: "id", Value: "missing"}}); got.Code != http.StatusNotFound {
		t.Fatalf("delete missing should 404: %s", got.Body.String())
	}
	// free 套餐已被租户订阅，删除应冲突。
	plans, err := svc.ListPlans(context.Background(), false)
	if err != nil {
		t.Fatalf("list plans: %v", err)
	}
	for _, p := range plans {
		if p.Code == "free" {
			if got := callBilling(t, h.DeletePlan, ctx, http.MethodDelete, "/plans/"+p.ID, "", gin.Params{{Key: "id", Value: p.ID}}); got.Code != http.StatusConflict {
				t.Fatalf("delete subscribed plan should 409: %s", got.Body.String())
			}
		}
	}
}

// TestBillingPriceHandlers 覆盖价目保存与查询入口。
func TestBillingPriceHandlers(t *testing.T) {
	svc, _, ctx := setupBilling(t)
	h := billing.NewHandler(svc)

	if got := callBilling(t, h.SavePrice, ctx, http.MethodPost, "/prices", "{}", nil); got.Code != http.StatusBadRequest {
		t.Fatalf("empty capability should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.SavePrice, ctx, http.MethodPost, "/prices",
		`{"capability":"image","model":"custom-img","unit":"张","costPrice":0.1,"inboundPrice":0.2,"suggestPrice":0.3}`, nil); got.Code != http.StatusOK {
		t.Fatalf("save price: %s", got.Body.String())
	}
	list := callBilling(t, h.PlatformPrices, ctx, http.MethodGet, "/prices?capability=image", "", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list prices: %s", list.Body.String())
	}
	rows := decodeList(t, list)
	if len(rows) < 2 {
		t.Fatalf("expected image prices, got %d", len(rows))
	}
}

// TestBillingTenantOrderFlow 覆盖租户订阅、充值、支付、取消、看板与流水入口。
func TestBillingTenantOrderFlow(t *testing.T) {
	svc, _, ctx := setupBilling(t)
	h := billing.NewHandler(svc)

	if got := callBilling(t, h.TenantPlans, ctx, http.MethodGet, "/tenant/plans", "", nil); got.Code != http.StatusOK {
		t.Fatalf("tenant plans: %s", got.Body.String())
	}
	sub := callBilling(t, h.Subscribe, ctx, http.MethodPost, "/tenant/subscribe", `{"planCode":"starter"}`, nil)
	if sub.Code != http.StatusOK {
		t.Fatalf("subscribe: %s", sub.Body.String())
	}
	subID, _ := decodeData(t, sub)["id"].(string)
	if subID == "" {
		t.Fatalf("missing subscription order id")
	}
	if got := callBilling(t, h.Subscribe, ctx, http.MethodPost, "/tenant/subscribe", `{}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("missing plan code should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.Subscribe, ctx, http.MethodPost, "/tenant/subscribe", `{"planCode":"nope"}`, nil); got.Code != http.StatusNotFound {
		t.Fatalf("unknown plan should 404: %s", got.Body.String())
	}
	// 免费套餐直接生效。
	if got := callBilling(t, h.Subscribe, ctx, http.MethodPost, "/tenant/subscribe", `{"planCode":"free"}`, nil); got.Code != http.StatusOK {
		t.Fatalf("free subscribe: %s", got.Body.String())
	}

	recharge := callBilling(t, h.Recharge, ctx, http.MethodPost, "/tenant/recharge", `{"amount":100,"remark":"测试"}`, nil)
	if recharge.Code != http.StatusOK {
		t.Fatalf("recharge: %s", recharge.Body.String())
	}
	rechargeID, _ := decodeData(t, recharge)["id"].(string)
	if got := callBilling(t, h.Recharge, ctx, http.MethodPost, "/tenant/recharge", `{"amount":0}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("zero recharge should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.PayOrder, ctx, http.MethodPost, "/orders/pay", "", gin.Params{{Key: "id", Value: rechargeID}}); got.Code != http.StatusOK {
		t.Fatalf("pay order: %s", got.Body.String())
	}
	if got := callBilling(t, h.PayOrder, ctx, http.MethodPost, "/orders/pay", "", gin.Params{{Key: "id", Value: rechargeID}}); got.Code != http.StatusConflict {
		t.Fatalf("pay again should 409: %s", got.Body.String())
	}
	if got := callBilling(t, h.CancelOwnOrder, ctx, http.MethodPost, "/tenant/orders/cancel", "", gin.Params{{Key: "id", Value: subID}}); got.Code != http.StatusOK {
		t.Fatalf("cancel own order: %s", got.Body.String())
	}
	if got := callBilling(t, h.CancelOwnOrder, ctx, http.MethodPost, "/tenant/orders/cancel", "", gin.Params{{Key: "id", Value: subID}}); got.Code != http.StatusConflict {
		t.Fatalf("cancel again should 409: %s", got.Body.String())
	}
	if got := callBilling(t, h.CancelOrder, ctx, http.MethodPost, "/orders/cancel", "", gin.Params{{Key: "id", Value: "missing"}}); got.Code != http.StatusConflict {
		t.Fatalf("cancel missing should 409: %s", got.Body.String())
	}

	if got := callBilling(t, h.TenantOrders, ctx, http.MethodGet, "/tenant/orders?page=1&pageSize=10&kind=recharge", "", nil); got.Code != http.StatusOK {
		t.Fatalf("tenant orders: %s", got.Body.String())
	}
	page := decodePage(t, callBilling(t, h.PlatformOrders, ctx, http.MethodGet, "/orders?tenantId=t1", "", nil))
	if page == nil {
		t.Fatalf("platform orders empty")
	}
	if got := callBilling(t, h.Summary, ctx, http.MethodGet, "/summary", "", nil); got.Code != http.StatusOK {
		t.Fatalf("summary: %s", got.Body.String())
	}
	if got := callBilling(t, h.Ledger, ctx, http.MethodGet, "/ledger", "", nil); got.Code != http.StatusOK {
		t.Fatalf("ledger: %s", got.Body.String())
	}
	if got := callBilling(t, h.PlatformOverview, ctx, http.MethodGet, "/overview", "", nil); got.Code != http.StatusOK {
		t.Fatalf("overview: %s", got.Body.String())
	}
}

// TestBillingUsageHandlers 覆盖结算后的多角色用量查询。
func TestBillingUsageHandlers(t *testing.T) {
	svc, _, ctx := setupBilling(t)
	h := billing.NewHandler(svc)

	for i := 0; i < 2; i++ {
		if _, err := svc.Settle(ctx, ai.MeterInput{
			RequestID: "req-" + string(rune('a'+i)), Capability: "chat", Scene: "chat",
			Provider: "mock", Model: "mock-chat", UserType: "end_user", UserID: "u1",
			Quantity: 1, Unit: "1K tokens",
		}); err != nil {
			t.Fatalf("settle: %v", err)
		}
	}
	if got := callBilling(t, h.PlatformUsage, ctx, http.MethodGet, "/usage?capability=chat", "", nil); got.Code != http.StatusOK {
		t.Fatalf("platform usage: %s", got.Body.String())
	}
	if got := callBilling(t, h.TenantUsage, ctx, http.MethodGet, "/tenant/usage", "", nil); got.Code != http.StatusOK {
		t.Fatalf("tenant usage: %s", got.Body.String())
	}
	uc := clientCtx(ctx)
	if got := callBilling(t, h.ClientUsage, uc, http.MethodGet, "/client/usage", "", nil); got.Code != http.StatusOK {
		t.Fatalf("client usage: %s", got.Body.String())
	}
	if got := callBilling(t, h.ClientSummary, uc, http.MethodGet, "/client/summary", "", nil); got.Code != http.StatusOK {
		t.Fatalf("client summary: %s", got.Body.String())
	}
	if got := callBilling(t, h.PlatformOverview, ctx, http.MethodGet, "/overview", "", nil); got.Code != http.StatusOK {
		t.Fatalf("overview: %s", got.Body.String())
	}
}

// TestBillingRedeemHandlers 覆盖平台卡密的生成、查询、停用与兑换。
func TestBillingRedeemHandlers(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	h := billing.NewHandler(svc)

	if got := callBilling(t, h.GenerateRedeemCodes, ctx, http.MethodPost, "/redeem-codes", `{"count":0,"amount":10}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("zero count should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.GenerateRedeemCodes, ctx, http.MethodPost, "/redeem-codes", `{"count":1,"amount":10,"expireAt":"bad"}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad expire should 400: %s", got.Body.String())
	}
	gen := callBilling(t, h.GenerateRedeemCodes, ctx, http.MethodPost, "/redeem-codes", `{"count":3,"amount":50}`, nil)
	if gen.Code != http.StatusOK {
		t.Fatalf("generate codes: %s", gen.Body.String())
	}
	rows := decodeList(t, gen)
	if len(rows) != 3 {
		t.Fatalf("expected 3 codes, got %d", len(rows))
	}
	first, _ := rows[0].(map[string]any)
	firstID, _ := first["id"].(string)
	firstName, _ := first["code"].(string)

	if got := callBilling(t, h.PlatformRedeemCodes, ctx, http.MethodGet, "/redeem-codes?status=unused&keyword=test", "", nil); got.Code != http.StatusOK {
		t.Fatalf("list codes: %s", got.Body.String())
	}
	if got := callBilling(t, h.DisableRedeemCode, ctx, http.MethodPost, "/redeem-codes/disable", "", gin.Params{{Key: "id", Value: firstID}}); got.Code != http.StatusOK {
		t.Fatalf("disable code: %s", got.Body.String())
	}
	if got := callBilling(t, h.DisableRedeemCode, ctx, http.MethodPost, "/redeem-codes/disable", "", gin.Params{{Key: "id", Value: firstID}}); got.Code != http.StatusConflict {
		t.Fatalf("disable twice should 409: %s", got.Body.String())
	}
	if got := callBilling(t, h.Redeem, ctx, http.MethodPost, "/redeem", `{"code":""}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("empty code should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.Redeem, ctx, http.MethodPost, "/redeem", `{"code":"NOPE-NOPE"}`, nil); got.Code != http.StatusNotFound {
		t.Fatalf("unknown code should 404: %s", got.Body.String())
	}
	second, _ := rows[1].(map[string]any)
	secondCode, _ := second["code"].(string)
	redeemed := callBilling(t, h.Redeem, ctx, http.MethodPost, "/redeem", `{"code":"`+secondCode+`"}`, nil)
	if redeemed.Code != http.StatusOK {
		t.Fatalf("redeem: %s", redeemed.Body.String())
	}
	if got := callBilling(t, h.Redeem, ctx, http.MethodPost, "/redeem", `{"code":"`+secondCode+`"}`, nil); got.Code != http.StatusConflict {
		t.Fatalf("redeem again should 409: %s", got.Body.String())
	}
	// 过期卡密。
	third, _ := rows[2].(map[string]any)
	thirdID, _ := third["id"].(string)
	thirdCode, _ := third["code"].(string)
	if err := platformDB(ctx, db).Model(&billing.RedeemCode{}).Where("id = ?", thirdID).
		Update("expire_at", nowUTC().Add(-time.Hour)).Error; err != nil {
		t.Fatalf("expire code: %v", err)
	}
	if got := callBilling(t, h.Redeem, ctx, http.MethodPost, "/redeem", `{"code":"`+thirdCode+`"}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("expired code should 400: %s", got.Body.String())
	}
	_ = firstName
}

// TestBillingClientAdminHandlers 覆盖租户后台与 C 端计费的全部入口。
func TestBillingClientAdminHandlers(t *testing.T) {
	svc, _, ctx := setupBilling(t)
	h := billing.NewHandler(svc)

	if got := callBilling(t, h.SaveClientConfig, ctx, http.MethodPost, "/client/config", `{"mode":"bad"}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad mode should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.SaveClientConfig, ctx, http.MethodPost, "/client/config", `{bad`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad json should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.SaveClientConfig, ctx, http.MethodPost, "/client/config",
		`{"mode":"independent","allowRecharge":true,"fallbackShared":true}`, nil); got.Code != http.StatusOK {
		t.Fatalf("save client config: %s", got.Body.String())
	}
	if got := callBilling(t, h.ClientConfig, ctx, http.MethodGet, "/client/config", "", nil); got.Code != http.StatusOK {
		t.Fatalf("client config: %s", got.Body.String())
	}
	if got := callBilling(t, h.ClientPublicConfig, ctx, http.MethodGet, "/public/config", "", nil); got.Code != http.StatusOK {
		t.Fatalf("public config: %s", got.Body.String())
	}

	if got := callBilling(t, h.SaveClientPlan, ctx, http.MethodPost, "/client/plans", `{"code":"Bad Code","name":"x"}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad code should 400: %s", got.Body.String())
	}
	freePlan := callBilling(t, h.SaveClientPlan, ctx, http.MethodPost, "/client/plans",
		`{"code":"member-free-x","name":"体验","price":0,"periodDays":30,"quota":{"chat":10}}`, nil)
	if freePlan.Code != http.StatusOK {
		t.Fatalf("create free plan: %s", freePlan.Body.String())
	}
	freeID, _ := decodeData(t, freePlan)["id"].(string)
	paid := callBilling(t, h.SaveClientPlan, ctx, http.MethodPost, "/client/plans",
		`{"code":"member-paid-x","name":"月度","price":29,"periodDays":30,"quota":{"chat":1000}}`, nil)
	if paid.Code != http.StatusOK {
		t.Fatalf("create paid plan: %s", paid.Body.String())
	}
	if got := callBilling(t, h.SaveClientPlan, ctx, http.MethodPost, "/client/plans",
		`{"code":"member-paid-x","name":"重复"}`, nil); got.Code != http.StatusConflict {
		t.Fatalf("duplicate plan should 409: %s", got.Body.String())
	}
	if got := callBilling(t, h.SaveClientPlan, ctx, http.MethodPut, "/client/plans/bad",
		`{"code":"member-paid-x","name":"月度"}`, gin.Params{{Key: "id", Value: "bad"}}); got.Code != http.StatusNotFound {
		t.Fatalf("update missing plan should 404: %s", got.Body.String())
	}
	if got := callBilling(t, h.ClientPlans, ctx, http.MethodGet, "/client/plans", "", nil); got.Code != http.StatusOK {
		t.Fatalf("client plans: %s", got.Body.String())
	}
	if got := callBilling(t, h.ClientPublicPlans, ctx, http.MethodGet, "/public/plans", "", nil); got.Code != http.StatusOK {
		t.Fatalf("public plans: %s", got.Body.String())
	}

	uc := clientCtx(ctx)
	if got := callBilling(t, h.CreateClientOrder, uc, http.MethodPost, "/client/orders", `{bad`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad order body should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.CreateClientOrder, uc, http.MethodPost, "/client/orders", `{"kind":"other"}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("unsupported kind should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.CreateClientOrder, ctx, http.MethodPost, "/client/orders", `{"kind":"recharge","amount":10}`, nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("no auth should 401: %s", got.Body.String())
	}
	recharge := callBilling(t, h.CreateClientOrder, uc, http.MethodPost, "/client/orders", `{"kind":"recharge","amount":20}`, nil)
	if recharge.Code != http.StatusOK {
		t.Fatalf("client recharge order: %s", recharge.Body.String())
	}
	rechargeID, _ := decodeData(t, recharge)["id"].(string)
	subOrder := callBilling(t, h.CreateClientOrder, uc, http.MethodPost, "/client/orders", `{"kind":"subscription","planCode":"member-paid-x"}`, nil)
	if subOrder.Code != http.StatusOK {
		t.Fatalf("client subscription order: %s", subOrder.Body.String())
	}
	subOrderID, _ := decodeData(t, subOrder)["id"].(string)
	freeOrder := callBilling(t, h.CreateClientOrder, uc, http.MethodPost, "/client/orders", `{"kind":"subscription","planCode":"member-free-x"}`, nil)
	if freeOrder.Code != http.StatusOK {
		t.Fatalf("free subscription order: %s", freeOrder.Body.String())
	}
	if got := callBilling(t, h.CreateClientOrder, uc, http.MethodPost, "/client/orders", `{"kind":"subscription","planCode":"nope"}`, nil); got.Code != http.StatusNotFound {
		t.Fatalf("unknown plan should 404: %s", got.Body.String())
	}

	if got := callBilling(t, h.ClientOrders, ctx, http.MethodGet, "/client/orders?userId=u1", "", nil); got.Code != http.StatusOK {
		t.Fatalf("client orders: %s", got.Body.String())
	}
	if got := callBilling(t, h.MyClientOrders, uc, http.MethodGet, "/my/orders?status=pending", "", nil); got.Code != http.StatusOK {
		t.Fatalf("my orders: %s", got.Body.String())
	}
	if got := callBilling(t, h.PayClientOrder, ctx, http.MethodPost, "/client/orders/pay", "", gin.Params{{Key: "id", Value: rechargeID}}); got.Code != http.StatusOK {
		t.Fatalf("pay client order: %s", got.Body.String())
	}
	if got := callBilling(t, h.PayClientOrder, ctx, http.MethodPost, "/client/orders/pay", "", gin.Params{{Key: "id", Value: rechargeID}}); got.Code != http.StatusConflict {
		t.Fatalf("pay again should 409: %s", got.Body.String())
	}
	if got := callBilling(t, h.PayClientOrder, ctx, http.MethodPost, "/client/orders/pay", "", gin.Params{{Key: "id", Value: subOrderID}}); got.Code != http.StatusOK {
		t.Fatalf("pay subscription order: %s", got.Body.String())
	}
	if got := callBilling(t, h.PayClientOrder, ctx, http.MethodPost, "/client/orders/pay", "", gin.Params{{Key: "id", Value: "missing"}}); got.Code != http.StatusNotFound {
		t.Fatalf("pay missing should 404: %s", got.Body.String())
	}
	if got := callBilling(t, h.MyClientWallet, uc, http.MethodGet, "/my/wallet", "", nil); got.Code != http.StatusOK {
		t.Fatalf("my wallet: %s", got.Body.String())
	}
	if got := callBilling(t, h.MyClientLedger, uc, http.MethodGet, "/my/ledger", "", nil); got.Code != http.StatusOK {
		t.Fatalf("my ledger: %s", got.Body.String())
	}
	if got := callBilling(t, h.ClientLedger, ctx, http.MethodGet, "/client/ledger?userId=u1", "", nil); got.Code != http.StatusOK {
		t.Fatalf("client ledger: %s", got.Body.String())
	}
	if got := callBilling(t, h.ClientOverview, ctx, http.MethodGet, "/client/overview", "", nil); got.Code != http.StatusOK {
		t.Fatalf("client overview: %s", got.Body.String())
	}

	if got := callBilling(t, h.GrantClientWallet, ctx, http.MethodPost, "/client/wallet/grant", `{"userId":""}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("grant without user should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.GrantClientWallet, ctx, http.MethodPost, "/client/wallet/grant", `{"userId":"u1","amount":5,"remark":"补偿"}`, nil); got.Code != http.StatusOK {
		t.Fatalf("grant wallet: %s", got.Body.String())
	}

	if got := callBilling(t, h.GenerateClientRedeemCodes, ctx, http.MethodPost, "/client/redeem-codes", `{"count":1,"amount":10,"expireAt":"bad"}`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad expire should 400: %s", got.Body.String())
	}
	gen := callBilling(t, h.GenerateClientRedeemCodes, ctx, http.MethodPost, "/client/redeem-codes", `{"count":2,"amount":10}`, nil)
	if gen.Code != http.StatusOK {
		t.Fatalf("generate client codes: %s", gen.Body.String())
	}
	rows := decodeList(t, gen)
	row0, _ := rows[0].(map[string]any)
	code0, _ := row0["code"].(string)
	codeID, _ := row0["id"].(string)
	if got := callBilling(t, h.ClientRedeemCodes, ctx, http.MethodGet, "/client/redeem-codes?status=unused", "", nil); got.Code != http.StatusOK {
		t.Fatalf("list client codes: %s", got.Body.String())
	}
	if got := callBilling(t, h.DisableClientRedeemCode, ctx, http.MethodPost, "/client/redeem-codes/disable", "", gin.Params{{Key: "id", Value: codeID}}); got.Code != http.StatusOK {
		t.Fatalf("disable client code: %s", got.Body.String())
	}
	if got := callBilling(t, h.DisableClientRedeemCode, ctx, http.MethodPost, "/client/redeem-codes/disable", "", gin.Params{{Key: "id", Value: codeID}}); got.Code != http.StatusConflict {
		t.Fatalf("disable again should 409: %s", got.Body.String())
	}
	row1, _ := rows[1].(map[string]any)
	code1, _ := row1["code"].(string)
	if got := callBilling(t, h.RedeemClientCode, uc, http.MethodPost, "/my/redeem", `{bad`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad redeem body should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.RedeemClientCode, uc, http.MethodPost, "/my/redeem", `{"code":"`+code1+`"}`, nil); got.Code != http.StatusOK {
		t.Fatalf("redeem client code: %s", got.Body.String())
	}
	if got := callBilling(t, h.RedeemClientCode, uc, http.MethodPost, "/my/redeem", `{"code":"`+code1+`"}`, nil); got.Code != http.StatusConflict {
		t.Fatalf("redeem twice should 409: %s", got.Body.String())
	}
	_ = code0
	_ = freeID
}

// TestBillingOpsHandlers 覆盖报价、对账、告警与支付意图入口。
func TestBillingOpsHandlers(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	h := billing.NewHandler(svc)

	if got := callBilling(t, h.PlatformQuote, ctx, http.MethodPost, "/quote", `{bad`, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("bad quote body should 400: %s", got.Body.String())
	}
	if got := callBilling(t, h.PlatformQuote, ctx, http.MethodPost, "/quote", `{"capability":"chat","quantity":2}`, nil); got.Code != http.StatusOK {
		t.Fatalf("platform quote: %s", got.Body.String())
	}
	if got := callBilling(t, h.TenantQuote, ctx, http.MethodPost, "/tenant/quote", `{"capability":"chat"}`, nil); got.Code != http.StatusOK {
		t.Fatalf("tenant quote: %s", got.Body.String())
	}
	clientQuote := callBilling(t, h.ClientQuote, ctx, http.MethodPost, "/client/quote", `{"capability":"chat"}`, nil)
	if clientQuote.Code != http.StatusOK {
		t.Fatalf("client quote: %s", clientQuote.Body.String())
	}
	qv := decodeData(t, clientQuote)
	if v, ok := qv["unitCost"].(float64); !ok || v != 0 {
		t.Fatalf("client quote should hide cost: %v", qv)
	}
	if got := callBilling(t, h.PlatformQuote, ctx, http.MethodPost, "/quote", `{"capability":"nope"}`, nil); got.Code != http.StatusNotFound {
		t.Fatalf("unknown capability should 404: %s", got.Body.String())
	}

	if got := callBilling(t, h.PlatformReconcile, ctx, http.MethodGet, "/reconcile", "", nil); got.Code != http.StatusOK {
		t.Fatalf("reconcile: %s", got.Body.String())
	}
	if got := callBilling(t, h.PlatformAlerts, ctx, http.MethodGet, "/alerts?status=open", "", nil); got.Code != http.StatusOK {
		t.Fatalf("alerts: %s", got.Body.String())
	}
	if got := callBilling(t, h.CloseAlert, ctx, http.MethodPost, "/alerts/close", "", gin.Params{{Key: "id", Value: "missing"}}); got.Code != http.StatusNotFound {
		t.Fatalf("close missing alert should 404: %s", got.Body.String())
	}
	alert := billing.Alert{ID: core.NewID(), Kind: billing.AlertReconcileDiff, Level: "error", Message: "test", Status: billing.AlertOpen, CreatedAt: nowUTC()}
	if err := platformDB(ctx, db).Create(&alert).Error; err != nil {
		t.Fatalf("create alert: %v", err)
	}
	if got := callBilling(t, h.CloseAlert, ctx, http.MethodPost, "/alerts/close", "", gin.Params{{Key: "id", Value: alert.ID}}); got.Code != http.StatusOK {
		t.Fatalf("close alert: %s", got.Body.String())
	}
	if got := callBilling(t, h.PlatformAlerts, ctx, http.MethodGet, "/alerts", "", nil); got.Code != http.StatusOK {
		t.Fatalf("all alerts: %s", got.Body.String())
	}

	order, err := svc.CreateRecharge(ctx, 10, "支付意图", "")
	if err != nil {
		t.Fatalf("create recharge: %v", err)
	}
	pi := callBilling(t, h.PlatformPaymentIntent, ctx, http.MethodPost, "/payment-intent", "", gin.Params{{Key: "id", Value: order.ID}})
	if pi.Code != http.StatusOK {
		t.Fatalf("payment intent: %s", pi.Body.String())
	}
	if enabled, _ := decodeData(t, pi)["enabled"].(bool); enabled {
		t.Fatalf("payment should be disabled without provider")
	}
	if got := callBilling(t, h.TenantPaymentIntent, ctx, http.MethodPost, "/tenant/payment-intent", "", gin.Params{{Key: "id", Value: order.ID}}); got.Code != http.StatusOK {
		t.Fatalf("tenant payment intent: %s", got.Body.String())
	}
	if got := callBilling(t, h.TenantPaymentIntent, ctx, http.MethodPost, "/tenant/payment-intent", "", gin.Params{{Key: "id", Value: "missing"}}); got.Code != http.StatusNotFound {
		t.Fatalf("missing order intent should 404: %s", got.Body.String())
	}
	if _, err := svc.PayOrder(ctx, order.ID); err != nil {
		t.Fatalf("pay order: %v", err)
	}
	if got := callBilling(t, h.PlatformPaymentIntent, ctx, http.MethodPost, "/payment-intent", "", gin.Params{{Key: "id", Value: order.ID}}); got.Code != http.StatusBadRequest {
		t.Fatalf("paid order intent should 400: %s", got.Body.String())
	}

	svc.SetPayment(billing.MockPaymentProvider{})
	order2, err := svc.CreateRecharge(ctx, 12, "mock payment", "")
	if err != nil {
		t.Fatalf("create recharge: %v", err)
	}
	intent := callBilling(t, h.PlatformPaymentIntent, ctx, http.MethodPost, "/payment-intent", "", gin.Params{{Key: "id", Value: order2.ID}})
	if intent.Code != http.StatusOK {
		t.Fatalf("mock payment intent: %s", intent.Body.String())
	}
	if enabled, _ := decodeData(t, intent)["enabled"].(bool); !enabled {
		t.Fatalf("mock payment should be enabled")
	}
}

// TestBillingSettleIndependentAndRefund 覆盖 C 端独立计费的额度、钱包扣费与退款。
func TestBillingSettleIndependentAndRefund(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	if _, err := svc.SaveClientConfig(ctx, billing.ClientConfigInput{Mode: billing.ClientModeIndependent, FallbackShared: false}); err != nil {
		t.Fatalf("save config: %v", err)
	}
	plan, err := svc.SaveClientPlan(ctx, "", billing.ClientPlanInput{
		Code: "vip", Name: "VIP", Price: 0, PeriodDays: 30, Quota: map[string]float64{"chat": 5},
	})
	if err != nil {
		t.Fatalf("save plan: %v", err)
	}
	freeOrder, err := svc.CreateClientOrder(ctx, "end_user", "u1", billing.ClientOrderInput{Kind: billing.OrderKindSubscription, PlanCode: plan.Code})
	if err != nil {
		t.Fatalf("activate free plan: %v", err)
	}
	activation, err := svc.ClientSummary(ctx, "end_user", "u1")
	if err != nil {
		t.Fatalf("client summary: %v", err)
	}
	if freeOrder.Status != billing.OrderPaid || activation.Subscription == nil {
		t.Fatalf("free plan should activate immediately: %+v", freeOrder)
	}

	// 会员额度足够：不产生 C 端扣费。
	res, err := svc.Settle(ctx, ai.MeterInput{
		RequestID: "ind-1", Capability: "chat", Model: "mock-chat", UserType: "end_user", UserID: "u1",
		Quantity: 2, Unit: "1K tokens",
	})
	if err != nil {
		t.Fatalf("settle with quota: %v", err)
	}
	if res.QuotaUsed != 2 {
		t.Fatalf("expected client quota usage, got %+v", res)
	}
	var row billing.Usage
	if err := scopedDB(ctx, db).Where("request_id = ?", "ind-1").First(&row).Error; err != nil {
		t.Fatalf("load usage: %v", err)
	}
	if row.ClientQuotaUsed != 2 || row.ClientCharge != 0 {
		t.Fatalf("unexpected client usage: %+v", row)
	}
	if summary, err := svc.ClientSummary(ctx, "end_user", "u1"); err != nil {
		t.Fatalf("client summary: %v", err)
	} else if summary.Subscription == nil || summary.Wallet == nil {
		t.Fatalf("summary missing subscription/wallet: %+v", summary)
	}

	// 额度耗尽且钱包为空：独立计费拒绝。
	if _, err := svc.Settle(ctx, ai.MeterInput{
		RequestID: "ind-2", Capability: "chat", Model: "mock-chat", UserType: "end_user", UserID: "u1",
		Quantity: 10, Unit: "1K tokens",
	}); err == nil {
		t.Fatalf("expected quota error when balance empty")
	}

	// 充值后从 C 端钱包扣费，并可通过 Refund 退回。
	if _, err := svc.GrantClientWallet(ctx, "end_user", "u1", 100, "充值"); err != nil {
		t.Fatalf("grant wallet: %v", err)
	}
	if _, err := svc.Settle(ctx, ai.MeterInput{
		RequestID: "ind-3", Capability: "chat", Model: "mock-chat", UserType: "end_user", UserID: "u1",
		Quantity: 10, Unit: "1K tokens",
	}); err != nil {
		t.Fatalf("settle with wallet: %v", err)
	}
	var charged billing.Usage
	if err := scopedDB(ctx, db).Where("request_id = ?", "ind-3").First(&charged).Error; err != nil {
		t.Fatalf("load usage: %v", err)
	}
	if charged.ClientCharge <= 0 {
		t.Fatalf("expected client charge, got %+v", charged)
	}
	before, err := svc.ClientWalletOf(ctx, "end_user", "u1")
	if err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if err := svc.Refund(ctx, "ind-3"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	after, err := svc.ClientWalletOf(ctx, "end_user", "u1")
	if err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if after.Balance <= before.Balance {
		t.Fatalf("refund should restore client balance: before=%v after=%v", before.Balance, after.Balance)
	}
	if err := svc.Refund(ctx, "ind-3"); err != nil {
		t.Fatalf("idempotent refund: %v", err)
	}
	if err := svc.Refund(ctx, ""); err != nil {
		t.Fatalf("empty refund: %v", err)
	}
	if err := svc.Refund(ctx, "not-exist"); err != nil {
		t.Fatalf("missing refund: %v", err)
	}
}

// TestBillingTenantQuotaFallbackAndRefund 覆盖租户套餐额度耗尽后的钱包扣费与退款腿账本。
func TestBillingTenantQuotaFallbackAndRefund(t *testing.T) {
	svc, db, ctx := setupBilling(t)
	if err := scopedDB(ctx, db).Model(&billing.Subscription{}).Where("tenant_id = ?", "t1").
		Update("quota_json", `{"chat":0}`).Error; err != nil {
		t.Fatalf("reset quota: %v", err)
	}
	if err := scopedDB(ctx, db).Model(&billing.Wallet{}).Where("tenant_id = ?", "t1").
		Update("balance", 10).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if _, err := svc.Settle(ctx, ai.MeterInput{
		RequestID: "tenant-1", Capability: "chat", Model: "mock-chat",
		UserType: "member", UserID: "m1", Quantity: 100, Unit: "1K tokens",
	}); err != nil {
		t.Fatalf("settle with wallet: %v", err)
	}
	if err := svc.Refund(ctx, "tenant-1"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	var wallet billing.Wallet
	if err := scopedDB(ctx, db).Where("tenant_id = ?", "t1").First(&wallet).Error; err != nil {
		t.Fatalf("wallet: %v", err)
	}
	if wallet.Balance < 10 {
		t.Fatalf("refund should restore wallet, got %v", wallet.Balance)
	}
	var ledgers int64
	if err := scopedDB(ctx, db).Model(&billing.Ledger{}).Where("ref_id = ?", "tenant-1").Count(&ledgers).Error; err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if ledgers < 2 {
		t.Fatalf("expected refund ledgers, got %d", ledgers)
	}
}
