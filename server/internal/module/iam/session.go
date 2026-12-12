package iam

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"gorm.io/gorm"
)

const (
	sessionKeyPrefix = "iam:sess:"
	sessionIdxPrefix = "iam:sessidx:"
	refreshKeyPrefix = "iam:refresh:"
)

// sessionRecord 会话/刷新令牌元数据。
type sessionRecord struct {
	SubjectType string `json:"st"`
	SubjectID   string `json:"uid"`
	AccountID   string `json:"aid"`
	TenantID    string `json:"tid"`
	TenantCode  string `json:"tcode"`
	SID         string `json:"sid"`
}

// SessionStore 会话存储：优先缓存，数据库持久化兜底。
// 未启用 Redis 时缓存是进程内存，重启会清空，借助数据库恢复登录态。
type SessionStore struct {
	cache      cache.Cache
	db         *gorm.DB
	ttl        time.Duration
	refreshTTL time.Duration
}

func NewSessionStore(c cache.Cache, db *gorm.DB, ttl, refreshTTL time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	if refreshTTL <= 0 {
		refreshTTL = 14 * 24 * time.Hour
	}
	return &SessionStore{cache: c, db: db, ttl: ttl, refreshTTL: refreshTTL}
}

func sidKey(sid string) string { return sessionKeyPrefix + sid }

