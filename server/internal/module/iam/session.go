package iam

import (
	"context"
	"encoding/json"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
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

// SessionStore 基于缓存的会话存储，支持踢下线与刷新令牌轮换。
type SessionStore struct {
	cache      cache.Cache
	ttl        time.Duration
	refreshTTL time.Duration
}

func NewSessionStore(c cache.Cache, ttl, refreshTTL time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	if refreshTTL <= 0 {
		refreshTTL = 14 * 24 * time.Hour
	}
	return &SessionStore{cache: c, ttl: ttl, refreshTTL: refreshTTL}
}

func sidKey(sid string) string { return sessionKeyPrefix + sid }

func (s *SessionStore) idxKey(subjectType, subjectID string) string {
	return sessionIdxPrefix + subjectType + ":" + subjectID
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
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := s.cache.Set(ctx, sidKey(auth.SID), string(raw), s.refreshTTL); err != nil {
		return err
	}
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
	if s == nil || s.cache == nil || sid == "" {
		return false
	}
	_, ok, err := s.cache.Get(ctx, sidKey(sid))
	return err == nil && ok
}

// Revoke 撤销单个会话。
func (s *SessionStore) Revoke(ctx context.Context, sid string) {
	if s == nil || s.cache == nil || sid == "" {
		return
	}
	_ = s.cache.Delete(ctx, sidKey(sid))
}

// RevokeSubject 踢下线：撤销某个主体的全部会话。
func (s *SessionStore) RevokeSubject(ctx context.Context, subjectType core.SubjectType, subjectID string) {
	if s == nil || s.cache == nil || subjectID == "" {
		return
	}
	idxKey := s.idxKey(string(subjectType), subjectID)
	for _, sid := range s.loadIndex(ctx, idxKey) {
		_ = s.cache.Delete(ctx, sidKey(sid))
	}
	_ = s.cache.Delete(ctx, idxKey)
}

// SaveRefresh 保存刷新令牌。
func (s *SessionStore) SaveRefresh(ctx context.Context, token string, rec sessionRecord) error {
	if s == nil || s.cache == nil || token == "" {
		return nil
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return s.cache.Set(ctx, refreshKeyPrefix+token, string(raw), s.refreshTTL)
}

// ConsumeRefresh 校验并消费刷新令牌（轮换：旧令牌立即失效）。
func (s *SessionStore) ConsumeRefresh(ctx context.Context, token string) (sessionRecord, error) {
	if s == nil || s.cache == nil || token == "" {
		return sessionRecord{}, core.Unauthorized("刷新令牌无效")
	}
	key := refreshKeyPrefix + token
	raw, ok, err := s.cache.Get(ctx, key)
	if err != nil || !ok {
		return sessionRecord{}, core.Unauthorized("刷新令牌已失效，请重新登录")
	}
	_ = s.cache.Delete(ctx, key)
	var rec sessionRecord
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		return sessionRecord{}, core.Unauthorized("刷新令牌无效")
	}
	return rec, nil
}

func (s *SessionStore) loadIndex(ctx context.Context, key string) []string {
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
