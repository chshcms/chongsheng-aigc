package iam_test

import (
	"context"
	"errors"
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/iam"
)

type allowRegisterPolicy struct{}

func (allowRegisterPolicy) AllowEndUserRegister(context.Context) (bool, error) { return true, nil }
func (allowRegisterPolicy) RegisterType(context.Context) (string, error)       { return "phone", nil }
func (allowRegisterPolicy) VerifyCodeChannel(context.Context) (string, bool, error) {
	return "", false, nil
}
func (allowRegisterPolicy) ResetCodeChannel(context.Context, string) (string, error) {
	return "", errors.New("未配置验证码通道")
}
func (allowRegisterPolicy) SendVerifyCode(context.Context, string, string, string, string) error {
	return nil
}
func (allowRegisterPolicy) InviteRewards(context.Context) (bool, float64, float64, string, error) {
	return false, 0, 0, "", nil
}

func TestEndUserRegisterLoginIsolation(t *testing.T) {
	svc, _, jwtMgr := setupP1(t)
	svc.SetSitePolicy(allowRegisterPolicy{})
	ctxA := tenantCtxA()

	login, err := svc.RegisterEndUser(ctxA, iam.EndUserRegisterInput{Phone: "13700000001", Password: "pass123", Nickname: "站点用户"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if login.Tenant == nil || login.Tenant.ID != "ta" {
		t.Fatalf("unexpected tenant in login: %+v", login.Tenant)
	}
	auth, err := jwtMgr.Verify(login.AccessToken)
	if err != nil {
		t.Fatalf("verify token: %v", err)
	}
	if auth.SubjectType != core.SubjectEndUser || auth.TenantID != "ta" {
		t.Fatalf("unexpected auth: %+v", auth)
	}
	actx := core.WithAuth(ctxA, auth)
	if err := svc.EnrichAuth(actx); err != nil {
		t.Fatalf("enrich end user: %v", err)
	}
	profile, err := svc.EndUserProfile(actx)
	if err != nil || profile.Nickname != "站点用户" {
		t.Fatalf("profile: %+v err=%v", profile, err)
	}

	// 同一手机号在另一个站点可独立注册。
	if _, err := svc.RegisterEndUser(tenantCtxB(), iam.EndUserRegisterInput{Phone: "13700000001", Password: "pass123"}); err != nil {
		t.Fatalf("register in another site should succeed: %v", err)
	}
	// 跨站点无法用本密码登录到不存在的账号。
	if _, err := svc.LoginEndUser(tenantCtxB(), iam.LoginInput{Identifier: "13600000000", Password: "pass123"}); err == nil {
		t.Fatal("unknown account should fail")
	}

	if _, total, err := svc.ListEndUsers(ctxA, iam.EndUserQuery{}); err != nil || total != 1 {
		t.Fatalf("site A end users: total=%d err=%v", total, err)
	}
	if _, total, err := svc.ListEndUsers(tenantCtxB(), iam.EndUserQuery{}); err != nil || total != 1 {
		t.Fatalf("site B end users: total=%d err=%v", total, err)
	}

	rows, _, err := svc.ListEndUsers(ctxA, iam.EndUserQuery{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("list A: %+v err=%v", rows, err)
	}
	if _, err := svc.UpdateEndUser(ctxA, rows[0].ID, iam.UpdateEndUserInput{Status: "disabled"}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if err := svc.EnrichAuth(actx); err == nil {
		t.Fatal("disabled end user token should be rejected")
	}
}
