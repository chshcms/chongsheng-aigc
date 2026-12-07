package iam_test

import (
	"testing"

	"github.com/chongsheng-aigc/server/internal/module/iam"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := iam.HashPassword("Admin@123456")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !iam.VerifyPassword(hash, "Admin@123456") {
		t.Fatal("correct password rejected")
	}
	if iam.VerifyPassword(hash, "wrong-password") {
		t.Fatal("wrong password accepted")
	}
	if iam.VerifyPassword("not-a-hash", "Admin@123456") {
		t.Fatal("invalid hash accepted")
	}
}
