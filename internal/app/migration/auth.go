package migration

import (
	"fmt"
	"strings"

	"deposit_month/internal/app/auth"
	"deposit_month/internal/app/ds"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func Auth(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(428041)").Error; err != nil {
			return err
		}
		if !tx.Migrator().HasTable(&ds.User{}) {
			if err := tx.AutoMigrate(&ds.User{}); err != nil {
				return err
			}
		}

		if err := tx.Exec(`ALTER TABLE users ADD COLUMN IF NOT EXISTS role VARCHAR(20) NOT NULL DEFAULT 'buyer'`).Error; err != nil {
			return err
		}
		if err := tx.Exec("LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE").Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE users SET role='buyer' WHERE role IS NULL`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`ALTER TABLE users ALTER COLUMN role SET DEFAULT 'buyer', ALTER COLUMN role SET NOT NULL`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='users_role_check' AND conrelid='users'::regclass) THEN ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('buyer','manager','admin')); END IF; END $$`).Error; err != nil {
			return err
		}
		var duplicates int64
		if err := tx.Raw(`SELECT COUNT(*) FROM (SELECT lower(trim(email)) FROM users GROUP BY lower(trim(email)) HAVING COUNT(*) > 1) AS duplicate_emails`).Scan(&duplicates).Error; err != nil {
			return err
		}
		if duplicates > 0 {
			return fmt.Errorf("duplicate emails after normalization; resolve duplicates before migration")
		}
		if err := tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_normalized ON users(lower(trim(email)))`).Error; err != nil {
			return err
		}
		var users []ds.User
		if err := tx.Find(&users).Error; err != nil {
			return err
		}
		for _, user := range users {
			if !user.Role.Valid() {
				return fmt.Errorf("invalid role for user id=%d", user.ID)
			}
			updates := map[string]any{"email": strings.ToLower(strings.TrimSpace(user.Email))}
			if _, err := bcrypt.Cost([]byte(user.Password)); err != nil {
				if strings.HasPrefix(user.Password, "$2") {
					return fmt.Errorf("invalid bcrypt hash for user id=%d", user.ID)
				}
				password := user.Password

				if password == "" || password == "not_set" {
					password = uuid.NewString()
				}
				hash, err := auth.HashPassword(password)
				if err != nil {
					return fmt.Errorf("password migration failed for user id=%d: %w", user.ID, err)
				}
				updates["password"] = hash
			}
			if err := tx.Model(&ds.User{}).Where("id = ?", user.ID).Updates(updates).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
