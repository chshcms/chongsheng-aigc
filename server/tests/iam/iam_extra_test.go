package iam_test

import (
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/iam"
)

// TestLoginFailureLock 验证连续登录失败触发风控锁定，以及成功登录后清零失败计数。
func TestLoginFailureLock(t *testing.T) {
	svc, _, _ := setupP1(t)
	ctxA := tenantCtxA()
	wrong := iam.LoginInput{Identifier: "13800000001", Password: "wrong-pass"}

	for i := 0; i < 5; i++ {
		if _, err := svc.LoginAdmin(ctxA, wrong); err == nil {
			t.Fatalf("第 %d 次错误密码不应登录成功", i+1)
		} else if core.AsAppError(err).Code != core.CodeUnauthorized {
			t.Fatalf("第 %d 次应返回未授权，实际 %v", i+1, err)
		}
	}
	if _, err := svc.LoginAdmin(ctxA, wrong); err == nil || core.AsAppError(err).Code != core.CodeTooManyRequest {
		t.Fatalf("连续失败后应触发限流: %v", err)
	}
	if _, err := svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13800000001", Password: "pass123"}); err == nil ||
		core.AsAppError(err).Code != core.CodeTooManyRequest {
		t.Fatalf("锁定期间正确密码也应被限流: %v", err)
	}

	// 新库验证 4 次失败后成功登录会清零计数。
	svc2, _, _ := setupP1(t)
	for i := 0; i < 4; i++ {
		_, _ = svc2.LoginAdmin(ctxA, wrong)
	}
	if _, err := svc2.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13800000001", Password: "pass123"}); err != nil {
		t.Fatalf("正确密码应可登录: %v", err)
	}
	if _, err := svc2.LoginAdmin(ctxA, wrong); err == nil || core.AsAppError(err).Code != core.CodeUnauthorized {
		t.Fatalf("成功登录后失败计数应清零，实际 %v", err)
	}
}

// TestMemberDisableAndResetPassword 验证成员禁用/重置密码会踢下线并影响后续登录。
func TestMemberDisableAndResetPassword(t *testing.T) {
	svc, _, jwtMgr := setupP1(t)
	ctxA := tenantCtxA()

	member, err := svc.CreateMember(ctxA, iam.CreateMemberInput{Nickname: "被禁用", Phone: "13900000011", Password: "pass123"})
	if err != nil {
		t.Fatalf("create member: %v", err)
	}
	login, err := svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13900000011", Password: "pass123"})
	if err != nil {
		t.Fatalf("member login: %v", err)
	}
	auth, err := jwtMgr.Verify(login.AccessToken)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	actx := core.WithAuth(ctxA, auth)
	if err := svc.EnrichAuth(actx); err != nil {
		t.Fatalf("enrich: %v", err)
	}

	if err := svc.UpdateMember(ctxA, member.ID, iam.UpdateMemberInput{Status: "frozen"}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("非法状态应拒绝: %v", err)
	}
	if err := svc.UpdateMember(ctxA, "missing", iam.UpdateMemberInput{}); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("不存在成员应 404: %v", err)
	}
	if err := svc.UpdateMember(ctxA, member.ID, iam.UpdateMemberInput{Nickname: "已禁用", Status: "disabled"}); err != nil {
		t.Fatalf("disable member: %v", err)
	}
	if svc.Sessions().Valid(ctxA, auth.SID) {
		t.Fatal("禁用成员后会话应失效")
	}
	if err := svc.EnrichAuth(actx); err == nil {
		t.Fatal("禁用成员后请求不应通过鉴权")
	}
	if _, err := svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13900000011", Password: "pass123"}); err == nil ||
		core.AsAppError(err).Code != core.CodeUnauthorized {
		t.Fatalf("禁用成员不应能登录: %v", err)
	}

	if err := svc.UpdateMember(ctxA, member.ID, iam.UpdateMemberInput{Status: "active", Nickname: "重新启用"}); err != nil {
		t.Fatalf("enable member: %v", err)
	}
	login, err = svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13900000011", Password: "pass123"})
	if err != nil {
		t.Fatalf("enable login: %v", err)
	}
	auth, _ = jwtMgr.Verify(login.AccessToken)
	actx = core.WithAuth(ctxA, auth)
	if err := svc.EnrichAuth(actx); err != nil {
		t.Fatalf("enrich after enable: %v", err)
	}

	if err := svc.ResetMemberPassword(ctxA, member.ID, "123"); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("过短密码应拒绝: %v", err)
	}
	if err := svc.ResetMemberPassword(ctxA, "missing", "pass456"); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("不存在成员应 404: %v", err)
	}
	if err := svc.ResetMemberPassword(ctxA, member.ID, "pass456"); err != nil {
		t.Fatalf("reset password: %v", err)
	}
	if svc.Sessions().Valid(ctxA, auth.SID) {
		t.Fatal("重置密码后会话应失效")
	}
	if _, err := svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13900000011", Password: "pass123"}); err == nil {
		t.Fatal("旧密码不应可登录")
	}
	if _, err := svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13900000011", Password: "pass456"}); err != nil {
		t.Fatalf("新密码应可登录: %v", err)
	}
}

