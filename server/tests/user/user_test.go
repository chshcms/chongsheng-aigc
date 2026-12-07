package user_test

import (
	"context"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/user"
)

func setupUser(t *testing.T) (*user.Service, context.Context, context.Context) {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	mod := user.NewModule(db)
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ctxA := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t1", Code: "alpha", Name: "Alpha", Mode: "shared", AIMode: "platform",
	})
	ctxB := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t2", Code: "beta", Name: "Beta", Mode: "shared", AIMode: "platform",
	})
	return mod.Service(), ctxA, ctxB
}

// TestFavoriteLifecycleAndIsolation 验证收藏新增/去重/筛选/取消与租户、用户隔离。
func TestFavoriteLifecycleAndIsolation(t *testing.T) {
	svc, ctxA, ctxB := setupUser(t)

	if _, err := svc.ListFavorites(ctxA, "", ""); err == nil || core.AsAppError(err).Code != core.CodeUnauthorized {
		t.Fatalf("未登录应拒绝: %v", err)
	}
	if _, err := svc.AddFavorite(ctxA, "", "work", "w1", "作品", nil); err == nil || core.AsAppError(err).Code != core.CodeUnauthorized {
		t.Fatalf("未登录应拒绝: %v", err)
	}
	if _, err := svc.AddFavorite(ctxA, "u1", "  ", "w1", "", nil); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("空目标应拒绝: %v", err)
	}

	first, err := svc.AddFavorite(ctxA, "u1", "work", "w1", " 我的作品 ", map[string]any{"cover": "/a.png"})
	if err != nil {
		t.Fatalf("add favorite: %v", err)
	}
	if first.Title != "我的作品" || first.Meta["cover"] != "/a.png" {
		t.Fatalf("收藏内容异常: %+v", first)
	}
	again, err := svc.AddFavorite(ctxA, "u1", "work", "w1", "重复", nil)
	if err != nil {
		t.Fatalf("duplicate add: %v", err)
	}
	if again.ID != first.ID {
		t.Fatalf("重复收藏应返回原记录: %s vs %s", again.ID, first.ID)
	}

	if _, err := svc.AddFavorite(ctxA, "u1", "app", "a1", "应用", nil); err != nil {
		t.Fatalf("add app favorite: %v", err)
	}
	all, err := svc.ListFavorites(ctxA, "u1", "")
	if err != nil || len(all) != 2 {
		t.Fatalf("收藏列表异常: len=%d err=%v", len(all), err)
	}
	works, err := svc.ListFavorites(ctxA, "u1", "work")
	if err != nil || len(works) != 1 {
		t.Fatalf("按类型筛选异常: len=%d err=%v", len(works), err)
	}
	if others, err := svc.ListFavorites(ctxA, "u2", ""); err != nil || len(others) != 0 {
		t.Fatalf("其他用户不应看到收藏: len=%d err=%v", len(others), err)
	}
	if others, err := svc.ListFavorites(ctxB, "u1", ""); err != nil || len(others) != 0 {
		t.Fatalf("租户 B 不应看到收藏: len=%d err=%v", len(others), err)
	}

	if err := svc.RemoveFavorite(ctxA, "u2", first.ID); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("不能删除他人收藏: %v", err)
	}
	if err := svc.RemoveFavorite(ctxA, "u1", "missing"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("删除不存在收藏应 404: %v", err)
	}
	if err := svc.RemoveFavorite(ctxA, "u1", first.ID); err != nil {
		t.Fatalf("remove favorite: %v", err)
	}
	if all, _ := svc.ListFavorites(ctxA, "u1", ""); len(all) != 1 {
		t.Fatalf("删除后应只剩 1 条，实际 %d", len(all))
	}
}

// TestFeedbackFlowAndIsolation 验证反馈提交、后台查看、回复及租户隔离。
func TestFeedbackFlowAndIsolation(t *testing.T) {
	svc, ctxA, ctxB := setupUser(t)

	if _, err := svc.CreateFeedback(ctxA, "", "内容", "", ""); err == nil || core.AsAppError(err).Code != core.CodeUnauthorized {
		t.Fatalf("未登录应拒绝: %v", err)
	}
	if _, err := svc.CreateFeedback(ctxA, "u1", "   ", "", ""); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("空内容应拒绝: %v", err)
	}
	if _, err := svc.ListFeedback(ctxA, ""); err == nil || core.AsAppError(err).Code != core.CodeUnauthorized {
		t.Fatalf("未登录应拒绝: %v", err)
	}

	fb, err := svc.CreateFeedback(ctxA, "u1", "  页面打不开  ", "  a@b.com ", "/work")
	if err != nil {
		t.Fatalf("create feedback: %v", err)
	}
	if fb.Content != "页面打不开" || fb.Contact != "a@b.com" || fb.Status != user.FeedbackPending {
		t.Fatalf("反馈内容异常: %+v", fb)
	}
	if mine, err := svc.ListFeedback(ctxA, "u1"); err != nil || len(mine) != 1 {
		t.Fatalf("本人反馈列表异常: len=%d err=%v", len(mine), err)
	}
	if mine, err := svc.ListFeedback(ctxA, "u2"); err != nil || len(mine) != 0 {
		t.Fatalf("他人反馈列表应为空: len=%d err=%v", len(mine), err)
	}
	if all, err := svc.ListAllFeedback(ctxA, user.FeedbackPending); err != nil || len(all) != 1 {
		t.Fatalf("后台待处理列表异常: len=%d err=%v", len(all), err)
	}
	if all, err := svc.ListAllFeedback(ctxB, ""); err != nil || len(all) != 0 {
		t.Fatalf("租户 B 不应看到租户 A 的反馈: len=%d err=%v", len(all), err)
	}

	if _, err := svc.ReplyFeedback(ctxA, fb.ID, "   "); err == nil || core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("空回复应拒绝: %v", err)
	}
	if _, err := svc.ReplyFeedback(ctxA, "missing", "已处理"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("回复不存在反馈应 404: %v", err)
	}
	replied, err := svc.ReplyFeedback(ctxA, fb.ID, "  已修复  ")
	if err != nil {
		t.Fatalf("reply: %v", err)
	}
	if replied.Status != user.FeedbackResolved || replied.Reply != "已修复" {
		t.Fatalf("回复结果异常: %+v", replied)
	}
	if all, err := svc.ListAllFeedback(ctxA, user.FeedbackResolved); err != nil || len(all) != 1 {
		t.Fatalf("已处理列表异常: len=%d err=%v", len(all), err)
	}
	if all, err := svc.ListAllFeedback(ctxA, user.FeedbackPending); err != nil || len(all) != 0 {
		t.Fatalf("待处理列表应为空: len=%d err=%v", len(all), err)
	}
}
