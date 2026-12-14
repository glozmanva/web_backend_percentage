package handler

import (
	_ "deposit_month/docs"
	"deposit_month/internal/app/auth"
	"deposit_month/internal/app/repository"
	"deposit_month/internal/app/role"
	"deposit_month/internal/app/session"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

type Handler struct {
	Repository *repository.Repository
	Auth       *auth.Service
	Feed       *session.Redis
	FeedDB     string
}

func NewHandler(
	r *repository.Repository,
	authService *auth.Service,
) *Handler {
	return &Handler{
		Repository: r,
		Auth:       authService,
	}
}

func (h *Handler) RegisterHandler(
	router *gin.Engine,
) {
	router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	router.GET(
		"/deposit_month",
		h.GetDepositMonth,
	)

	router.GET(
		"/deposit_month/draft",
		h.GetDraftDepositMonth,
	)

	router.GET(
		"/deposit_month/list",
		h.GetDepositMonths,
	)

	router.POST(
		"/deposit_month/draft",
		h.CreateDraftDepositMonth,
	)

	router.POST(
		"/deposit_month/publish",
		h.PublishDepositMonth,
	)

	router.POST(
		"/deposit_month/delete",
		h.DeleteDepositMonth,
	)

	api := router.Group("/api")

	depositMonths := api.Group("/deposit-months")

	depositMonths.GET(
		"",
		h.OptionalAuth,
		h.GetDepositMonthsAPI,
	)

	depositMonths.GET(
		"/feed",
		h.OptionalAuth,
		h.GetDepositMonthFeedAPI,
	)

	depositMonths.GET(
		"/draft",
		h.RequireRoles(role.Buyer, role.Manager, role.Admin),
		h.GetDraftDepositMonthAPI,
	)

	depositMonths.POST(
		"",
		h.RequireRoles(role.Buyer, role.Manager, role.Admin),
		h.CreateDepositMonthAPI,
	)

	depositMonths.PUT(
		"/draft",
		h.RequireRoles(role.Buyer, role.Manager, role.Admin),
		h.PublishDepositMonthAPI,
	)

	depositMonths.DELETE(
		"/:id",
		h.RequireRoles(role.Buyer, role.Manager, role.Admin),
		h.DeleteDepositMonthAPI,
	)

	depositMonths.POST(
		"/:id/like",
		h.RequireRoles(role.Buyer, role.Manager, role.Admin),
		h.SetDepositMonthLikeAPI,
	)

	users := api.Group("/users")

	users.POST(
		"",
		h.RegisterUserAPI,
	)

	users.POST(
		"/authentication",
		h.AuthenticateUserAPI,
	)

	users.POST(
		"/deauthentication",
		h.RequireRoles(role.Buyer, role.Manager, role.Admin),
		h.DeauthenticateUserAPI,
	)
	users.POST("/refresh", h.RefreshUserAPI)
}

func (h *Handler) RegisterStatic(
	router *gin.Engine,
) {
	router.LoadHTMLGlob(
		"templates/*.html",
	)

	router.Static(
		"/static",
		"./resources",
	)
}
