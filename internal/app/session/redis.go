package session

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const prefix = "deposit_month."

type Redis struct{ client *redis.Client }

func New(ctx context.Context, address, password string, db int) (*Redis, error) {
	client := redis.NewClient(&redis.Options{Addr: address, Password: password, DB: db, DialTimeout: 5 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second})
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("redis connection failed: %w", err)
	}
	return &Redis{client: client}, nil
}

func (r *Redis) Close() error       { return r.client.Close() }
func sessionKey(id string) string   { return prefix + "session." + id }
func blacklistKey(id string) string { return prefix + "jwt.blacklist." + id }

func (r *Redis) Create(ctx context.Context, sid, refreshID string, ttl time.Duration) error {
	ok, err := r.client.SetNX(ctx, sessionKey(sid), refreshID, ttl).Result()
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("session already exists")
	}
	return nil
}

func (r *Redis) Active(ctx context.Context, sid string) (bool, error) {
	result, err := r.client.Eval(ctx, `
if redis.call('EXISTS', KEYS[2]) == 1 then return 0 end
return redis.call('EXISTS', KEYS[1])`, []string{sessionKey(sid), blacklistKey(sid)}).Int()
	return result == 1, err
}

func (r *Redis) Revoked(ctx context.Context, sid string) (bool, error) {
	count, err := r.client.Exists(ctx, blacklistKey(sid)).Result()
	return count != 0, err
}

func (r *Redis) Rotate(ctx context.Context, oldSID, oldRefreshID, newSID, newRefreshID string, ttl time.Duration) (bool, error) {
	result, err := r.client.Eval(ctx, `
if redis.call('EXISTS', KEYS[2]) == 1 or redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
if redis.call('EXISTS', KEYS[3]) == 1 then return 0 end
local remaining = redis.call('PTTL', KEYS[1])
if remaining <= 0 then return 0 end
redis.call('SET', KEYS[2], 'revoked', 'PX', remaining)
redis.call('DEL', KEYS[1])
redis.call('SET', KEYS[3], ARGV[2], 'PX', ARGV[3])
return 1`, []string{sessionKey(oldSID), blacklistKey(oldSID), sessionKey(newSID)}, oldRefreshID, newRefreshID, ttl.Milliseconds()).Int()
	return result == 1, err
}

func (r *Redis) Revoke(ctx context.Context, sid string) (bool, error) {
	result, err := r.client.Eval(ctx, `
local remaining = redis.call('PTTL', KEYS[1])
if remaining <= 0 then return 0 end
redis.call('SET', KEYS[2], 'revoked', 'PX', remaining)
redis.call('DEL', KEYS[1])
return 1`, []string{sessionKey(sid), blacklistKey(sid)}).Int()
	return result == 1, err
}
