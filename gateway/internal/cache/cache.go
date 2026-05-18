package cache

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

type Cache struct {
	rdb *redis.Client
	sf  singleflight.Group
}

func New(addr string) *Cache {
	return &Cache{
		rdb: redis.NewClient(&redis.Options{
			Addr:         addr,
			PoolSize:     50,
			MinIdleConns: 5,
			ReadTimeout:  100 * time.Millisecond,
			WriteTimeout: 100 * time.Millisecond,
		}),
	}
}

func (c *Cache) RedisClient() *redis.Client { return c.rdb }

func (c *Cache) Ping(ctx context.Context) error {
	_, err := c.rdb.Ping(ctx).Result()
	return err
}

func (c *Cache) GetJSON(ctx context.Context, key string, out any) (bool, error) {
	v, err := c.rdb.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(v, out)
}

func (c *Cache) SetJSON(ctx context.Context, key string, val any, ttl time.Duration) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return c.rdb.Set(ctx, key, b, ttl).Err()
}

// SingleFlight collapses concurrent calls for the same key into one execution.
// Returns (value, error, shared) where shared indicates the call was deduplicated.
func (c *Cache) SingleFlight(key string, fn func() (any, error)) (any, error, bool) {
	v, err, shared := c.sf.Do(key, fn)
	return v, err, shared
}

func (c *Cache) Del(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	return c.rdb.Del(ctx, keys...).Err()
}

// Tag-based invalidation: cache writes also SADD doc_cache_refs:{tenant}:{doc_id}
func (c *Cache) AddTag(ctx context.Context, tag, cacheKey string, ttl time.Duration) error {
	if err := c.rdb.SAdd(ctx, tag, cacheKey).Err(); err != nil {
		return err
	}
	return c.rdb.Expire(ctx, tag, ttl).Err()
}

func (c *Cache) InvalidateTag(ctx context.Context, tag string) error {
	keys, err := c.rdb.SMembers(ctx, tag).Result()
	if err != nil {
		return err
	}
	if len(keys) > 0 {
		if err := c.rdb.Del(ctx, keys...).Err(); err != nil {
			return err
		}
	}
	return c.rdb.Del(ctx, tag).Err()
}

// Embedding cache: float32 vector stored as little-endian bytes
func (c *Cache) GetEmbedding(ctx context.Context, key string) ([]float32, bool, error) {
	v, err := c.rdb.Get(ctx, "emb:"+key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out := make([]float32, len(v)/4)
	for i := range out {
		bits := binary.LittleEndian.Uint32(v[i*4:])
		out[i] = math.Float32frombits(bits)
	}
	return out, true, nil
}

func (c *Cache) SetEmbedding(ctx context.Context, key string, vec []float32, ttl time.Duration) error {
	b := make([]byte, len(vec)*4)
	for i, f := range vec {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return c.rdb.Set(ctx, "emb:"+key, b, ttl).Err()
}