// TestChangeOwnPassword 验证管理员修改自己的密码：长度校验、旧密码校验与会话吊销。
func TestChangeOwnPassword(t *testing.T) {
	svc, _, jwtMgr := setupP1(t)
	ctxA := tenantCtxA()

	member, err := svc.CreateMember(ctxA, iam.CreateMemberInput{Nickname: "改密用户", Phone: "13900000021", Password: "pass123"})
	if err != nil {
		t.Fatalf("create member: %v", err)
	}
	login, err := svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13900000021", Password: "pass123"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	auth, err := jwtMgr.Verify(login.AccessToken)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if err := svc.ChangeOwnPassword(ctxA, member.ID, "pass123", "123"); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("过短新密码应拒绝: %v", err)
	}
	if err := svc.ChangeOwnPassword(ctxA, member.ID, "wrong", "pass456"); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("原密码错误应拒绝: %v", err)
	}
	if err := svc.ChangeOwnPassword(ctxA, "missing", "pass123", "pass456"); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("不存在成员应 404: %v", err)
	}
	if err := svc.ChangeOwnPassword(ctxA, member.ID, "pass123", "pass456"); err != nil {
		t.Fatalf("修改密码: %v", err)
	}
	if svc.Sessions().Valid(ctxA, auth.SID) {
		t.Fatal("修改密码后会话应失效")
	}
	if _, err := svc.LoginAdmin(ctxA, iam.LoginInput{Identifier: "13900000021", Password: "pass456"}); err != nil {
		t.Fatalf("新密码应可登录: %v", err)
	}
}

