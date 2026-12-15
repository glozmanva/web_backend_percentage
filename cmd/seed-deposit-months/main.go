package main

import (
	"fmt"
	"log"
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

var descriptions = [...]string{
	"Январь открывает первый квартал календарного года. Начисления процентов по вкладам за январь отражаются в первой ежемесячной сводке года.",
	"Февраль — второй месяц первого квартала. Сведения о начисленных за февраль процентах сверяются с выписками по вкладам.",
	"Март завершает первый квартал. Начисления по вкладам за март учитываются при подведении итогов квартала.",
	"Апрель открывает второй квартал. Данные о начисленных за апрель процентах используются для подготовки сводки за начало квартала.",
	"Май — второй месяц второго квартала. Начисленные за май проценты сопоставляются с выплатами, отражёнными в выписках по вкладам.",
	"Июнь завершает второй квартал и первое полугодие. Данные о процентах по вкладам за июнь включаются в сводку за первое полугодие.",
	"Июль открывает третий квартал и второе полугодие. Сведения за июль формируют первую ежемесячную сводку по вкладам за второе полугодие.",
	"Август — второй месяц третьего квартала. Суммы начисленных процентов за август сверяются с данными по отдельным вкладам.",
	"Сентябрь завершает третий квартал. Сведения о начислениях за сентябрь используются при проверке итоговой квартальной сводки.",
	"Октябрь открывает четвёртый квартал. Начисления процентов по вкладам за октябрь включаются в первую ежемесячную сводку квартала.",
	"Ноябрь — второй месяц четвёртого квартала. Данные о начислениях и выплатах за ноябрь сверяются при подготовке годовой сводки по вкладам.",
	"Декабрь завершает четвёртый квартал и календарный год. Начисления процентов по вкладам за декабрь учитываются при подведении годовых итогов.",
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
			// Show the card ID next to the month name, with at least six digits.
			ids := make([]int, 0, len(cards))
			for _, card := range cards {
				ids = append(ids, card.ID)
			}
			numbered := tx.Model(&ds.DepositMonth{}).Where("id IN ?", ids).
				UpdateColumn("name", gorm.Expr("name || ' · ' || lpad(id::text, greatest(6, length(id::text)), '0')"))
			if numbered.Error != nil {
				return fmt.Errorf("number batch at offset %d: %w", offset, numbered.Error)
			}
			if numbered.RowsAffected != int64(len(cards)) {
				return fmt.Errorf("number batch at offset %d: updated %d of %d cards", offset, numbered.RowsAffected, len(cards))
			}
			inserted += len(cards)
		}
		return nil
	})
	return inserted, err
}

func makeCard(ownerID int, now time.Time) ds.DepositMonth {
	date := time.Unix(faker.UnixTime(), 0).UTC()
	month := date.Month()
	days := int16(time.Date(date.Year(), month+1, 0, 0, 0, 0, 0, time.UTC).Day())
	monthNumber := int16(month)
	description := descriptions[month-1]
	return ds.DepositMonth{
		Name:        monthNames[month-1],
		Description: &description,
		Status:      ds.DepositMonthStatusPublished,
		MonthNumber: &monthNumber,
		DaysCount:   &days,
		CreatedAt:   now,
		FormedAt:    &now,
		CreatorID:   ownerID,
	}
}