func (s *SessionStore) idxKey(subjectType, subjectID string) string {
	return sessionIdxPrefix + subjectType + ":" + subjectID
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Create 创建会话并登记到主体索引。
func (s *SessionStore) Create(ctx context.Context, auth *core.AuthContext) error {
	if s == nil || s.cache == nil || auth.SID == "" {
		return nil
	}
	rec := sessionRecord{
		SubjectType: string(auth.SubjectType),
		SubjectID:   auth.SubjectID,
		AccountID:   auth.AccountID,
		TenantID:    auth.TenantID,
		TenantCode:  auth.TenantCode,
		SID:         auth.SID,
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := s.cache.Set(ctx, sidKey(auth.SID), string(raw), s.refreshTTL); err != nil {
		return err
	}
	s.persistSession(ctx, auth.SID, rec)
	s.cleanupExpired(ctx)
	idxKey := s.idxKey(string(auth.SubjectType), auth.SubjectID)
	sids := s.loadIndex(ctx, idxKey)
	for _, sid := range sids {
		if sid == auth.SID {
			return nil
		}
	}
	sids = append(sids, auth.SID)
	return s.saveIndex(ctx, idxKey, sids)
}

// Valid 校验会话是否仍然有效（被踢下线后立即失效）。
func (s *SessionStore) Valid(ctx context.Context, sid string) bool {
	if s == nil || sid == "" {
		return false
	}
	if s.cache != nil {
		if _, ok, err := s.cache.Get(ctx, sidKey(sid)); err == nil && ok {
			return true
		}
	}
	if s.db == nil {
		return false
	}
	var row AuthSession
	if err := s.db.WithContext(ctx).Where("sid = ? AND expires_at > ?", sid, time.Now()).First(&row).Error; err != nil {
		return false
	}
	// 回填缓存，避免重启后每个请求都查库。
	if s.cache != nil {
		rec := sessionRecord{
			SubjectType: row.SubjectType,
			SubjectID:   row.SubjectID,
			AccountID:   row.AccountID,
			TenantID:    row.TenantID,
			TenantCode:  row.TenantCode,
			SID:         row.SID,
		}
		if raw, err := json.Marshal(rec); err == nil {
			_ = s.cache.Set(ctx, sidKey(sid), string(raw), time.Until(row.ExpiresAt))
		}
	}
	return true
}

// Revoke 撤销单个会话。
func (s *SessionStore) Revoke(ctx context.Context, sid string) {
	if s == nil || sid == "" {
		return
	}
	if s.cache != nil {
		_ = s.cache.Delete(ctx, sidKey(sid))
	}
	if s.db != nil {
		_ = s.db.WithContext(ctx).Where("sid = ?", sid).Delete(&AuthSession{}).Error
		_ = s.db.WithContext(ctx).Where("sid = ?", sid).Delete(&AuthRefreshToken{}).Error
	}
}

// RevokeSubject 踢下线：撤销某个主体的全部会话。
func (s *SessionStore) RevokeSubject(ctx context.Context, subjectType core.SubjectType, subjectID string) {
	if s == nil || subjectID == "" {
		return
	}
	idxKey := s.idxKey(string(subjectType), subjectID)
	sids := s.loadIndex(ctx, idxKey)
	if s.db != nil {
		var rows []AuthSession
		if err := s.db.WithContext(ctx).Where("subject_type = ? AND subject_id = ?", string(subjectType), subjectID).Find(&rows).Error; err == nil {
			for _, row := range rows {
				sids = append(sids, row.SID)
			}
		}
	}
	for _, sid := range sids {
		if s.cache != nil {
			_ = s.cache.Delete(ctx, sidKey(sid))
		}
	}
	if s.cache != nil {
		_ = s.cache.Delete(ctx, idxKey)
	}
	if s.db != nil {
		_ = s.db.WithContext(ctx).Where("subject_type = ? AND subject_id = ?", string(subjectType), subjectID).Delete(&AuthSession{}).Error
		_ = s.db.WithContext(ctx).Where("subject_type = ? AND subject_id = ?", string(subjectType), subjectID).Delete(&AuthRefreshToken{}).Error
	}
}

// SaveRefresh 保存刷新令牌。
func (s *SessionStore) SaveRefresh(ctx context.Context, token string, rec sessionRecord) error {
	if s == nil || token == "" {
		return nil
	}
	if s.cache != nil {
		raw, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		if err := s.cache.Set(ctx, refreshKeyPrefix+token, string(raw), s.refreshTTL); err != nil {
			return err
		}
	}
	if s.db != nil {
		row := AuthRefreshToken{
			TokenHash:   hashToken(token),
			SID:         rec.SID,
			SubjectType: rec.SubjectType,
			SubjectID:   rec.SubjectID,
			AccountID:   rec.AccountID,
			TenantID:    rec.TenantID,
			TenantCode:  rec.TenantCode,
			ExpiresAt:   time.Now().Add(s.refreshTTL),
			CreatedAt:   time.Now(),
		}
		if err := s.db.WithContext(ctx).Save(&row).Error; err != nil {
			slog.Warn("持久化刷新令牌失败", "sid", rec.SID, "err", err)
		}
	}
	return nil
}

// ConsumeRefresh 校验并消费刷新令牌（轮换：旧令牌立即失效）。
func (s *SessionStore) ConsumeRefresh(ctx context.Context, token string) (sessionRecord, error) {
	if s == nil || token == "" {
		return sessionRecord{}, core.Unauthorized("刷新令牌无效")
	}
	var (
		rec    sessionRecord
		loaded bool
	)
	if s.cache != nil {
		key := refreshKeyPrefix + token
		if raw, ok, err := s.cache.Get(ctx, key); err == nil && ok {
			if err := json.Unmarshal([]byte(raw), &rec); err != nil {
				return sessionRecord{}, core.Unauthorized("刷新令牌无效")
			}
			loaded = true
			_ = s.cache.Delete(ctx, key)
		}
	}
	if s.db != nil {
		hash := hashToken(token)
		var row AuthRefreshToken
		if err := s.db.WithContext(ctx).Where("token_hash = ? AND expires_at > ?", hash, time.Now()).First(&row).Error; err == nil {
			_ = s.db.WithContext(ctx).Where("token_hash = ?", hash).Delete(&AuthRefreshToken{}).Error
			if !loaded {
				rec = sessionRecord{
					SubjectType: row.SubjectType,
					SubjectID:   row.SubjectID,
					AccountID:   row.AccountID,
					TenantID:    row.TenantID,
					TenantCode:  row.TenantCode,
					SID:         row.SID,
				}
				loaded = true
			}
		}
	}
	if !loaded {
		return sessionRecord{}, core.Unauthorized("刷新令牌已失效，请重新登录")
	}
	return rec, nil
}

// persistSession 将会话写入数据库，缓存失效（如进程重启）后仍可恢复。
func (s *SessionStore) persistSession(ctx context.Context, sid string, rec sessionRecord) {
	if s.db == nil {
		return
	}
	now := time.Now()
	row := AuthSession{
		SID:         sid,
		SubjectType: rec.SubjectType,
		SubjectID:   rec.SubjectID,
		AccountID:   rec.AccountID,
		TenantID:    rec.TenantID,
		TenantCode:  rec.TenantCode,
		ExpiresAt:   now.Add(s.refreshTTL),
		CreatedAt:   now,
	}
	if err := s.db.WithContext(ctx).Save(&row).Error; err != nil {
		slog.Warn("持久化登录会话失败", "sid", sid, "err", err)
	}
}

// cleanupExpired 清理已过期的会话与刷新令牌，避免表无限增长。
func (s *SessionStore) cleanupExpired(ctx context.Context) {
	if s.db == nil {
		return
	}
	now := time.Now()
	_ = s.db.WithContext(ctx).Where("expires_at < ?", now).Delete(&AuthSession{}).Error
	_ = s.db.WithContext(ctx).Where("expires_at < ?", now).Delete(&AuthRefreshToken{}).Error
}

func (s *SessionStore) loadIndex(ctx context.Context, key string) []string {
	if s.cache == nil {
		return nil
	}
	raw, ok, err := s.cache.Get(ctx, key)
	if err != nil || !ok {
		return nil
	}
	var sids []string
	if err := json.Unmarshal([]byte(raw), &sids); err != nil {
		return nil
	}
	return sids
}

func (s *SessionStore) saveIndex(ctx context.Context, key string, sids []string) error {
	raw, err := json.Marshal(sids)
	if err != nil {
		return err
	}
	return s.cache.Set(ctx, key, string(raw), s.refreshTTL)
}
