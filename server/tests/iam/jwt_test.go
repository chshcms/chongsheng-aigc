package iam_test

import (
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/module/iam"
)

func TestJWTIssueAndVerify(t *testing.T) {
	m := iam.NewJWTManager(config.JWTConfig{
		Secret:    "0123456789abcdef0123456789abcdef",
		AccessTTL: time.Hour,
		Issuer:    "test",
	})
	auth := &core.AuthContext{
		SubjectType: core.SubjectMember,
		SubjectID:   "m1",
		AccountID:   "a1",
		Name:        "张三",
		TenantID:    "t1",
		TenantCode:  "demo",
		Roles:       []string{"admin"},
		Permissions: map[string]struct{}{"*": {}},
	}
	token, expiresIn, err := m.Issue(auth, auth.Name, "")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if expiresIn != 3600 {
		t.Fatalf("unexpected expiresIn %d", expiresIn)
	}

	got, err := m.Verify(token)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if got.SubjectID != "m1" || got.TenantID != "t1" || got.TenantCode != "demo" {
		t.Fatalf("unexpected claims: %+v", got)
	}
	if !got.HasPermission("anything") {
		t.Fatal("wildcard permission lost")
	}
}

func TestJWTRejectsTamperedToken(t *testing.T) {
	m := iam.NewJWTManager(config.JWTConfig{
		Secret:    "0123456789abcdef0123456789abcdef",
		AccessTTL: time.Hour,
		Issuer:    "test",
	})
	token, _, err := m.Issue(&core.AuthContext{
		SubjectType: core.SubjectPlatform,
		SubjectID:   "p1",
		AccountID:   "p1",
		Permissions: map[string]struct{}{"*": {}},
	}, "admin", "")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := m.Verify(token + "x"); err == nil {
		t.Fatal("tampered token accepted")
	}
}
