package config

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/viper"
)

type Config struct {
	ServiceHost string
	ServicePort int
	JWT         JWTConfig
	Redis       RedisConfig
}

type JWTConfig struct {
	Secret     string
	Issuer     string
	AccessTTL  time.Duration
	RefreshTTL time.Duration
}

type RedisConfig struct {
	Address  string
	Password string
	DB       int
}

func NewConfig() (*Config, error) {
	viper := viper.New()
	configName := "config"

	_ = godotenv.Load()

	if os.Getenv("CONFIG_NAME") != "" {
		configName = os.Getenv("CONFIG_NAME")
	}

	viper.SetConfigName(configName)
	viper.SetConfigType("toml")
	viper.AddConfigPath("config")
	viper.AddConfigPath(".")
	viper.SetDefault("JWT.Issuer", "deposit-month")
	viper.SetDefault("JWT.AccessTTL", "15m")
	viper.SetDefault("JWT.RefreshTTL", "168h")
	viper.SetDefault("Redis.Address", "localhost:6379")

	err := viper.ReadInConfig()
	if err != nil {
		return nil, err
	}
	cfg := &Config{}
	if err := viper.Unmarshal(cfg); err != nil {
		return nil, err
	}
	if value := os.Getenv("SERVICE_PORT"); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("SERVICE_PORT must be a port number between 1 and 65535")
		}
		cfg.ServicePort = port
	}
	if value := os.Getenv("JWT_SECRET"); value != "" {
		cfg.JWT.Secret = value
	}
	if value := os.Getenv("JWT_ISSUER"); value != "" {
		cfg.JWT.Issuer = value
	}
	for name, target := range map[string]*time.Duration{"JWT_ACCESS_TTL": &cfg.JWT.AccessTTL, "JWT_REFRESH_TTL": &cfg.JWT.RefreshTTL} {
		if value := os.Getenv(name); value != "" {
			parsed, err := time.ParseDuration(value)
			if err != nil {
				return nil, fmt.Errorf("%s must be a duration: %w", name, err)
			}
			*target = parsed
		}
	}
	if len(cfg.JWT.Secret) < 32 || cfg.JWT.AccessTTL < time.Second || cfg.JWT.RefreshTTL <= cfg.JWT.AccessTTL {
		return nil, fmt.Errorf("set JWT_SECRET (at least 32 bytes) and valid JWT TTLs (refresh > access >= 1s)")
	}
	if value := os.Getenv("REDIS_ADDR"); value != "" {
		cfg.Redis.Address = value
	}
	if value, ok := os.LookupEnv("REDIS_PASSWORD"); ok {
		cfg.Redis.Password = value
	}
	if value := os.Getenv("REDIS_DB"); value != "" {
		cfg.Redis.DB, err = strconv.Atoi(value)
		if err != nil || cfg.Redis.DB < 0 {
			return nil, fmt.Errorf("REDIS_DB must be a non-negative integer")
		}
	}

	log.Info("config parsed")

	return cfg, nil
}
