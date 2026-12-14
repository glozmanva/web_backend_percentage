package dto

import "time"

type ErrorResponse struct {
	Error string `json:"error" validate:"required" example:"черновик не найден"`
}

type DeauthenticationResponse struct {
	Message string `json:"message" validate:"required" example:"выход выполнен"`
}

type DepositMonthResponse struct {
	ID          int        `json:"id" validate:"required" example:"1"`
	Name        string     `json:"name" validate:"required" example:"Январь"`
	Description *string    `json:"description" validate:"required" example:"Расчёт за январь" extensions:"x-nullable"`
	Status      string     `json:"status" validate:"required" enums:"draft,published,deleted" example:"published"`
	ImageURL    *string    `json:"image_url" validate:"required" example:"http://localhost:9000/deposit-months/deposit_month_1_image.jpg" extensions:"x-nullable"`
	VideoURL    *string    `json:"video_url" validate:"required" example:"http://localhost:9000/deposit-months/deposit_month_1_video.mp4" extensions:"x-nullable"`
	MonthNumber *int16     `json:"month_number" validate:"required" example:"1" extensions:"x-nullable"`
	DaysCount   *int16     `json:"days_count" validate:"required" example:"31" extensions:"x-nullable"`
	CreatedAt   time.Time  `json:"created_at" validate:"required" format:"date-time" example:"2026-10-20T10:00:00Z"`
	FormedAt    *time.Time `json:"formed_at" validate:"required" format:"date-time" example:"2026-10-20T10:01:00Z" extensions:"x-nullable"`
}

type DepositMonthWithLikesResponse struct {
	DepositMonthResponse
	LikesCount int64 `json:"likes_count" validate:"required" example:"2"`
	IsLiked    int   `json:"is_liked" validate:"required" enums:"0,1" example:"1"`
	IsCreator  int   `json:"is_creator" validate:"required" enums:"0,1" example:"1"`
}

type DepositMonthPageResponse struct {
	Data  []DepositMonthWithLikesResponse `json:"data" validate:"required"`
	Total int64                           `json:"total" validate:"required" example:"2638"`
	Page  int                             `json:"page" validate:"required" example:"1"`
	Limit int                             `json:"limit" validate:"required" example:"10"`
}

type PublishDepositMonthRequest struct {
	Name        string `json:"name" binding:"required" example:"Январь"`
	Description string `json:"description" binding:"required" example:"Расчёт за январь"`
	MonthNumber int16  `json:"month_number" binding:"required" minimum:"1" maximum:"12" example:"1"`
	DaysCount   int16  `json:"days_count" binding:"required" minimum:"28" maximum:"31" example:"31"`
}

type LikeRequest struct {
	Liked *int `json:"liked" binding:"required" enums:"0,1" example:"1"`
}

type LikeResponse struct {
	ID        int   `json:"id" validate:"required" example:"1"`
	Liked     int   `json:"liked" validate:"required" enums:"0,1" example:"1"`
	LikeCount int64 `json:"likeCount" validate:"required" example:"2"`
}

type DeleteDepositMonthResponse struct {
	ID     int    `json:"id" validate:"required" example:"1"`
	Status string `json:"status" validate:"required" enums:"deleted" example:"deleted"`
}

type RegisterUserRequest struct {
	FullName  string `json:"full_name" binding:"required,max=255" example:"Иван Иванов"`
	BirthDate string `json:"birth_date" binding:"required" format:"date" example:"2000-01-15"`
	Email     string `json:"email" binding:"required,email,max=255" example:"ivan@example.com"`
	Password  string `json:"password" binding:"required" minLength:"8" maxLength:"72" example:"example-password"`
}

type UserResponse struct {
	ID        int    `json:"id" validate:"required" example:"1"`
	FullName  string `json:"full_name" validate:"required" example:"Иван Иванов"`
	BirthDate string `json:"birth_date" validate:"required" format:"date" example:"2000-01-15"`
	Email     string `json:"email" validate:"required" example:"ivan@example.com"`
	Role      string `json:"role" validate:"required" enums:"buyer,manager,admin" example:"buyer"`
}

type LoginRequest struct {
	Email    string `json:"email" binding:"required,email,max=255" example:"ivan@example.com"`
	Password string `json:"password" binding:"required" maxLength:"72" example:"example-password"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

type TokenResponse struct {
	UserID           int    `json:"user_id" validate:"required" example:"1"`
	Role             string `json:"role" validate:"required" enums:"buyer,manager,admin" example:"buyer"`
	IsModerator      bool   `json:"is_moderator" validate:"required" example:"false"`
	AccessToken      string `json:"access_token" validate:"required"`
	RefreshToken     string `json:"refresh_token" validate:"required"`
	TokenType        string `json:"token_type" validate:"required" example:"Bearer"`
	ExpiresIn        int64  `json:"expires_in" validate:"required" example:"900"`
	RefreshExpiresIn int64  `json:"refresh_expires_in" validate:"required" example:"604800"`
}
