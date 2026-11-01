package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"deposit_month/internal/app/ds"
	"deposit_month/internal/app/role"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrUnauthorized = errors.New("неверные учётные данные или недействительный токен")
	ErrUnavailable  = errors.New("хранилище авторизации недоступно")
)

type Users interface {
	GetUserByEmail(string) (*ds.User, error)
	GetUserByID(int) (*ds.User, error)
}

type Sessions interface {
	Create(context.Context, string, string, time.Duration) error
	Active(context.Context, string) (bool, error)
	Revoked(context.Context, string) (bool, error)
	Rotate(context.Context, string, string, string, string, time.Duration) (bool, error)
	Revoke(context.Context, string) (bool, error)
}

type Settings struct {
	Secret     string
	Issuer     string
	AccessTTL  time.Duration
	RefreshTTL time.Duration
}

type Claims struct {
	UserID    int       `json:"user_id"`
	Role      role.Role `json:"role"`
	SessionID string    `json:"sid"`
	TokenType string    `json:"token_type"`
	jwt.RegisteredClaims
}

type TokenPair struct {
	UserID           int       `json:"user_id"`
	Role             role.Role `json:"role"`
	IsModerator      bool      `json:"is_moderator"`
	AccessToken      string    `json:"access_token"`
	RefreshToken     string    `json:"refresh_token"`
	TokenType        string    `json:"token_type"`
	ExpiresIn        int64     `json:"expires_in"`
	RefreshExpiresIn int64     `json:"refresh_expires_in"`
}

type Service struct {
	users    Users
	sessions Sessions
	settings Settings
}

func New(users Users, sessions Sessions, settings Settings) (*Service, error) {
	if len(settings.Secret) < 32 || settings.Issuer == "" || settings.AccessTTL < time.Second || settings.RefreshTTL <= settings.AccessTTL {
		return nil, fmt.Errorf("JWT_SECRET must contain at least 32 bytes; issuer and TTLs must be valid (refresh > access >= 1s)")
	}
	if users == nil || sessions == nil {
		return nil, fmt.Errorf("auth repositories are required")
	}
	return &Service{users: users, sessions: sessions, settings: settings}, nil
}

func (s *Service) Login(ctx context.Context, email, password string) (TokenPair, error) {
	user, err := s.users.GetUserByEmail(email)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TokenPair{}, ErrUnauthorized
	}
	if err != nil {
		return TokenPair{}, ErrUnavailable
	}
	if !CheckPassword(user.Password, password) || !user.Role.Valid() {
		return TokenPair{}, ErrUnauthorized
	}
	pair, refreshID, sid, err := s.makePair(user)
	if err != nil {
		return TokenPair{}, err
	}
	if err := s.sessions.Create(ctx, sid, refreshID, s.settings.RefreshTTL); err != nil {
		return TokenPair{}, ErrUnavailable
	}
	return pair, nil
}

func (s *Service) parse(raw, tokenType string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
		return []byte(s.settings.Secret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer(s.settings.Issuer),
		jwt.WithAudience("deposit-month-api"), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || !token.Valid || claims.TokenType != tokenType || claims.UserID <= 0 || !claims.Role.Valid() ||
		claims.SessionID == "" || claims.ID == "" || claims.IssuedAt == nil || claims.Subject != strconv.Itoa(claims.UserID) {
		return nil, ErrUnauthorized
	}
	return claims, nil
}

func (s *Service) ValidateAccess(ctx context.Context, raw string) (*Claims, error) {
	claims, err := s.parse(raw, "access")
	if err != nil {
		return nil, err
	}
	revoked, err := s.sessions.Revoked(ctx, claims.SessionID)
	if err != nil {
		return nil, ErrUnavailable
	}
	if revoked {
		return nil, ErrUnauthorized
	}
	return claims, nil
}

func (s *Service) Refresh(ctx context.Context, raw string) (TokenPair, error) {
	claims, err := s.parse(raw, "refresh")
	if err != nil {
		return TokenPair{}, err
	}
	user, err := s.users.GetUserByID(claims.UserID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TokenPair{}, ErrUnauthorized
	}
	if err != nil {
		return TokenPair{}, ErrUnavailable
	}
	if !user.Role.Valid() {
		return TokenPair{}, ErrUnauthorized
	}
	pair, refreshID, sid, err := s.makePair(user)
	if err != nil {
		return TokenPair{}, err
	}
	ok, err := s.sessions.Rotate(ctx, claims.SessionID, claims.ID, sid, refreshID, s.settings.RefreshTTL)
	if err != nil {
		return TokenPair{}, ErrUnavailable
	}
	if !ok {
		return TokenPair{}, ErrUnauthorized
	}
	return pair, nil
}

func (s *Service) Logout(ctx context.Context, claims *Claims) error {
	ok, err := s.sessions.Revoke(ctx, claims.SessionID)
	if err != nil {
		return ErrUnavailable
	}
	if !ok {
		return ErrUnauthorized
	}
	return nil
}

func (s *Service) makePair(user *ds.User) (TokenPair, string, string, error) {
	now := time.Now()
	sid, refreshID := uuid.NewString(), uuid.NewString()
	sign := func(kind, id string, ttl time.Duration) (string, error) {
		return jwt.NewWithClaims(jwt.SigningMethodHS256, &Claims{
			UserID: user.ID, Role: user.Role, SessionID: sid, TokenType: kind,
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer: s.settings.Issuer, Subject: strconv.Itoa(user.ID), Audience: jwt.ClaimStrings{"deposit-month-api"},
				ExpiresAt: jwt.NewNumericDate(now.Add(ttl)), IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now), ID: id,
			},
		}).SignedString([]byte(s.settings.Secret))
	}
	access, err := sign("access", uuid.NewString(), s.settings.AccessTTL)
	if err != nil {
		return TokenPair{}, "", "", err
	}
	refresh, err := sign("refresh", refreshID, s.settings.RefreshTTL)
	return TokenPair{UserID: user.ID, Role: user.Role, IsModerator: user.Role == role.Manager || user.Role == role.Admin, AccessToken: access, RefreshToken: refresh, TokenType: "Bearer", ExpiresIn: int64(s.settings.AccessTTL.Seconds()), RefreshExpiresIn: int64(s.settings.RefreshTTL.Seconds())}, refreshID, sid, err
}
