package main

import (
	"deposit_month/internal/app/auth"
	"deposit_month/internal/app/ds"
	"deposit_month/internal/app/dsn"
	"deposit_month/internal/app/role"
	"flag"
	"github.com/joho/godotenv"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"log"
	"os"
	"strings"
)

func main() {
	email := flag.String("email", "", "existing user email")
	assignedRole := flag.String("role", "", "buyer, manager or admin")
	passwordEnv := flag.String("password-env", "", "optional environment variable containing a new password")
	flag.Parse()
	if *email == "" || !role.Role(*assignedRole).Valid() {
		log.Fatal("usage: go run ./cmd/user-role -email user@example.com -role manager [-password-env NEW_USER_PASSWORD]")
	}
	_ = godotenv.Load()
	if dsn.FromEnv() == "" {
		log.Fatal("database environment variables are not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn.FromEnv()), &gorm.Config{})
	if err != nil {
		log.Fatal("cannot connect to PostgreSQL")
	}
	updates := map[string]any{"role": *assignedRole}
	if *passwordEnv != "" {
		password := os.Getenv(*passwordEnv)
		if len(password) < 8 || len(password) > 72 {
			log.Fatal("new password must contain 8 to 72 bytes")
		}
		hash, err := auth.HashPassword(password)
		if err != nil {
			log.Fatal("cannot hash password")
		}
		updates["password"] = hash
	}
	result := db.Model(&ds.User{}).Where("email = ?", strings.ToLower(strings.TrimSpace(*email))).Updates(updates)
	if result.Error != nil {
		log.Fatal("cannot update user")
	}
	if result.RowsAffected != 1 {
		log.Fatal("user not found")
	}
	log.Print("user updated; sign in again to obtain a token with the new role")
}
