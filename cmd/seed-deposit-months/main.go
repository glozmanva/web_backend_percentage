package main

import (
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"time"

	"deposit_month/internal/app/ds"
	"deposit_month/internal/app/dsn"
	"deposit_month/internal/app/role"

	"github.com/go-faker/faker/v4"
	"github.com/joho/godotenv"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	targetCards = 120_000
	batchSize   = 1_000
	seedEmail   = "lab8-indexes-seed@example.invalid"
	database    = "deposit_month_indexes_db"
)

var monthNames = [...]string{
	"Январь", "Февраль", "Март", "Апрель", "Май", "Июнь",
	"Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь",
}

func main() {
	_ = godotenv.Load()
	if os.Getenv("DB_NAME") != database {
		log.Fatalf("set DB_NAME=%s before seeding", database)
	}
	connection := dsn.FromEnv()
	if connection == "" {
		log.Fatal("DB_HOST is required")
	}

	db, err := gorm.Open(postgres.Open(connection), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		log.Fatalf("connect to PostgreSQL: %v", err)
	}

	inserted, err := seedCards(db)
	if err != nil {
		log.Fatalf("seed deposit months: %v", err)
	}
	fmt.Printf("Added %d published test cards (target: %d).\n", inserted, targetCards)
}

func seedCards(db *gorm.DB) (int, error) {
	var inserted int
	err := db.Transaction(func(tx *gorm.DB) error {
		// Serialize runs of this seed command in the same database.
		if err := tx.Exec("SELECT pg_advisory_xact_lock(584144193)").Error; err != nil {
			return fmt.Errorf("lock deposit month seed: %w", err)
		}

		var owner ds.User
		if err := tx.Where("email = ?", seedEmail).Attrs(ds.User{
			Email:     seedEmail,
			FullName:  "Тестовый автор карточек ЛР8",
			BirthDate: time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
			Password:  "not_set",
			Role:      role.Buyer,
		}).FirstOrCreate(&owner).Error; err != nil {
			return fmt.Errorf("find or create seed owner: %w", err)
		}

		var existing int64
		if err := tx.Model(&ds.DepositMonth{}).
			Where("creator_id = ? AND status = ?", owner.ID, ds.DepositMonthStatusPublished).
			Count(&existing).Error; err != nil {
			return fmt.Errorf("count published test cards: %w", err)
		}
		if existing >= targetCards {
			return nil
		}

		now := time.Now().UTC()
		remaining := targetCards - int(existing)
		cards := make([]ds.DepositMonth, 0, batchSize)
		for offset := 0; offset < remaining; offset += batchSize {
			cards = cards[:0]
			for range min(batchSize, remaining-offset) {
				cards = append(cards, makeCard(owner.ID, now))
			}
			if err := tx.Create(&cards).Error; err != nil {
				return fmt.Errorf("insert batch at offset %d: %w", offset, err)
			}
			inserted += len(cards)
		}
		return nil
	})
	return inserted, err
}

func makeCard(ownerID int, now time.Time) ds.DepositMonth {
	const firstYear = 2000
	// Pick a month from completed calendar years, including leap years.
	year := firstYear + rand.IntN(now.Year()-firstYear)
	month := time.Month(1 + rand.IntN(12))
	days := int16(time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day())
	monthNumber := int16(month)
	description := fmt.Sprintf(
		"Тестовая карточка расчётного месяца. Календарных дней: %d. Код карточки: %s.",
		days, faker.UUIDDigit(),
	)
	return ds.DepositMonth{
		Name:        fmt.Sprintf("%s %d", monthNames[month-1], year),
		Description: &description,
		Status:      ds.DepositMonthStatusPublished,
		MonthNumber: &monthNumber,
		DaysCount:   &days,
		CreatedAt:   now,
		FormedAt:    &now,
		CreatorID:   ownerID,
	}
}