// TestEndUserProfileRegisterAndAdminOps 验证 C 端注册、登录、资料读取与运营端管理。
func TestEndUserProfileRegisterAndAdminOps(t *testing.T) {
	svc, _, jwtMgr := setupP1(t)
	ctxA := tenantCtxA()

	if _, err := svc.RegisterEndUser(ctxA, iam.EndUserRegisterInput{Password: "pass123"}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("缺少手机号/邮箱应拒绝: %v", err)
	}
	if _, err := svc.RegisterEndUser(ctxA, iam.EndUserRegisterInput{Phone: "13700000001", Password: "123"}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("过短密码应拒绝: %v", err)
	}
	reg, err := svc.RegisterEndUser(ctxA, iam.EndUserRegisterInput{Phone: "13700000001", Password: "pass123"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if reg.User.Name != "用户0001" {
		t.Fatalf("默认昵称异常: %q", reg.User.Name)
	}
	if _, err := svc.RegisterEndUser(ctxA, iam.EndUserRegisterInput{Phone: "13700000001", Password: "pass123"}); err == nil ||
		core.AsAppError(err).Code != core.CodeConflict {
		t.Fatalf("重复注册应冲突: %v", err)
	}

	if _, err := svc.LoginEndUser(ctxA, iam.LoginInput{Identifier: "13700000001", Password: "bad"}); err == nil {
		t.Fatal("错误密码不应登录")
	} else if core.AsAppError(err).Code != core.CodeUnauthorized {
		t.Fatalf("错误密码应未授权: %v", err)
	}
	login, err := svc.LoginEndUser(ctxA, iam.LoginInput{Identifier: "13700000001", Password: "pass123"})
	if err != nil {
		t.Fatalf("enduser login: %v", err)
	}
	auth, err := jwtMgr.Verify(login.AccessToken)
	if err != nil || auth.SubjectType != core.SubjectEndUser {
		t.Fatalf("C 端令牌异常: %+v err=%v", auth, err)
	}
	uctx := core.WithAuth(ctxA, auth)
	profile, err := svc.EndUserProfile(uctx)
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	if profile.Phone != "13700000001" || profile.Status != "active" {
		t.Fatalf("资料异常: %+v", profile)
	}
	if _, err := svc.EndUserProfile(ctxA); err == nil || core.AsAppError(err).Code != core.CodeUnauthorized {
		t.Fatalf("未登录读取资料应拒绝: %v", err)
	}
	if users, total, err := svc.ListEndUsers(ctxA, iam.EndUserQuery{Keyword: "1370000"}); err != nil || total != 1 || len(users) != 1 {
		t.Fatalf("C 端用户列表异常: total=%d err=%v", total, err)
	}
	stats, err := svc.EndUserSummary(ctxA)
	if err != nil || stats.Total != 1 || stats.Disabled != 0 {
		t.Fatalf("C 端统计异常: %+v err=%v", stats, err)
	}

	if _, err := svc.UpdateEndUser(ctxA, profile.ID, iam.UpdateEndUserInput{Status: "frozen"}); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("非法状态应拒绝: %v", err)
	}
	if _, err := svc.UpdateEndUser(ctxA, "missing", iam.UpdateEndUserInput{}); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("不存在用户应 404: %v", err)
	}
	updated, err := svc.UpdateEndUser(ctxA, profile.ID, iam.UpdateEndUserInput{Nickname: "运营改名", Status: "disabled"})
	if err != nil {
		t.Fatalf("update enduser: %v", err)
	}
	if updated.Nickname != "运营改名" || updated.Status != "disabled" {
		t.Fatalf("更新结果异常: %+v", updated)
	}
	if _, err := svc.EndUserProfile(uctx); err == nil || core.AsAppError(err).Code != core.CodeUnauthorized {
		t.Fatalf("禁用后资料不可读: %v", err)
	}
	if _, err := svc.LoginEndUser(ctxA, iam.LoginInput{Identifier: "13700000001", Password: "pass123"}); err == nil {
		t.Fatal("禁用用户不应能登录")
	}

	if _, err := svc.UpdateEndUser(ctxA, profile.ID, iam.UpdateEndUserInput{Status: "active"}); err != nil {
		t.Fatalf("reactivate: %v", err)
	}
	if err := svc.ResetEndUserPassword(ctxA, profile.ID, "12"); err == nil ||
		core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("过短密码应拒绝: %v", err)
	}
	if err := svc.ResetEndUserPassword(ctxA, "missing", "pass456"); err == nil ||
		core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("不存在用户应 404: %v", err)
	}
	if err := svc.ResetEndUserPassword(ctxA, profile.ID, "pass456"); err != nil {
		t.Fatalf("reset enduser password: %v", err)
	}
	if _, err := svc.LoginEndUser(ctxA, iam.LoginInput{Identifier: "13700000001", Password: "pass123"}); err == nil {
		t.Fatal("旧密码不应可登录")
	}
	if _, err := svc.LoginEndUser(ctxA, iam.LoginInput{Identifier: "13700000001", Password: "pass456"}); err != nil {
		t.Fatalf("新密码应可登录: %v", err)
	}

	if err := svc.DeleteEndUser(ctxA, "missing"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("删除不存在用户应 404: %v", err)
	}
	if err := svc.DeleteEndUser(ctxA, profile.ID); err != nil {
		t.Fatalf("delete enduser: %v", err)
	}
	if _, err := svc.LoginEndUser(ctxA, iam.LoginInput{Identifier: "13700000001", Password: "pass456"}); err == nil {
		t.Fatal("删除后不应能登录")
	}

	// 跨租户隔离：B 上下文看不到 A 的 C 端用户。
	if _, total, err := svc.ListEndUsers(tenantCtxB(), iam.EndUserQuery{}); err != nil || total != 0 {
		t.Fatalf("租户 B 泄漏 C 端用户: total=%d err=%v", total, err)
	}
}
