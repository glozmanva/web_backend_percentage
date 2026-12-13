package handler

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"deposit_month/internal/app/auth"
	"deposit_month/internal/app/ds"
	"deposit_month/internal/app/dto"
	"deposit_month/internal/app/repository"

	"github.com/gin-gonic/gin"
)

// @Summary Зарегистрировать пользователя
// @ID registerUser
// @Description Создаёт пользователя с ролью buyer и bcrypt-хешем пароля. После входа доступны операции создателя. Поле role клиента игнорируется. birth_date имеет формат YYYY-MM-DD; пароль не включается в ответ.
// @Tags users
// @Accept json
// @Produce json
// @Param request body dto.RegisterUserRequest true "Данные пользователя"
// @Success 201 {object} dto.UserResponse
// @Failure 400 {object} dto.ErrorResponse "Некорректный JSON, отсутствующие поля или неверный формат даты"
// @Failure 409 {object} dto.ErrorResponse "Email уже зарегистрирован"
// @Failure 500 {object} dto.ErrorResponse "Ошибка репозитория"
// @Router /users [post]
func (h *Handler) RegisterUserAPI(
	ctx *gin.Context,
) {
	var request dto.RegisterUserRequest

	if err := ctx.ShouldBindJSON(&request); err != nil {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "некорректное тело запроса",
			},
		)
		return
	}
	request.FullName = strings.TrimSpace(request.FullName)
	request.Email = strings.ToLower(strings.TrimSpace(request.Email))
	if request.FullName == "" || len(request.Password) < 8 || len(request.Password) > 72 {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "имя обязательно; пароль должен содержать от 8 до 72 байт"})
		return
	}

	birthDate, err := time.Parse(
		"2006-01-02",
		request.BirthDate,
	)

	if err != nil {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "birth_date должен иметь формат YYYY-MM-DD",
			},
		)
		return
	}

	user := ds.User{
		FullName:  request.FullName,
		BirthDate: birthDate,
		Email:     request.Email,
		Password:  request.Password,
	}

	err = h.Repository.CreateUser(&user)

	if errors.Is(
		err,
		repository.ErrEmailExists,
	) {
		ctx.JSON(
			http.StatusConflict,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{"error": err.Error()},
		)
		return
	}

	ctx.JSON(
		http.StatusCreated,
		gin.H{
			"id":         user.ID,
			"full_name":  user.FullName,
			"birth_date": request.BirthDate,
			"email":      user.Email,
			"role":       user.Role,
		},
	)
}

// @Summary Вход по email и паролю
// @ID authenticateUser
// @Description Проверяет bcrypt-хеш и выдаёт JWT access/refresh, user_id, role и is_moderator для интерфейса. Сроки указаны в секундах. Redis хранит идентификатор refresh для одноразовой ротации; access проверяется по подписи, сроку и blacklist.
// @Tags users
// @Accept json
// @Produce json
// @Param request body dto.LoginRequest true "Учётные данные"
// @Success 200 {object} dto.TokenResponse
// @Failure 400 {object} dto.ErrorResponse "Некорректный JSON или отсутствующие поля"
// @Failure 401 {object} dto.ErrorResponse "Неверный email или пароль"
// @Failure 503 {object} dto.ErrorResponse "PostgreSQL или Redis недоступны"
// @Router /users/authentication [post]
func (h *Handler) AuthenticateUserAPI(
	ctx *gin.Context,
) {
	var request dto.LoginRequest
	if err := ctx.ShouldBindJSON(&request); err != nil || len(request.Password) > 72 {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "некорректные данные входа"})
		return
	}
	if h.Auth == nil {
		authError(ctx, auth.ErrUnavailable)
		return
	}
	pair, err := h.Auth.Login(ctx.Request.Context(), strings.ToLower(strings.TrimSpace(request.Email)), request.Password)
	if err != nil {
		authError(ctx, err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, pair)
}

// @Summary Выход из текущей сессии
// @ID deauthenticateUser
// @Description Отзывает всю сессию JWT в Redis: её access и refresh больше не принимаются. Другие сессии пользователя остаются активны. Тело запроса не требуется.
// @Tags users
// @Produce json
// @Success 200 {object} dto.DeauthenticationResponse
// @Failure 401 {object} dto.ErrorResponse "Токен отсутствует, истёк или отозван"
// @Failure 503 {object} dto.ErrorResponse "Redis недоступен"
// @Security BearerAuth
// @Router /users/deauthentication [post]
func (h *Handler) DeauthenticateUserAPI(
	ctx *gin.Context,
) {
	claims := claimsFrom(ctx)
	if h.Auth == nil || claims == nil {
		authError(ctx, auth.ErrUnauthorized)
		return
	}
	if err := h.Auth.Logout(ctx.Request.Context(), claims); err != nil {
		authError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, dto.DeauthenticationResponse{Message: "выход выполнен"})
}

// @Summary Обновить пару JWT
// @ID refreshUserTokens
// @Description Одноразовая ротация: refresh передаётся в JSON. Старая пара access/refresh сразу отзывается. Повторное использование старого refresh отклоняется. Текущая роль повторно читается из PostgreSQL.
// @Tags users
// @Accept json
// @Produce json
// @Param request body dto.RefreshRequest true "Refresh-токен"
// @Success 200 {object} dto.TokenResponse
// @Failure 400 {object} dto.ErrorResponse "Некорректный JSON"
// @Failure 401 {object} dto.ErrorResponse "Refresh-токен истёк, отозван или уже использован"
// @Failure 503 {object} dto.ErrorResponse "PostgreSQL или Redis недоступны"
// @Router /users/refresh [post]
func (h *Handler) RefreshUserAPI(ctx *gin.Context) {
	var request dto.RefreshRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "refresh_token обязателен"})
		return
	}
	if h.Auth == nil {
		authError(ctx, auth.ErrUnavailable)
		return
	}
	pair, err := h.Auth.Refresh(ctx.Request.Context(), request.RefreshToken)
	if err != nil {
		authError(ctx, err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, pair)
}
