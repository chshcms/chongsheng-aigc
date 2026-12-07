package notice

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// Service 站点通知领域服务：公告维护与 C 端阅读状态。
type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service { return &Service{db: db} }

func (s *Service) conn(ctx context.Context) *gorm.DB { return database.Scoped(ctx, s.db) }

func nowUTC() time.Time { return time.Now().UTC() }

// Input 公告保存入参。
type Input struct {
	Title   string
	Content string
	Kind    string
	Level   string
	Status  string
	Pinned  bool
	// Popup 是否在站点首页弹窗展示。
	Popup bool
	Sort  int
}

func normalise(in *Input) error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return core.BadRequest("公告标题不能为空")
	}
	switch in.Kind {
	case KindNotice, KindActivity, KindSystem:
	default:
		in.Kind = KindNotice
	}
	if in.Level != LevelWarning {
		in.Level = LevelInfo
	}
	if in.Status != StatusPublished {
		in.Status = StatusDraft
	}
	return nil
}

// List 管理端公告分页列表。
func (s *Service) List(ctx context.Context, q core.PageQuery, status, keyword string) ([]Notice, int64, error) {
	tx := s.conn(ctx).Model(&Notice{})
	if status != "" {
		tx = tx.Where("status = ?", status)
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + kw + "%"
		tx = tx.Where("title LIKE ? OR content LIKE ?", like, like)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []Notice
	if err := tx.Order("pinned desc, sort asc, created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	return rows, total, nil
}

// Get 查看单条公告。
func (s *Service) Get(ctx context.Context, id string) (*Notice, error) {
	var row Notice
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("公告不存在")
		}
		return nil, core.Internal(err)
	}
	return &row, nil
}

// Save 创建或更新公告。
func (s *Service) Save(ctx context.Context, id string, in Input) (*Notice, error) {
	if err := normalise(&in); err != nil {
		return nil, err
	}
	db := s.conn(ctx)
	now := nowUTC()
	var row Notice
	if id != "" {
		if err := db.Where("id = ?", id).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("公告不存在")
			}
			return nil, core.Internal(err)
		}
	}
	if row.ID == "" {
		row = Notice{ID: core.NewID(), CreatedAt: now}
	}
	wasPublished := row.Status == StatusPublished
	row.Title = in.Title
	row.Content = in.Content
	row.Kind = in.Kind
	row.Level = in.Level
	row.Status = in.Status
	row.Pinned = in.Pinned
	row.Popup = in.Popup
	row.Sort = in.Sort
	row.UpdatedAt = now
	if in.Status == StatusPublished && (!wasPublished || row.PublishedAt == nil) {
		row.PublishedAt = &now
	}
	if err := db.Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &row, nil
}

