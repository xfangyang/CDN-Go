package data

import (
	"context"
	"errors"
	"github.com/redis/go-redis/v9"
	"time"
)

type SessionRepo struct{ rdb *redis.Client }

func NewSessionRepo(rdb *redis.Client) *SessionRepo { return &SessionRepo{rdb} }
func (r *SessionRepo) Put(ctx context.Context, key string, v []byte, ttl time.Duration) error {
	return r.rdb.Set(ctx, key, v, ttl).Err()
}
func (r *SessionRepo) Get(ctx context.Context, key string) ([]byte, error) {
	b, err := r.rdb.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	return b, err
}
func (r *SessionRepo) Take(ctx context.Context, key string) ([]byte, error) {
	b, err := r.rdb.GetDel(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	return b, err
}
func (r *SessionRepo) Delete(ctx context.Context, key string) error { return r.rdb.Del(ctx, key).Err() }
func (r *SessionRepo) Touch(ctx context.Context, key string, ttl time.Duration) error {
	return r.rdb.Expire(ctx, key, ttl).Err()
}
func (r *SessionRepo) Once(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return r.rdb.SetNX(ctx, key, "1", ttl).Result()
}

var attemptScript = redis.NewScript(`local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('PEXPIRE',KEYS[1],ARGV[1]) end; return n`)

func (r *SessionRepo) Attempt(ctx context.Context, key string, _ int64, ttl time.Duration) (int64, error) {
	return attemptScript.Run(ctx, r.rdb, []string{key}, ttl.Milliseconds()).Int64()
}
