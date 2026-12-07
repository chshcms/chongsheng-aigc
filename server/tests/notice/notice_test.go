package notice_test

import (
	"context"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/notice"
	"gorm.io/gorm"
)

func setupNotice(t *testing.T) (*notice.Service, *gorm.DB, context.Context, context.Context) {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	mod := notice.NewModule(db)
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ctxA := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t1", Code: "alpha", Name: "Alpha", Mode: "shared", AIMode: "platform",
	})
	ctxB := core.WithTenant(context.Background(), &core.TenantContext{
		ID: "t2", Code: "beta", Name: "Beta", Mode: "shared", AIMode: "platform",
	})
	return mod.Service(), db, ctxA, ctxB
}

// TestNoticeAdminCrudAndFilters 验证管理端公告的默认值、发布、更新、筛选与分页。
func TestNoticeAdminCrudAndFilters(t *testing.T) {
	svc, _, ctxA, _ := setupNotice(t)

	if _, err := svc.Save(ctxA, "", notice.Input{Title: "   "}); err == nil {
		t.Fatal("空标题应被拒绝")
	} else if core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("期望参数错误，实际 %v", err)
	}

	draft, err := svc.Save(ctxA, "", notice.Input{Title: " 维护公告 ", Content: "今晚升级", Kind: "bogus", Level: "bogus", Status: "bogus"})
	if err != nil {
		t.Fatalf("save draft: %v", err)
	}
	if draft.Title != "维护公告" || draft.Kind != notice.KindNotice || draft.Level != notice.LevelInfo || draft.Status != notice.StatusDraft {
		t.Fatalf("默认值不符合预期: %+v", draft)
	}
	if draft.PublishedAt != nil {
		t.Fatal("草稿不应有发布时间")
	}

	published, err := svc.Publish(ctxA, draft.ID)
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if published.Status != notice.StatusPublished || published.PublishedAt == nil {
		t.Fatalf("发布状态异常: %+v", published)
	}

	activity, err := svc.Save(ctxA, "", notice.Input{Title: "双十一活动", Content: "限时折扣", Kind: notice.KindActivity, Pinned: true, Sort: 1})
	if err != nil {
		t.Fatalf("save activity: %v", err)
	}

	list, total, err := svc.List(ctxA, core.PageQuery{Page: 1, PageSize: 10}, "", "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 2 || len(list) != 2 || list[0].ID != activity.ID {
		t.Fatalf("置顶公告应排首位: total=%d list=%+v", total, list)
	}

	if _, total, err := svc.List(ctxA, core.PageQuery{Page: 1, PageSize: 10}, notice.StatusPublished, ""); err != nil || total != 1 {
		t.Fatalf("状态筛选异常: total=%d err=%v", total, err)
	}
	if _, total, err := svc.List(ctxA, core.PageQuery{Page: 1, PageSize: 10}, "", "双十一"); err != nil || total != 1 {
		t.Fatalf("关键词筛选异常: total=%d err=%v", total, err)
	}
	if _, total, err := svc.List(ctxA, core.PageQuery{Page: 1, PageSize: 10}, "", "不存在"); err != nil || total != 0 {
		t.Fatalf("无匹配关键词应为空: total=%d err=%v", total, err)
	}
	page, total, err := svc.List(ctxA, core.PageQuery{Page: 2, PageSize: 1}, "", "")
	if err != nil || total != 2 || len(page) != 1 {
		t.Fatalf("分页异常: total=%d len=%d err=%v", total, len(page), err)
	}

	if _, err := svc.Save(ctxA, "missing", notice.Input{Title: "不存在"}); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("更新不存在的公告应 404: %v", err)
	}

	updated, err := svc.Save(ctxA, draft.ID, notice.Input{Title: "维护公告二", Content: "改期", Status: notice.StatusPublished})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Title != "维护公告二" || updated.PublishedAt == nil {
		t.Fatalf("更新后状态异常: %+v", updated)
	}

	if err := svc.Delete(ctxA, draft.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.Get(ctxA, draft.ID); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("删除后应不可见: %v", err)
	}
}