// Publish 发布公告。
func (s *Service) Publish(ctx context.Context, id string) (*Notice, error) {
	row, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	now := nowUTC()
	if row.PublishedAt == nil {
		row.PublishedAt = &now
	}
	row.Status = StatusPublished
	row.UpdatedAt = now
	if err := s.conn(ctx).Save(row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return row, nil
}

// Delete 删除公告及其阅读记录。
func (s *Service) Delete(ctx context.Context, id string) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	db := s.conn(ctx)
	if err := db.Where("notice_id = ?", id).Delete(&NoticeRead{}).Error; err != nil {
		return core.Internal(err)
	}
	if err := db.Delete(&Notice{}, "id = ?", id).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// ClientNotice C 端公告视图，附带阅读状态。
type ClientNotice struct {
	Notice
	Read bool `json:"read"`
}

// ClientListResult C 端公告分页结果，附带未读数。
type ClientListResult struct {
	List        []ClientNotice `json:"list"`
	Total       int64          `json:"total"`
	UnreadCount int            `json:"unreadCount"`
	Page        int            `json:"page"`
	PageSize    int            `json:"pageSize"`
}

// readIDs 返回已发布公告及指定用户已读的公告 ID 集合。
func (s *Service) readIDs(ctx context.Context, userType, userID string) (map[string]bool, []Notice, error) {
	db := s.conn(ctx)
	var published []Notice
	if err := db.Select("id").Where("status = ?", StatusPublished).Find(&published).Error; err != nil {
		return nil, nil, core.Internal(err)
	}
	var ids []string
	if err := db.Model(&NoticeRead{}).Where("user_type = ? AND user_id = ?", userType, userID).Pluck("notice_id", &ids).Error; err != nil {
		return nil, nil, core.Internal(err)
	}
	read := make(map[string]bool, len(ids))
	for _, id := range ids {
		read[id] = true
	}
	return read, published, nil
}

// ClientList C 端已发布公告列表，附带每条已读状态与总未读数。
func (s *Service) ClientList(ctx context.Context, q core.PageQuery, userType, userID string) (*ClientListResult, error) {
	read, published, err := s.readIDs(ctx, userType, userID)
	if err != nil {
		return nil, err
	}
	unread := 0
	for _, item := range published {
		if !read[item.ID] {
			unread++
		}
	}
	tx := s.conn(ctx).Model(&Notice{}).Where("status = ?", StatusPublished)
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, core.Internal(err)
	}
	var rows []Notice
	if err := tx.Order("pinned desc, sort asc, published_at desc, created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	list := make([]ClientNotice, 0, len(rows))
	for _, row := range rows {
		list = append(list, ClientNotice{Notice: row, Read: read[row.ID]})
	}
	return &ClientListResult{List: list, Total: total, UnreadCount: unread, Page: q.Page, PageSize: q.PageSize}, nil
}

// ClientPopup 返回当前用户需要弹窗展示的最新公告；已读或未开启弹窗时返回 nil。
func (s *Service) ClientPopup(ctx context.Context, userType, userID string) (*ClientNotice, error) {
	db := s.conn(ctx)
	var row Notice
	err := db.Where("status = ? AND popup = ?", StatusPublished, true).
		Order("published_at DESC, created_at DESC").First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, core.Internal(err)
	}
	var count int64
	if userID != "" {
		if err := db.Model(&NoticeRead{}).
			Where("notice_id = ? AND user_type = ? AND user_id = ?", row.ID, userType, userID).
			Count(&count).Error; err != nil {
			return nil, core.Internal(err)
		}
	}
	if count > 0 {
		return nil, nil
	}
	return &ClientNotice{Notice: row, Read: false}, nil
}

// UnreadCount 当前用户未读公告数。
func (s *Service) UnreadCount(ctx context.Context, userType, userID string) (int, error) {
	read, published, err := s.readIDs(ctx, userType, userID)
	if err != nil {
		return 0, err
	}
	unread := 0
	for _, item := range published {
		if !read[item.ID] {
			unread++
		}
	}
	return unread, nil
}

// MarkRead 标记单条公告已读（幂等）。
func (s *Service) MarkRead(ctx context.Context, id, userType, userID string) error {
	var row Notice
	if err := s.conn(ctx).Where("id = ? AND status = ?", id, StatusPublished).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return core.NotFound("公告不存在")
		}
		return core.Internal(err)
	}
	db := s.conn(ctx)
	var count int64
	if err := db.Model(&NoticeRead{}).Where("notice_id = ? AND user_type = ? AND user_id = ?", id, userType, userID).Count(&count).Error; err != nil {
		return core.Internal(err)
	}
	if count > 0 {
		return nil
	}
	record := NoticeRead{
		ID:       core.NewID(),
		NoticeID: id,
		UserType: userType,
		UserID:   userID,
		ReadAt:   nowUTC(),
	}
	if err := db.Create(&record).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// MarkAllRead 全部已读，跳过已读记录。
func (s *Service) MarkAllRead(ctx context.Context, userType, userID string) (int, error) {
	read, published, err := s.readIDs(ctx, userType, userID)
	if err != nil {
		return 0, err
	}
	db := s.conn(ctx)
	now := nowUTC()
	created := 0
	for _, item := range published {
		if read[item.ID] {
			continue
		}
		record := NoticeRead{
			ID:       core.NewID(),
			NoticeID: item.ID,
			UserType: userType,
			UserID:   userID,
			ReadAt:   now,
		}
		if err := db.Create(&record).Error; err != nil {
			return created, core.Internal(err)
		}
		created++
	}
	return created, nil
}
