package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const FeedBatchSize = 100

// FeedCard stores card IDs in a Redis sorted set with their positions as scores.
func (r *Redis) FeedCard(ctx context.Context, database, sessionID string,
	userID, afterID int, sample func([]int) ([]int, error),
) (int, error) {
	key := fmt.Sprintf("%sfeed:%s:%d:%s", prefix, database, userID, sessionID)
	for range 5 {
		var cardID int
		err := r.client.Watch(ctx, func(tx *redis.Tx) error {
			members, err := tx.ZRange(ctx, key, 0, -1).Result()
			if err != nil {
				return err
			}
			ids := make([]int, len(members))
			for i, member := range members {
				ids[i], err = strconv.Atoi(member)
				if err != nil {
					return err
				}
			}
			next := slices.Index(ids, afterID) + 1
			if next < len(ids) {
				cardID = ids[next]
				return nil
			}

			ids, err = sample(ids)
			if err != nil || len(ids) == 0 {
				return err
			}
			positions := make([]redis.Z, len(ids))
			for i, id := range ids {
				positions[i] = redis.Z{Score: float64(i + 1), Member: strconv.Itoa(id)}
			}
			_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
				pipe.Del(ctx, key)
				pipe.ZAdd(ctx, key, positions...)
				pipe.Expire(ctx, key, 24*time.Hour)
				return nil
			})
			cardID = ids[0]
			return err
		}, key)
		if !errors.Is(err, redis.TxFailedErr) {
			return cardID, err
		}
	}
	return 0, redis.TxFailedErr
}
