package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAuthConfiguration(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("ServiceHost = \"127.0.0.1\"\nServicePort = 8080\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_NAME", "config")
	t.Setenv("JWT_SECRET", "test-configuration-secret-at-least-32-bytes")
	t.Setenv("JWT_ISSUER", "test-issuer")
	t.Setenv("JWT_ACCESS_TTL", "2m")
	t.Setenv("JWT_REFRESH_TTL", "24h")
	t.Setenv("REDIS_ADDR", "127.0.0.1:16379")
	t.Setenv("REDIS_PASSWORD", "test-password")
	t.Setenv("REDIS_DB", "2")
	cfg, err := NewConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.JWT.AccessTTL != 2*time.Minute || cfg.JWT.RefreshTTL != 24*time.Hour || cfg.Redis.DB != 2 || cfg.Redis.Address != "127.0.0.1:16379" {
		t.Fatalf("config not loaded correctly: issuer=%s access=%s refresh=%s redis=%s db=%d", cfg.JWT.Issuer, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL, cfg.Redis.Address, cfg.Redis.DB)
	}
	t.Setenv("JWT_SECRET", "short")
	if _, err := NewConfig(); err == nil {
		t.Fatal("short JWT secret accepted")
	}
	t.Setenv("JWT_SECRET", "test-configuration-secret-at-least-32-bytes")
	t.Setenv("JWT_REFRESH_TTL", "1s")
	if _, err := NewConfig(); err == nil {
		t.Fatal("invalid token lifetimes accepted")
	}
}
