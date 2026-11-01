package handler

import (
	"errors"
	"net/http"
	"strings"

	"deposit_month/internal/app/auth"
	"deposit_month/internal/app/role"
	"github.com/gin-gonic/gin"
)

const claimsKey = "jwt_claims"

func authError(ctx *gin.Context, err error) {
	status := http.StatusUnauthorized
	if errors.Is(err, auth.ErrUnavailable) {
		status = http.StatusServiceUnavailable
	}
	if status == http.StatusUnauthorized {
		ctx.Header("WWW-Authenticate", "Bearer")
	}
	ctx.AbortWithStatusJSON(status, gin.H{"error": err.Error()})
}

func claimsFrom(ctx *gin.Context) *auth.Claims {
	claims, _ := ctx.Get(claimsKey)
	result, _ := claims.(*auth.Claims)
	return result
}

func currentAPIUserID(ctx *gin.Context) int {
	if claims := claimsFrom(ctx); claims != nil {
		return claims.UserID
	}
	return 0
}

func (h *Handler) authenticate(ctx *gin.Context) bool {
	parts := strings.Fields(ctx.GetHeader("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		authError(ctx, auth.ErrUnauthorized)
		return false
	}
	if h.Auth == nil {
		authError(ctx, auth.ErrUnavailable)
		return false
	}
	claims, err := h.Auth.ValidateAccess(ctx.Request.Context(), parts[1])
	if err != nil {
		authError(ctx, err)
		return false
	}
	ctx.Set(claimsKey, claims)
	return true
}

func (h *Handler) OptionalAuth(ctx *gin.Context) {
	parts := strings.Fields(ctx.GetHeader("Authorization"))
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") && h.Auth != nil {
		if claims, err := h.Auth.ValidateAccess(ctx.Request.Context(), parts[1]); err == nil {
			ctx.Set(claimsKey, claims)
		}
	}
	ctx.Next()
}

func (h *Handler) RequireRoles(allowed ...role.Role) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if !h.authenticate(ctx) {
			return
		}
		claims := claimsFrom(ctx)
		for _, item := range allowed {
			if claims.Role == item {
				ctx.Next()
				return
			}
		}
		ctx.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "недостаточно прав"})
	}
}
