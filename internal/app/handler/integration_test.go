package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"deposit_month/internal/app/auth"
	"deposit_month/internal/app/ds"
	"deposit_month/internal/app/migration"
	"deposit_month/internal/app/repository"
	"deposit_month/internal/app/role"
	"deposit_month/internal/app/session"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestLab4Integration(t *testing.T) {
	if os.Getenv("LAB4_INTEGRATION") != "1" {
		t.Skip("start disposable services and set LAB4_INTEGRATION=1; see README")
	}
	ctx := context.Background()
	dsn := "host=127.0.0.1 port=15432 user=lab4_test password=lab4_test dbname=lab4_test sslmode=disable"
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	if err := db.Exec(`CREATE TABLE users (id SERIAL PRIMARY KEY, full_name VARCHAR(255) NOT NULL, birth_date DATE NOT NULL, email VARCHAR(255) NOT NULL, password VARCHAR(255) NOT NULL); CREATE UNIQUE INDEX idx_users_email ON users(email)`).Error; err != nil {
		t.Fatal("use a fresh disposable database:", err)
	}
	if err := db.Exec(`INSERT INTO users(full_name,birth_date,email,password) VALUES ('Legacy User','2000-01-01','legacy@example.com','legacy-password')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := migration.Auth(db); err != nil {
		t.Fatal(err)
	}
	var legacy ds.User
	if err := db.First(&legacy, 1).Error; err != nil {
		t.Fatal(err)
	}
	if legacy.ID != 1 || legacy.Role != role.Buyer || !auth.CheckPassword(legacy.Password, "legacy-password") {
		t.Fatal("legacy identity or password not preserved")
	}
	beforeHash := legacy.Password
	if err := migration.Auth(db); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&legacy, 1).Error; err != nil || legacy.Password != beforeHash {
		t.Fatal("migration is not idempotent", err)
	}
	if err := db.AutoMigrate(&ds.DepositMonth{}, &ds.DepositMonthLike{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE UNIQUE INDEX one_draft_per_user ON deposit_months(creator_id) WHERE status='draft'`).Error; err != nil {
		t.Fatal(err)
	}
	rep, err := repository.New(&repository.RepositorySettings{PostgresDSN: dsn, MinioEndpoint: "127.0.0.1:19000", MinioAccessKey: "lab4_test", MinioSecretKey: "lab4_test_password", MinioBucketName: "lab4-test"})
	if err != nil {
		t.Fatal(err)
	}
	store, err := session.New(ctx, "127.0.0.1:16379", "lab4_test_password", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	secret := "integration-only-secret-at-least-32-bytes"
	settings := auth.Settings{Secret: secret, Issuer: "lab4-integration", AccessTTL: time.Minute, RefreshTTL: time.Hour}
	service, err := auth.New(rep, store, settings)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(rep, service)
	router := gin.New()
	router.Use(gin.Recovery())
	h.RegisterHandler(router)
	server := httptest.NewServer(router)
	defer server.Close()
	checks := 0
	request := func(method, path, token, contentType string, body io.Reader, status int) map[string]any {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", "session_id=invalid-session")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != status {
			t.Fatalf("%s %s: want %d got %d: %s", method, path, status, response.StatusCode, data)
		}
		checks++
		if len(data) > 0 && data[0] == '{' {
			var result map[string]any
			if err := json.Unmarshal(data, &result); err != nil {
				t.Fatal(err)
			}
			return result
		}
		return nil
	}
	jsonRequest := func(method, path, token string, body any, status int) map[string]any {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return request(method, path, token, "application/json", bytes.NewReader(data), status)
	}
	getPublishedMonths := func(token, query string) []map[string]any {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, server.URL+"/api/deposit-months"+query, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("list request returned %d", response.StatusCode)
		}
		var page struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
			t.Fatal(err)
		}
		if page.Data == nil {
			t.Fatal("list must be a JSON array, including when empty")
		}
		checks++
		return page.Data
	}
	login := func(email string) map[string]any {
		t.Helper()
		return jsonRequest("POST", "/api/users/authentication", "", map[string]string{"email": email, "password": "test-password"}, 200)
	}
	access := func(pair map[string]any) string { return pair["access_token"].(string) }
	refresh := func(pair map[string]any) string { return pair["refresh_token"].(string) }
	register := func(email string) map[string]any {
		t.Helper()
		return jsonRequest("POST", "/api/users", "", map[string]string{"full_name": "Integration User", "email": email, "birth_date": "2000-01-15", "password": "test-password", "role": "admin"}, 201)
	}
	request("GET", "/api/deposit-months", "", "", nil, 200)
	request("GET", "/api/deposit-months/feed", "", "", nil, 404)
	request("GET", "/api/deposit-months/feed?id=1", "", "", nil, 404)
	request("GET", "/api/deposit-months?min_days_count=31&max_days_count=28", "", "", nil, 400)
	request("GET", "/api/deposit-months", "malformed", "", nil, 200)
	for _, route := range []struct{ method, path string }{{"GET", "/api/deposit-months/draft"}, {"POST", "/api/deposit-months"}, {"PUT", "/api/deposit-months/draft"}, {"DELETE", "/api/deposit-months/1"}, {"POST", "/api/deposit-months/1/like"}, {"POST", "/api/users/deauthentication"}} {
		request(route.method, route.path, "", "", nil, 401)
	}
	jsonRequest("POST", "/api/users", "", map[string]string{"email": "invalid"}, 400)
	user := register("buyer@example.com")
	if user["role"] != "buyer" || user["id"] == float64(1) || user["password"] != nil {
		t.Fatal("registration escalated privileges or leaked password")
	}
	jsonRequest("POST", "/api/users", "", map[string]string{"full_name": "Duplicate", "email": "buyer@example.com", "birth_date": "2000-01-15", "password": "test-password"}, 409)
	jsonRequest("POST", "/api/users/authentication", "", map[string]string{"email": "buyer@example.com", "password": "wrong"}, 401)
	jsonRequest("POST", "/api/users/authentication", "", map[string]string{"email": "unknown@example.com", "password": "wrong"}, 401)
	jsonRequest("POST", "/api/users/authentication", "", map[string]string{"email": "legacy@example.com", "password": "legacy-password"}, 200)
	buyer := login("buyer@example.com")
	if buyer["is_moderator"] != false {
		t.Fatal("ordinary creator marked as moderator")
	}

	register("other@example.com")
	register("admin@example.com")
	for email, assignedRole := range map[string]role.Role{"admin@example.com": role.Admin} {
		if err := db.Model(&ds.User{}).Where("email = ?", email).Update("role", assignedRole).Error; err != nil {
			t.Fatal(err)
		}
	}
	creator := buyer
	other := login("other@example.com")
	admin := login("admin@example.com")
	if admin["is_moderator"] != true {
		t.Fatal("moderator flag missing")
	}
	request("GET", "/api/deposit-months/draft", access(creator), "", nil, 404)
	upload := func(token string, status int) map[string]any {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		if err := writer.WriteField("name", "Integration Month"); err != nil {
			t.Fatal(err)
		}
		for field, name := range map[string]string{"image": "default.jpg", "video": "default.mp4"} {
			part, err := writer.CreateFormFile(field, name)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join("../../../resources/default", name))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return request("POST", "/api/deposit-months", token, writer.FormDataContentType(), &body, status)
	}
	draft := upload(access(creator), 201)
	id := int(draft["id"].(float64))
	idString := fmt.Sprint(id)
	var saved ds.DepositMonth
	if err := db.First(&saved, id).Error; err != nil {
		t.Fatal(err)
	}
	if saved.CreatorID != int(user["id"].(float64)) {
		t.Fatal("creator_id was not filled from JWT")
	}
	if draft["image_url"] == nil || draft["video_url"] == nil {
		t.Fatal("MinIO upload URLs missing")
	}
	for _, field := range []string{"description", "month_number", "days_count", "formed_at"} {
		value, exists := draft[field]
		if !exists || value != nil {
			t.Fatalf("draft field %s must be present with null before publication", field)
		}
	}
	upload(access(creator), 409)
	request("GET", "/api/deposit-months/draft", access(creator), "", nil, 200)
	request("GET", "/api/deposit-months/draft", access(other), "", nil, 404)
	request("DELETE", "/api/deposit-months/"+idString, access(other), "", nil, 404)
	jsonRequest("PUT", "/api/deposit-months/draft", access(creator), map[string]any{"name": "Month"}, 400)
	published := jsonRequest("PUT", "/api/deposit-months/draft", access(creator), map[string]any{"name": "Month", "description": "Integration test", "month_number": 1, "days_count": 31}, 200)
	if published["status"] != "published" || published["name"] != "Month" || published["description"] != "Integration test" || published["formed_at"] == nil {
		t.Fatal("publication did not update fields")
	}
	first := request("GET", "/api/deposit-months/feed", "", "", nil, 200)
	if first["id"] != float64(id) {
		t.Fatal("feed without id did not return first published item")
	}
	request("GET", "/api/deposit-months/feed?id="+idString, "", "", nil, 200)
	request("GET", "/api/deposit-months?min_days_count=28&max_days_count=31", "invalid", "", nil, 200)
	public := request("GET", "/api/deposit-months/feed?id="+idString+"&next=false", "", "", nil, 200)
	if public["is_creator"] != float64(0) || public["is_liked"] != float64(0) {
		t.Fatal("guest impersonated a user")
	}
	personal := request("GET", "/api/deposit-months/feed?id="+idString+"&next=false", access(creator), "", nil, 200)
	if personal["is_creator"] != float64(1) {
		t.Fatal("JWT creator not applied")
	}
	for _, tc := range []struct {
		token     string
		query     string
		count     int
		isCreator float64
	}{
		{"", "?min_days_count=28&max_days_count=31", 1, 0},
		{access(creator), "?min_days_count=31&max_days_count=31", 1, 1},
		{access(other), "?min_days_count=28&max_days_count=31", 1, 0},
		{"", "?min_days_count=28&max_days_count=30", 0, 0},
	} {
		months := getPublishedMonths(tc.token, tc.query)
		if len(months) != tc.count {
			t.Fatalf("filter %s: expected %d months, got %d", tc.query, tc.count, len(months))
		}
		for _, month := range months {
			if month["id"] != float64(id) || month["is_creator"] != tc.isCreator || month["is_liked"] != float64(0) {
				t.Fatalf("list returned incorrect record or personal flags: %+v", month)
			}
		}
	}
	request("GET", "/api/deposit-months/feed?id="+idString+"&next=true", "", "", nil, 200)
	for _, value := range []int{1, 1, 0} {
		liked := jsonRequest("POST", "/api/deposit-months/"+idString+"/like", access(buyer), map[string]int{"liked": value}, 200)
		if liked["liked"] != float64(value) || liked["likeCount"] != float64(value) {
			t.Fatal("like identity or count mismatch")
		}
		months := getPublishedMonths(access(buyer), "")
		if len(months) != 1 || months[0]["is_liked"] != float64(value) || months[0]["likes_count"] != float64(value) {
			t.Fatal("like change was not reflected in list fields is_liked and likes_count")
		}
	}
	jsonRequest("POST", "/api/deposit-months/"+idString+"/like", access(buyer), map[string]int{"liked": 2}, 400)
	jsonRequest("POST", "/api/users/refresh", "", map[string]string{"refresh_token": access(creator)}, 401)
	request("GET", "/api/deposit-months/draft", refresh(creator), "", nil, 401)
	rotated := jsonRequest("POST", "/api/users/refresh", "", map[string]string{"refresh_token": refresh(creator)}, 200)
	request("GET", "/api/deposit-months/draft", access(creator), "", nil, 401)
	jsonRequest("POST", "/api/users/refresh", "", map[string]string{"refresh_token": refresh(creator)}, 401)
	request("GET", "/api/deposit-months/draft", access(rotated), "", nil, 404)
	claims, err := service.ValidateAccess(ctx, access(rotated))
	if err != nil {
		t.Fatal(err)
	}
	claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))
	expired, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	request("GET", "/api/deposit-months/draft", expired, "", nil, 401)
	request("GET", "/api/deposit-months", expired, "", nil, 200)
	request("POST", "/api/users/deauthentication", access(rotated), "", nil, 200)
	request("GET", "/api/deposit-months/draft", access(rotated), "", nil, 401)
	request("GET", "/api/deposit-months", access(rotated), "", nil, 200)
	jsonRequest("POST", "/api/users/refresh", "", map[string]string{"refresh_token": refresh(rotated)}, 401)

	restarted, err := auth.New(rep, store, settings)
	if err != nil {
		t.Fatal(err)
	}
	h.Auth = restarted
	request("GET", "/api/deposit-months/draft", access(rotated), "", nil, 401)
	request("GET", "/api/deposit-months/draft", access(admin), "", nil, 404)
	adminDraft := upload(access(admin), 201)
	request("DELETE", "/api/deposit-months/"+fmt.Sprint(int(adminDraft["id"].(float64))), access(admin), "", nil, 200)
	creator = login("buyer@example.com")
	request("DELETE", "/api/deposit-months/"+idString, access(creator), "", nil, 200)
	request("DELETE", "/api/deposit-months/"+idString, access(creator), "", nil, 404)
	request("GET", "/api/deposit-months/feed?id="+idString+"&next=false", "", "", nil, 404)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	request("GET", "/api/deposit-months/draft", access(creator), "", nil, 503)
	request("GET", "/api/deposit-months", "", "", nil, 200)
	request("GET", "/api/deposit-months", access(creator), "", nil, 200)
	t.Logf("PASS: %d HTTP checks; JWT, role matrix, migration, PostgreSQL, MinIO, Redis, rotation, logout, expiry and fail-closed behavior", checks)
}
