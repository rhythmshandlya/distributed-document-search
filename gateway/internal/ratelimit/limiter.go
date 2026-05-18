package ratelimit

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

type Config struct {
	Burst        int
	RefillPerSec int
}

type Limiter struct {
	rdb    *redis.Client
	cfg    Config
	script *redis.Script
}

// Token bucket Lua. State: hash with {tokens, last_refill_ms}. Returns {allowed(0/1), tokens_remaining}.
// Tokens stored ×1000 (millitokens) to preserve fractional accumulation between calls.
const luaScript = `
local key       = KEYS[1]
local burst_mt  = tonumber(ARGV[1])  -- burst × 1000
local refill_mt = tonumber(ARGV[2])  -- refill_per_sec × 1000 / 1000 → effective rate per ms; we pass refill*1000/1000 = refill
local now_ms    = tonumber(ARGV[3])

local s = redis.call("HMGET", key, "tokens", "last")
local tokens = tonumber(s[1])
local last   = tonumber(s[2])

if tokens == nil then
  tokens = burst_mt
  last = now_ms
end

local elapsed = math.max(0, now_ms - last)
tokens = math.min(burst_mt, tokens + math.floor(elapsed * refill_mt / 1000))
last = now_ms

local allowed = 0
if tokens >= 1000 then
  tokens = tokens - 1000
  allowed = 1
end

redis.call("HMSET", key, "tokens", tokens, "last", last)
redis.call("PEXPIRE", key, 600000)
return {allowed, tokens}
`

func New(r *redis.Client, cfg Config) *Limiter {
	return &Limiter{
		rdb:    r,
		cfg:    cfg,
		script: redis.NewScript(luaScript),
	}
}

// Allow returns (allowed, tokens_remaining_in_whole_units, error).
func (l *Limiter) Allow(ctx context.Context, tenant string) (bool, float64, error) {
	now := time.Now().UnixMilli()
	// pass burst×1000 (millitokens) and refill×1000 (millitokens per second)
	res, err := l.script.Run(ctx, l.rdb,
		[]string{"rl:" + tenant},
		l.cfg.Burst*1000,
		l.cfg.RefillPerSec*1000,
		now,
	).Result()
	if err != nil {
		return false, 0, err
	}
	arr, ok := res.([]any)
	if !ok || len(arr) != 2 {
		return false, 0, nil
	}
	allowed, _ := arr[0].(int64)
	tokens, _ := arr[1].(int64)
	return allowed == 1, float64(tokens) / 1000.0, nil
}
