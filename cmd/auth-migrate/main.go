package main

import (
	"deposit_month/internal/app/dsn"
	"deposit_month/internal/app/migration"
	"github.com/joho/godotenv"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"log"
)

func main() {
	_ = godotenv.Load()
	if dsn.FromEnv() == "" {
		log.Fatal("database environment variables are not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn.FromEnv()), &gorm.Config{})
	if err != nil {
		log.Fatal("cannot connect to PostgreSQL")
	}
	if err := migration.Auth(db); err != nil {
		log.Fatal(err)
	}
	log.Print("authentication migration completed (IDs preserved, passwords hashed, default role buyer)")
}
