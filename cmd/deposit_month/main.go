package main

import (
	"context"
	"os"
	"time"

	"deposit_month/internal/app/auth"
	"deposit_month/internal/app/config"
	"deposit_month/internal/app/dsn"
	"deposit_month/internal/app/handler"
	"deposit_month/internal/app/repository"
	"deposit_month/internal/app/session"
	"deposit_month/internal/pkg"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

//go:generate go run ../swaggergen

// @title Deposit Month API
// @version 1.0
// @description REST API расчётных месяцев. Публичное чтение и операции создателя по Bearer JWT. Выход отзывает JWT через blacklist Redis.
// @BasePath /api
// @schemes http https
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Введите Bearer <access_token>, полученный через POST /api/users/authentication. Refresh-токен передаётся только в JSON метода обновления.
func main() {
	router := gin.Default()

	conf, err := config.NewConfig()
	if err != nil {
		logrus.Fatalf("error loading config: %v", err)
	}

	postgresString := dsn.FromEnv()
	if postgresString == "" {
		logrus.Fatal(
			"database environment variables are not configured",
		)
	}

	rep, err := repository.New(
		&repository.RepositorySettings{
			PostgresDSN:     postgresString,
			MinioEndpoint:   os.Getenv("MINIO_ENDPOINT"),
			MinioAccessKey:  os.Getenv("MINIO_ACCESS_KEY"),
			MinioSecretKey:  os.Getenv("MINIO_SECRET_KEY"),
			MinioBucketName: os.Getenv("MINIO_BUCKET_NAME"),
		},
	)
	if err != nil {
		logrus.Fatalf(
			"error initializing repository: %v",
			err,
		)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	sessions, err := session.New(ctx, conf.Redis.Address, conf.Redis.Password, conf.Redis.DB)
	cancel()
	if err != nil {
		logrus.Fatalf("error initializing Redis: %v", err)
	}
	defer sessions.Close()
	authService, err := auth.New(rep, sessions, auth.Settings{
		Secret: conf.JWT.Secret, Issuer: conf.JWT.Issuer, AccessTTL: conf.JWT.AccessTTL, RefreshTTL: conf.JWT.RefreshTTL,
	})
	if err != nil {
		logrus.Fatalf("error initializing authentication: %v", err)
	}
	hand := handler.NewHandler(rep, authService)
	hand.Feed = sessions
	hand.FeedDB = os.Getenv("DB_NAME")

	application := pkg.NewApp(
		conf,
		router,
		hand,
	)

	application.RunApp()
}
