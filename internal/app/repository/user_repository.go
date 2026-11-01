package repository

import (
	"errors"
	"strings"

	"deposit_month/internal/app/auth"
	"deposit_month/internal/app/ds"
	"deposit_month/internal/app/role"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

var ErrEmailExists = errors.New(
	"пользователь с таким email уже существует",
)

func (r *Repository) CreateUser(
	user *ds.User,
) error {
	user.Email = strings.ToLower(strings.TrimSpace(user.Email))
	var count int64

	err := r.db.
		Model(&ds.User{}).
		Where(
			"email = ?",
			user.Email,
		).
		Count(&count).Error

	if err != nil {
		return err
	}

	if count > 0 {
		return ErrEmailExists
	}

	hash, err := auth.HashPassword(user.Password)
	if err != nil {
		return err
	}
	user.Password = hash
	user.Role = role.Buyer
	err = r.db.Create(user).Error
	var pgError *pgconn.PgError
	if errors.Is(err, gorm.ErrDuplicatedKey) || (errors.As(err, &pgError) && pgError.Code == "23505") {
		return ErrEmailExists
	}
	return err
}

func (r *Repository) GetUserByEmail(email string) (*ds.User, error) {
	var user ds.User
	err := r.db.Where("email = ?", strings.ToLower(strings.TrimSpace(email))).First(&user).Error
	return &user, err
}

func (r *Repository) GetUserByID(id int) (*ds.User, error) {
	var user ds.User
	err := r.db.First(&user, id).Error
	return &user, err
}
