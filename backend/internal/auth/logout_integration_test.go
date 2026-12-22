package auth

import (
	"context"
	"testing"
)

func TestIntegration_RevokeTokensIncrementsVersion(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	resetSeedUsers(t, db)

	repo := NewRepo(db)
	ctx := context.Background()
	before := mustUser(t, repo, "user")
	beforeVersion := int32(0)
	if before.TokenVersion != nil {
		beforeVersion = *before.TokenVersion
	}

	if err := repo.RevokeTokens(ctx, 3); err != nil {
		t.Fatalf("RevokeTokens: %v", err)
	}
	after := mustUser(t, repo, "user")
	if after.TokenVersion == nil || *after.TokenVersion != beforeVersion+1 {
		t.Fatalf("token_version = %v, want %d", after.TokenVersion, beforeVersion+1)
	}
	if err := repo.RevokeTokens(ctx, 999999); err != nil {
		t.Fatalf("revoking missing user should be a no-op: %v", err)
	}
}
