package user

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// Service 用户端收藏、反馈与埋点。
type Service struct{ db *gorm.DB }

func NewService(db *gorm.DB) *Service { return &Service{db: db} }

func (s *Service) conn(ctx context.Context) *gorm.DB { return database.Scoped(ctx, s.db) }

// FavoriteView 收藏视图，附带解析后的元数据。
type FavoriteView struct {
	Favorite
	Meta map[string]any `json:"meta"`
}

func toFavoriteView(row Favorite) FavoriteView {
	meta := map[string]any{}
	_ = json.Unmarshal([]byte(row.MetaJSON), &meta)
	return FavoriteView{Favorite: row, Meta: meta}
}

// ListFavorites 当前用户收藏列表。
func (s *Service) ListFavorites(ctx context.Context, ownerID, targetType string) ([]FavoriteView, error) {
	if ownerID == "" {
		return nil, core.Unauthorized("请先登录")
	}
	tx := s.conn(ctx).Where("owner_id = ?", ownerID).Order("created_at desc").Limit(200)
	if targetType != "" {
		tx = tx.Where("target_type = ?", targetType)
	}
	var rows []Favorite
	if err := tx.Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make([]FavoriteView, 0, len(rows))
	for _, row := range rows {
		out = append(out, toFavoriteView(row))
	}
	return out, nil
}

// AddFavorite 新增收藏，重复收藏直接返回已有记录。
func (s *Service) AddFavorite(ctx context.Context, ownerID, targetType, targetID, title string, meta map[string]any) (*FavoriteView, error) {
	if ownerID == "" {
		return nil, core.Unauthorized("请先登录")
	}
	targetType = strings.TrimSpace(targetType)
	targetID = strings.TrimSpace(targetID)
	if targetType == "" || targetID == "" {
		return nil, core.BadRequest("收藏目标不能为空")
	}
	var existing Favorite
	err := s.conn(ctx).Where("owner_id = ? AND target_type = ? AND target_id = ?", ownerID, targetType, targetID).First(&existing).Error
	if err == nil {
		view := toFavoriteView(existing)
		return &view, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, core.Internal(err)
	}
	raw, _ := json.Marshal(meta)
	row := Favorite{
		ID: core.NewID(), OwnerID: ownerID, TargetType: targetType, TargetID: targetID,
		Title: strings.TrimSpace(title), MetaJSON: string(raw), CreatedAt: time.Now().UTC(),
	}
	if err := s.conn(ctx).Create(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toFavoriteView(row)
	return &view, nil
}

// RemoveFavorite 取消收藏。
func (s *Service) RemoveFavorite(ctx context.Context, ownerID, id string) error {
	if ownerID == "" {
		return core.Unauthorized("请先登录")
	}
	result := s.conn(ctx).Where("id = ? AND owner_id = ?", id, ownerID).Delete(&Favorite{})
	if result.Error != nil {
		return core.Internal(result.Error)
	}
	if result.RowsAffected == 0 {
		return core.NotFound("收藏不存在")
	}
	return nil
}

// CreateFeedback 提交反馈。
func (s *Service) CreateFeedback(ctx context.Context, ownerID, content, contact, page string) (*Feedback, error) {
	if ownerID == "" {
		return nil, core.Unauthorized("请先登录")
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, core.BadRequest("请填写反馈内容")
	}
	row := Feedback{
		ID: core.NewID(), OwnerID: ownerID, Content: content, Contact: strings.TrimSpace(contact),
		Page: strings.TrimSpace(page), Status: FeedbackPending, CreatedAt: time.Now().UTC(),
	}
	if err := s.conn(ctx).Create(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &row, nil
}

// ListFeedback 当前用户反馈列表。
func (s *Service) ListFeedback(ctx context.Context, ownerID string) ([]Feedback, error) {
	if ownerID == "" {
		return nil, core.Unauthorized("请先登录")
	}
	var rows []Feedback
	if err := s.conn(ctx).Where("owner_id = ?", ownerID).Order("created_at desc").Limit(50).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	if rows == nil {
		rows = []Feedback{}
	}
	return rows, nil
}

// ListAllFeedback 租户后台查看全部反馈。
func (s *Service) ListAllFeedback(ctx context.Context, status string) ([]Feedback, error) {
	tx := s.conn(ctx).Order("created_at desc").Limit(200)
	if status != "" {
		tx = tx.Where("status = ?", status)
	}
	var rows []Feedback
	if err := tx.Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	if rows == nil {
		rows = []Feedback{}
	}
	return rows, nil
}

// ReplyFeedback 回复反馈并标记为已处理。
func (s *Service) ReplyFeedback(ctx context.Context, id, reply string) (*Feedback, error) {
	reply = strings.TrimSpace(reply)
	if reply == "" {
		return nil, core.BadRequest("请填写回复内容")
	}
	var row Feedback
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("反馈不存在")
		}
		return nil, core.Internal(err)
	}
	if err := s.conn(ctx).Model(&Feedback{}).Where("id = ?", id).
		Updates(map[string]any{"reply": reply, "status": FeedbackResolved}).Error; err != nil {
		return nil, core.Internal(err)
	}
	row.Reply = reply
	row.Status = FeedbackResolved
	return &row, nil
}

// TrackEvent 记录埋点事件。
func (s *Service) TrackEvent(ctx context.Context, ownerID, name, page string, meta map[string]any) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return core.BadRequest("事件名不能为空")
	}
	raw, _ := json.Marshal(meta)
	row := Event{
		ID: core.NewID(), OwnerID: ownerID, Name: name, Page: strings.TrimSpace(page),
		MetaJSON: string(raw), CreatedAt: time.Now().UTC(),
	}
	if err := s.conn(ctx).Create(&row).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}