// TestNoticeClientReadFlow 验证 C 端已读/未读统计、幂等标记与多租户隔离。
func TestNoticeClientReadFlow(t *testing.T) {
	svc, db, ctxA, ctxB := setupNotice(t)

	draft, err := svc.Save(ctxA, "", notice.Input{Title: "草稿公告"})
	if err != nil {
		t.Fatalf("save draft: %v", err)
	}
	first, err := svc.Save(ctxA, "", notice.Input{Title: "已发布一", Status: notice.StatusPublished})
	if err != nil {
		t.Fatalf("save published: %v", err)
	}
	if _, err := svc.Save(ctxA, "", notice.Input{Title: "已发布二", Status: notice.StatusPublished}); err != nil {
		t.Fatalf("save published: %v", err)
	}

	result, err := svc.ClientList(ctxA, core.PageQuery{Page: 1, PageSize: 10}, "member", "u1")
	if err != nil {
		t.Fatalf("client list: %v", err)
	}
	if result.Total != 2 || len(result.List) != 2 || result.UnreadCount != 2 {
		t.Fatalf("C 端只应看到已发布公告: %+v", result)
	}
	if result.List[0].Read {
		t.Fatal("初始应为未读")
	}
	if unread, err := svc.UnreadCount(ctxA, "member", "u1"); err != nil || unread != 2 {
		t.Fatalf("未读数异常: %d %v", unread, err)
	}

	if err := svc.MarkRead(ctxA, draft.ID, "member", "u1"); err == nil || core.AsAppError(err).Code != core.CodeNotFound {
		t.Fatalf("草稿不应可标记已读: %v", err)
	}
	if err := svc.MarkRead(ctxA, first.ID, "member", "u1"); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	if err := svc.MarkRead(ctxA, first.ID, "member", "u1"); err != nil {
		t.Fatalf("重复标记应幂等: %v", err)
	}
	var reads int64
	if err := db.WithContext(ctxA).Model(&notice.NoticeRead{}).Where("notice_id = ? AND user_id = ?", first.ID, "u1").Count(&reads).Error; err != nil {
		t.Fatalf("count reads: %v", err)
	}
	if reads != 1 {
		t.Fatalf("重复标记产生了多条记录: %d", reads)
	}
	if unread, _ := svc.UnreadCount(ctxA, "member", "u1"); unread != 1 {
		t.Fatalf("标记一条后未读数应为 1，实际 %d", unread)
	}

	if unread, _ := svc.UnreadCount(ctxA, "member", "u2"); unread != 2 {
		t.Fatalf("其他用户未读数应独立，实际 %d", unread)
	}
	created, err := svc.MarkAllRead(ctxA, "member", "u2")
	if err != nil || created != 2 {
		t.Fatalf("全部已读异常: created=%d err=%v", created, err)
	}
	if created, _ := svc.MarkAllRead(ctxA, "member", "u2"); created != 0 {
		t.Fatalf("重复全部已读不应新增记录，实际 %d", created)
	}
	if unread, _ := svc.UnreadCount(ctxA, "member", "u2"); unread != 0 {
		t.Fatalf("全部已读后未读数应为 0，实际 %d", unread)
	}

	if result, err := svc.ClientList(ctxB, core.PageQuery{Page: 1, PageSize: 10}, "member", "u1"); err != nil || result.Total != 0 {
		t.Fatalf("租户 B 不应看到租户 A 的公告: total=%d err=%v", result.Total, err)
	}
	if _, err := svc.Save(ctxB, "", notice.Input{Title: "B 站公告", Status: notice.StatusPublished}); err != nil {
		t.Fatalf("save tenant B notice: %v", err)
	}
	if unread, _ := svc.UnreadCount(ctxB, "member", "u1"); unread != 1 {
		t.Fatalf("租户 B 未读数应为 1，实际 %d", unread)
	}
	if unread, _ := svc.UnreadCount(ctxA, "member", "u1"); unread != 1 {
		t.Fatalf("租户 A 未读数不应受影响，实际 %d", unread)
	}
}

// TestNoticeDeleteCascadesReadRecords 验证删除公告时同步清理阅读记录。
func TestNoticeDeleteCascadesReadRecords(t *testing.T) {
	svc, db, ctxA, _ := setupNotice(t)
	row, err := svc.Save(ctxA, "", notice.Input{Title: "待删除", Status: notice.StatusPublished})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := svc.MarkRead(ctxA, row.ID, "member", "u1"); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	if err := svc.Delete(ctxA, row.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	var count int64
	if err := db.WithContext(ctxA).Model(&notice.NoticeRead{}).Where("notice_id = ?", row.ID).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("阅读记录未级联删除: %d", count)
	}
}
