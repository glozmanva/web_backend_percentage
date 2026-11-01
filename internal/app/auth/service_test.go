package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"deposit_month/internal/app/ds"
	"deposit_month/internal/app/role"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

type testUsers struct{ user ds.User }

func (u *testUsers) GetUserByEmail(email string) (*ds.User, error) {
	if email != u.user.Email {
		return nil, gorm.ErrRecordNotFound
	}
	return &u.user, nil
}
func (u *testUsers) GetUserByID(id int) (*ds.User, error) {
	if id != u.user.ID {
		return nil, gorm.ErrRecordNotFound
	}
	return &u.user, nil
}

type testSessions struct {
	mu      sync.Mutex
	values  map[string]string
	revoked map[string]bool
	fail    bool
}

func (s *testSessions) Create(_ context.Context, sid, rid string, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("unavailable")
	}
	s.values[sid] = rid
	return nil
}
func (s *testSessions) Active(_ context.Context, sid string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return false, errors.New("unavailable")
	}
	_, ok := s.values[sid]
	return ok, nil
}

func (s *testSessions) Revoked(_ context.Context, sid string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return false, errors.New("unavailable")
	}
	return s.revoked[sid], nil
}
func (s *testSessions) Rotate(_ context.Context, old, rid, next, nextRID string, _ time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return false, errors.New("unavailable")
	}
	if s.values[old] != rid {
		return false, nil
	}
	delete(s.values, old)
	s.revoked[old] = true
	s.values[next] = nextRID
	return true, nil
}
func (s *testSessions) Revoke(_ context.Context, sid string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return false, errors.New("unavailable")
	}
	_, ok := s.values[sid]
	delete(s.values, sid)
	s.revoked[sid] = true
	return ok, nil
}

func newTestService(t *testing.T) (*Service, *testUsers, *testSessions) {
	t.Helper()
	hash, err := HashPassword("test-password")
	if err != nil {
		t.Fatal(err)
	}
	users := &testUsers{user: ds.User{ID: 42, Email: "test@example.com", Password: hash, Role: role.Manager}}
	sessions := &testSessions{values: make(map[string]string), revoked: make(map[string]bool)}
	service, err := New(users, sessions, Settings{Secret: "test-secret-with-at-least-32-bytes", Issuer: "test-issuer", AccessTTL: time.Minute, RefreshTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	return service, users, sessions
}

func TestLoginRefreshAndLogout(t *testing.T) {
	s, users, _ := newTestService(t)
	ctx := context.Background()
	for _, input := range []struct{ email, password string }{{"missing@example.com", "test-password"}, {users.user.Email, "wrong"}} {
		if _, err := s.Login(ctx, input.email, input.password); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("expected unauthorized, got %v", err)
		}
	}
	pair, err := s.Login(ctx, users.user.Email, "test-password")
	if err != nil {
		t.Fatal(err)
	}
	if pair.UserID != users.user.ID || pair.Role != users.user.Role || !pair.IsModerator {
		t.Fatal("user identity or moderator flag missing")
	}
	claims, err := s.ValidateAccess(ctx, pair.AccessToken)
	if err != nil || claims.UserID != 42 || claims.Role != role.Manager {
		t.Fatalf("wrong identity: %+v %v", claims, err)
	}
	if _, err := s.ValidateAccess(ctx, pair.RefreshToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("refresh accepted as access")
	}
	if _, err := s.Refresh(ctx, pair.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("access accepted as refresh")
	}
	users.user.Role = role.Admin
	rotated, err := s.Refresh(ctx, pair.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Refresh(ctx, pair.RefreshToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("refresh replay accepted")
	}
	if _, err := s.ValidateAccess(ctx, pair.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("rotated access still active")
	}
	claims, err = s.ValidateAccess(ctx, rotated.AccessToken)
	if err != nil || claims.Role != role.Admin {
		t.Fatal("role was not reloaded during refresh")
	}
	other, err := s.Login(ctx, users.user.Email, "test-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Logout(ctx, claims); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ValidateAccess(ctx, rotated.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("logged-out access accepted")
	}
	if _, err := s.Refresh(ctx, rotated.RefreshToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("logged-out refresh accepted")
	}
	if _, err := s.ValidateAccess(ctx, other.AccessToken); err != nil {
		t.Fatal("logout affected another session")
	}
}

func TestJWTValidationAndStoreFailure(t *testing.T) {
	s, users, sessions := newTestService(t)
	ctx := context.Background()
	pair, err := s.Login(ctx, users.user.Email, "test-password")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"expired", "wrong-issuer", "wrong-audience", "missing-exp", "future-iat", "wrong-algorithm", "wrong-key", "wrong-user"} {
		t.Run(name, func(t *testing.T) {
			claims, err := s.parse(pair.AccessToken, "access")
			if err != nil {
				t.Fatal(err)
			}
			method := jwt.SigningMethodHS256
			key := s.settings.Secret
			switch name {
			case "expired":
				claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))
			case "wrong-issuer":
				claims.Issuer = "attacker"
			case "wrong-audience":
				claims.Audience = jwt.ClaimStrings{"other-api"}
			case "missing-exp":
				claims.ExpiresAt = nil
			case "future-iat":
				claims.IssuedAt = jwt.NewNumericDate(time.Now().Add(time.Hour))
			case "wrong-algorithm":
				method = jwt.SigningMethodHS384
			case "wrong-key":
				key = "different-key-with-at-least-32-bytes"
			case "wrong-user":
				claims.UserID = 0
			}
			raw, err := jwt.NewWithClaims(method, claims).SignedString([]byte(key))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.ValidateAccess(ctx, raw); !errors.Is(err, ErrUnauthorized) {
				t.Fatalf("invalid JWT accepted: %v", err)
			}
		})
	}
	sessions.fail = true
	if _, err := s.ValidateAccess(ctx, pair.AccessToken); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("store failure did not fail closed: %v", err)
	}
	if _, err := s.Login(ctx, users.user.Email, "test-password"); !errors.Is(err, ErrUnavailable) {
		t.Fatal("login succeeded without store")
	}
}

