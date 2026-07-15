package shared

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
)

var Ctx = context.Background()

func NewRedis() *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr: Env("REDIS_ADDR", "redis:6379"),
	})
}

func GetJSON(r *redis.Client, key string, out any) (bool, error) {
	v, err := r.Get(Ctx, key).Result()
	if err == redis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(v), out)
}

func SetJSON(r *redis.Client, key string, v any, ttl time.Duration) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return r.Set(Ctx, key, b, ttl).Err()
}

// SetNXJSON writes only if the key is absent. Returns true if it won the race.
// This is the primitive behind idempotency keys.
func SetNXJSON(r *redis.Client, key string, v any, ttl time.Duration) (bool, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return false, err
	}
	return r.SetNX(Ctx, key, b, ttl).Result()
}