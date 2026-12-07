package iam

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/golang-jwt/jwt/v5"
)

// Claims JWT 载荷。
type Claims struct {
	SubjectType string   `json:"st"`
	SubjectID   string   `json:"uid"`
	Name        string   `json:"name"`
	Avatar      string   `json:"avatar"`
	TenantID    string   `json:"tid,omitempty"`
	TenantCode  string   `json:"tcode,omitempty"`
	Roles       []string `json:"roles"`
	Perms       []string `json:"perms"`
	SID         string   `json:"sid"`
	jwt.RegisteredClaims
}

// JWTManager 签发与校验 access token。
type JWTManager struct {
	secret     []byte
	issuer     string
	ttl        time.Duration
	refreshTTL time.Duration
}

func NewJWTManager(cfg config.JWTConfig) *JWTManager {
	return &JWTManager{
		secret:     []byte(cfg.Secret),
		issuer:     cfg.Issuer,
		ttl:        cfg.AccessTTL,
		refreshTTL: cfg.RefreshTTL,
	}
}

// NewOpaqueToken 生成不可预测的刷新令牌。
func NewOpaqueToken() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return core.NewID() + core.NewID()
	}
	return hex.EncodeToString(buf)
}

// Issue 签发 access token，返回 token 与有效期秒数。
func (m *JWTManager) Issue(auth *core.AuthContext, name, avatar string) (string, int64, error) {
	return m.IssueWithTTL(auth, name, avatar, m.ttl)
}

// IssueWithTTL 指定有效期的签发（代管登录使用更短有效期）。
func (m *JWTManager) IssueWithTTL(auth *core.AuthContext, name, avatar string, ttl time.Duration) (string, int64, error) {
	now := time.Now()
	if ttl <= 0 {
		ttl = m.ttl
	}
	sid := auth.SID
	if sid == "" {
		sid = core.NewID()
		auth.SID = sid
	}
	perms := make([]string, 0, len(auth.Permissions))
	for code := range auth.Permissions {
		perms = append(perms, code)
	}
	claims := Claims{
		SubjectType: string(auth.SubjectType),
		SubjectID:   auth.SubjectID,
		Name:        name,
		Avatar:      avatar,
		TenantID:    auth.TenantID,
		TenantCode:  auth.TenantCode,
		Roles:       auth.Roles,
		Perms:       perms,
		SID:         sid,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.issuer,
			Subject:   auth.AccountID,
			Audience:  []string{string(auth.SubjectType)},
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			ID:        core.NewID(),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", 0, err
	}
	return signed, int64(ttl.Seconds()), nil
}

// Verify 校验 token 并返回认证上下文。
func (m *JWTManager) Verify(raw string) (*core.AuthContext, error) {
	if raw == "" {
		return nil, errors.New("empty token")
	}
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return m.secret, nil
	}, jwt.WithIssuer(m.issuer), jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil || !token.Valid {
		return nil, core.Unauthorized("登录状态无效")
	}
	perms := make(map[string]struct{}, len(claims.Perms))
	for _, code := range claims.Perms {
		perms[code] = struct{}{}
	}
	return &core.AuthContext{
		SubjectType: core.SubjectType(claims.SubjectType),
		SubjectID:   claims.SubjectID,
		AccountID:   claims.Subject,
		TenantID:    claims.TenantID,
		TenantCode:  claims.TenantCode,
		Roles:       claims.Roles,
		Permissions: perms,
		SID:         claims.SID,
		Name:        claims.Name,
		Avatar:      claims.Avatar,
	}, nil
}

func (m *JWTManager) AccessTTL() time.Duration { return m.ttl }

func (m *JWTManager) RefreshTTL() time.Duration {
	if m.refreshTTL <= 0 {
		return 14 * 24 * time.Hour
	}
	return m.refreshTTL
}
