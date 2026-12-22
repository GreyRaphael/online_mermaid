package db_test

import (
	"context"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"online_mermaid/internal/db"
)

func TestEnsureAndSaveAdminAuthPersistence(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "auth.db")
	ctx := context.Background()

	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	// First run seeds default password with mustChangePassword=true.
	state, err := database.EnsureAdminAuth(ctx, "Admin1984")
	if err != nil {
		t.Fatalf("EnsureAdminAuth seed failed: %v", err)
	}
	if !state.Seeded || !state.MustChangePassword {
		t.Fatalf("expected seeded=true mustChange=true, got %+v", state)
	}
	if err := bcrypt.CompareHashAndPassword(state.PasswordHash, []byte("Admin1984")); err != nil {
		t.Fatalf("seeded hash does not match Admin1984: %v", err)
	}

	// Second call loads existing seeded state without reseeding.
	state2, err := database.EnsureAdminAuth(ctx, "OtherPass")
	if err != nil {
		t.Fatalf("EnsureAdminAuth reload failed: %v", err)
	}
	if state2.Seeded || !state2.MustChangePassword {
		t.Fatalf("expected seeded=false mustChange=true, got %+v", state2)
	}
	if err := bcrypt.CompareHashAndPassword(state2.PasswordHash, []byte("Admin1984")); err != nil {
		t.Fatalf("reloaded hash changed unexpectedly: %v", err)
	}

	// Save a new password and clear must_change_password, then reopen DB.
	newHash, err := bcrypt.GenerateFromPassword([]byte("NewSecret2026"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("hash new password: %v", err)
	}
	if err := database.SaveAdminPassword(ctx, newHash, false); err != nil {
		t.Fatalf("SaveAdminPassword failed: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	reopened, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer reopened.Close()

	state3, err := reopened.EnsureAdminAuth(ctx, "Admin1984")
	if err != nil {
		t.Fatalf("EnsureAdminAuth after reopen failed: %v", err)
	}
	if state3.Seeded || state3.MustChangePassword {
		t.Fatalf("expected seeded=false mustChange=false after reopen, got %+v", state3)
	}
	if err := bcrypt.CompareHashAndPassword(state3.PasswordHash, []byte("NewSecret2026")); err != nil {
		t.Fatalf("persisted hash does not match NewSecret2026: %v", err)
	}
}

func TestEnsureAdminAuthRejectsCorruptedHash(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()

	ctx := context.Background()
	if _, err := database.ExecContext(ctx,
		`INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)`,
		db.SettingAdminPasswordHash, "not-a-bcrypt-hash",
	); err != nil {
		t.Fatalf("insert corrupted hash: %v", err)
	}

	if _, err := database.EnsureAdminAuth(ctx, "Admin1984"); err == nil {
		t.Fatal("expected error for corrupted persisted admin password hash")
	}
}