func TestConcurrentRefreshHasOneWinner(t *testing.T) {
	s, users, _ := newTestService(t)
	pair, err := s.Login(context.Background(), users.user.Email, "test-password")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 12)
	for range 12 {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := s.Refresh(context.Background(), pair.RefreshToken); results <- err }()
	}
	wg.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
		} else if !errors.Is(err, ErrUnauthorized) {
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("refresh winners=%d", winners)
	}
}

func TestPasswordHash(t *testing.T) {
	hash, err := HashPassword("test-password")
	if err != nil || hash == "test-password" || !CheckPassword(hash, "test-password") || CheckPassword(hash, "wrong") || CheckPassword("plaintext", "plaintext") {
		t.Fatal("password hashing failed")
	}
	if _, err := New(&testUsers{}, &testSessions{}, Settings{Secret: "short"}); err == nil {
		t.Fatal("weak settings accepted")
	}
}

func TestAccessUsesJWTAndBlacklist(t *testing.T) {
	s, users, sessions := newTestService(t)
	users.user.Role = role.Buyer
	pair, err := s.Login(context.Background(), users.user.Email, "test-password")
	if err != nil {
		t.Fatal(err)
	}
	if pair.IsModerator {
		t.Fatal("ordinary creator marked as moderator")
	}
	claims, err := s.parse(pair.AccessToken, "access")
	if err != nil {
		t.Fatal(err)
	}
	delete(sessions.values, claims.SessionID)
	if _, err := s.ValidateAccess(context.Background(), pair.AccessToken); err != nil {
		t.Fatal("access token depends on refresh storage", err)
	}
	sessions.revoked[claims.SessionID] = true
	if _, err := s.ValidateAccess(context.Background(), pair.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("blacklist ignored", err)
	}
}
