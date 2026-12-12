package iam_test

import (
	"testing"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"github.com/chongsheng-aigc/server/internal/module/iam"
)

// TestSessionSurvivesRestart 验证未启用 Redis（内存缓存）时，重启后会话与刷新令牌可从数据库恢复。
func TestSessionSurvivesRestart(t *testing.T) {
	svc, db, jwtMgr := setupP1(t)
	ctx := tenantCtxA()

	login, err := svc.LoginAdmin(ctx, iam.LoginInput{Identifier: "13800000001", Password: "pass123"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	auth, err := jwtMgr.Verify(login.AccessToken)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	// 模拟重启：同一个数据库，全新的内存缓存。
	restarted := iam.NewService(db, jwtMgr, cache.New(config.RedisConfig{}))
	if !restarted.Sessions().Valid(ctx, auth.SID) {
		t.Fatal("重启后会话应由数据库恢复")
	}
	rec, err := restarted.Sessions().ConsumeRefresh(ctx, login.RefreshToken)
	if err != nil {
		t.Fatalf("重启后刷新令牌应可用: %v", err)
	}
	if rec.SID != auth.SID {
		t.Fatalf("刷新令牌恢复的会话不一致: %s != %s", rec.SID, auth.SID)
	}

	// 撤销后再次模拟重启，会话不应被恢复。
	restarted.Sessions().Revoke(ctx, auth.SID)
	again := iam.NewService(db, jwtMgr, cache.New(config.RedisConfig{}))
	if again.Sessions().Valid(ctx, auth.SID) {
		t.Fatal("撤销的会话不应在重启后恢复")
	}
}
