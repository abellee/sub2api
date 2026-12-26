package repository

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

//go:embed adaptive_concurrency.lua
var adaptiveLua string

func (c *concurrencyCache) AdaptiveConcurrency() service.ConcurrencyRange {
	return c.adaptiveSettings().ConcurrencyRange
}

func (c *concurrencyCache) adaptiveSettings() service.AdaptiveConcurrencySettings {
	if c.settings == nil {
		return service.AdaptiveConcurrencySettings{}
	}
	return c.settings.AdaptiveConcurrency()
}

func peakKey(id int64, minimum int) string {
	return "concurrency:peak:" + strconv.FormatInt(id, 10) + ":" + strconv.Itoa(minimum)
}

func appendWindowKeys(keys []string, peak string) []string {
	return append(keys, peak, peak+":starts")
}

func admissionKeys(keys []string, userID int64, r service.AdaptiveConcurrencySettings) []string {
	peak := peakKey(userID, r.Min)
	return append(appendWindowKeys(keys, peak), peak+":growth")
}

// Record the count immediately before a release. Long-running requests can
// sustain a peak even if there were no new admissions during the detection window.
var releaseAdaptiveSlot = redis.NewScript(adaptiveLua + `
	redis.replicate_commands()
	local now = tonumber(redis.call('TIME')[1])
	local minimum = tonumber(ARGV[1])
	local id = ARGV[2]
	redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now - tonumber(ARGV[3]))
	redis.call('ZREMRANGEBYSCORE', KEYS[2], '-inf', now - 60)
	local removed
	if KEYS[5] then
		redis.call('ZREM', KEYS[5], id)
		redis.call('ZREM', KEYS[6], id)
		removed = redis.call('ZREM', KEYS[2], id)
	else
		removed = redis.call('ZREM', KEYS[1], id)
	end
	if removed == 1 then
		local before = redis.call('ZCARD', KEYS[1]) + redis.call('ZCARD', KEYS[2]) + 1
		observe(KEYS[3], KEYS[4], now, before, before, minimum, tonumber(ARGV[4]))
	end
	return removed
`)

// Resolve the same rolling limit for the profile, user list and operations view.
var adaptiveLoads = redis.NewScript(adaptiveLua + `
	redis.replicate_commands()
	local now = tonumber(redis.call('TIME')[1])
	local minimum, maximum, ttl = tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3])
	local normal, fast = tonumber(ARGV[4]), tonumber(ARGV[5])
	local lower, upper = tonumber(ARGV[6]), tonumber(ARGV[7])
	local result = {}
	for i = 1, #KEYS, 5 do
		redis.call('ZREMRANGEBYSCORE', KEYS[i], '-inf', now - ttl)
		redis.call('ZREMRANGEBYSCORE', KEYS[i+1], '-inf', now - 60)
		local count = redis.call('ZCARD', KEYS[i]) + redis.call('ZCARD', KEYS[i+1])
		table.insert(result, count)
		table.insert(result, tonumber(redis.call('GET', KEYS[i+2])) or 0)
		local limit, window = capacity(KEYS[i+3], KEYS[i+4], now, count, minimum, maximum, normal, fast, lower, upper)
		table.insert(result, limit)
		table.insert(result, window)
	end
	return result
`)

func (c *concurrencyCache) adaptiveUsersLoad(ctx context.Context, users []service.UserWithConcurrency, r service.AdaptiveConcurrencySettings) (map[int64]*service.UserLoadInfo, error) {
	loads := make(map[int64]*service.UserLoadInfo, len(users))
	for len(users) > 0 {
		batch := users[:min(len(users), 128)]
		keys := make([]string, 0, 5*len(batch))
		for _, u := range batch {
			keys = append(keys, userSlotKey(u.ID), liveUserSlotKey(u.ID), waitQueueKey(u.ID))
			keys = appendWindowKeys(keys, peakKey(u.ID, r.Min))
		}
		values, err := adaptiveLoads.Run(ctx, c.rdb, keys, r.Min, r.Max, c.slotTTLSeconds,
			r.WindowSeconds, r.FastWindowSeconds, r.MinIncrement, r.MaxIncrement).Int64Slice()
		if err != nil {
			return nil, fmt.Errorf("read adaptive user limits: %w", err)
		}
		for i, u := range batch {
			current, waiting, limit := int(values[i*4]), int(values[i*4+1]), int(values[i*4+2])
			loads[u.ID] = &service.UserLoadInfo{
				UserID:                u.ID,
				CurrentConcurrency:    current,
				WaitingCount:          waiting,
				AdaptiveLimit:         limit,
				AdaptiveWindowSeconds: int(values[i*4+3]),
				LoadRate:              (current + waiting) * 100 / limit,
			}
		}
		users = users[len(batch):]
	}
	return loads, nil
}
