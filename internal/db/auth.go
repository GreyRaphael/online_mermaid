package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	SettingAdminPasswordHash       = "admin_password_hash"
	SettingAdminMustChangePassword = "admin_must_change_password"
)

// AdminAuthState holds the persisted administrator password hash and whether
// the user must change it before accessing business APIs.
type AdminAuthState struct {
	PasswordHash       []byte
	MustChangePassword bool
	Seeded             bool
}

// EnsureAdminAuth loads the persisted administrator password state from
// app_settings, or seeds defaultPassword with must_change_password=1 on first run.
func (db *DB) EnsureAdminAuth(ctx context.Context, defaultPassword string) (AdminAuthState, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return AdminAuthState{}, fmt.Errorf("begin admin auth tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var storedHash string
	err = tx.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, SettingAdminPasswordHash).Scan(&storedHash)
	if err == nil && storedHash != "" {
		if _, costErr := bcrypt.Cost([]byte(storedHash)); costErr != nil {
			return AdminAuthState{}, fmt.Errorf("invalid persisted admin password hash: %w", costErr)
		}
		var mustChangeRaw string
		mcErr := tx.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, SettingAdminMustChangePassword).Scan(&mustChangeRaw)
		if mcErr != nil && !errors.Is(mcErr, sql.ErrNoRows) {
			return AdminAuthState{}, fmt.Errorf("read admin must_change_password setting: %w", mcErr)
		}
		mustChange := mustChangeRaw == "1" || mustChangeRaw == "true"
		return AdminAuthState{
			PasswordHash:       []byte(storedHash),
			MustChangePassword: mustChange,
			Seeded:             false,
		}, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return AdminAuthState{}, fmt.Errorf("read admin password hash setting: %w", err)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(defaultPassword), bcrypt.DefaultCost)
	if err != nil {
		return AdminAuthState{}, fmt.Errorf("hash default admin password: %w", err)
	}
	if err := upsertAdminAuthTx(ctx, tx, hash, true); err != nil {
		return AdminAuthState{}, err
	}
	if err := tx.Commit(); err != nil {
		return AdminAuthState{}, fmt.Errorf("commit seeded admin auth: %w", err)
	}

	return AdminAuthState{
		PasswordHash:       hash,
		MustChangePassword: true,
		Seeded:             true,
	}, nil
}

// SaveAdminPassword atomically persists the administrator bcrypt password hash
// and must_change_password flag in app_settings.
func (db *DB) SaveAdminPassword(ctx context.Context, passwordHash []byte, mustChange bool) error {
	if _, err := bcrypt.Cost(passwordHash); err != nil {
		return fmt.Errorf("invalid bcrypt password hash: %w", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save admin password tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := upsertAdminAuthTx(ctx, tx, passwordHash, mustChange); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit admin password: %w", err)
	}
	return nil
}

func upsertAdminAuthTx(ctx context.Context, tx *sql.Tx, passwordHash []byte, mustChange bool) error {
	now := time.Now().UTC()
	mustChangeVal := "0"
	if mustChange {
		mustChangeVal = "1"
	}

	stmt := `
		INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
	`
	if _, err := tx.ExecContext(ctx, stmt, SettingAdminPasswordHash, string(passwordHash), now); err != nil {
		return fmt.Errorf("save admin password hash setting: %w", err)
	}
	if _, err := tx.ExecContext(ctx, stmt, SettingAdminMustChangePassword, mustChangeVal, now); err != nil {
		return fmt.Errorf("save admin must_change_password setting: %w", err)
	}
	return nil
}
