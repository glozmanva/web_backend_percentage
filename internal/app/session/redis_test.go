package session

import (
	"context"
	"github.com/google/uuid"
	"os"
	"sync"
	"testing"
	"time"
)

func TestRedisSessionLifecycle(t *testing.T) {
	address := os.Getenv("REDIS_TEST_ADDR")
	if address == "" {
		t.Skip("set REDIS_TEST_ADDR for real Redis integration tests")
	}
	ctx := context.Background()
	store, err := New(ctx, address, os.Getenv("REDIS_TEST_PASSWORD"), 15)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	sid, rid := uuid.NewString(), uuid.NewString()
	if err := store.Create(ctx, sid, rid, time.Minute); err != nil {
		t.Fatal(err)
	}
	if active, err := store.Active(ctx, sid); err != nil || !active {
		t.Fatal("session not active", err)
	}
	if revoked, err := store.Revoked(ctx, sid); err != nil || revoked {
		t.Fatal("new token marked revoked", err)
	}
	var wg sync.WaitGroup
	results := make(chan bool, 16)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := store.Rotate(ctx, sid, rid, uuid.NewString(), uuid.NewString(), time.Minute)
			if err != nil {
				t.Error(err)
			}
			results <- ok
		}()
	}
	wg.Wait()
	close(results)
	winners := 0
	for ok := range results {
		if ok {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("rotation winners=%d", winners)
	}
	if active, _ := store.Active(ctx, sid); active {
		t.Fatal("old session is active")
	}
	if revoked, err := store.Revoked(ctx, sid); err != nil || !revoked {
		t.Fatal("rotated token not in blacklist", err)
	}
	if ttl, err := store.client.PTTL(ctx, blacklistKey(sid)).Result(); err != nil || ttl <= 0 {
		t.Fatal("blacklist TTL missing", err)
	}
	sid = uuid.NewString()
	if err := store.Create(ctx, sid, uuid.NewString(), time.Minute); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.Revoke(ctx, sid); err != nil || !ok {
		t.Fatal("revoke failed", err)
	}
	if active, _ := store.Active(ctx, sid); active {
		t.Fatal("revoked session is active")
	}
	if ttl, err := store.client.PTTL(ctx, blacklistKey(sid)).Result(); err != nil || ttl <= 0 {
		t.Fatal("logout blacklist TTL missing", err)
	}
	short := uuid.NewString()
	if err := store.Create(ctx, short, uuid.NewString(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	if active, _ := store.Active(ctx, short); active {
		t.Fatal("expired session is active")
	}
}
