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
	if c.settings == nil {
		return service.ConcurrencyRange{}
	}
	return c.settings.AdaptiveConcurrency()
}

func peakKey(id int64, minimum int) string {
	return "concurrency:peak:" + strconv.FormatInt(id, 10) + ":" + strconv.Itoa(minimum)
}

// Record the count immediately before a release. Long-running requests can
// sustain a peak even if there were no new admissions during the last 30s.
var releaseAdaptiveSlot = redis.NewScript(adaptiveLua + `
	redis.replicate_commands()
	local now = tonumber(redis.call('TIME')[1])
	local minimum = tonumber(ARGV[1])
	local id = ARGV[2]
	redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now - tonumber(ARGV[3]))
	redis.call('ZREMRANGEBYSCORE', KEYS[2], '-inf', now - 60)
	local removed
	if KEYS[4] then
		redis.call('ZREM', KEYS[4], id)
		redis.call('ZREM', KEYS[5], id)
		removed = redis.call('ZREM', KEYS[2], id)
	else
		removed = redis.call('ZREM', KEYS[1], id)
	end
	if removed == 1 then
		local before = redis.call('ZCARD', KEYS[1]) + redis.call('ZCARD', KEYS[2]) + 1
		observe(KEYS[3], now, before, minimum)
	end
	return removed
`)

// Resolve the same rolling limit for the profile, user list and operations view.
var adaptiveLoads = redis.NewScript(adaptiveLua + `
	redis.replicate_commands()
	local now = tonumber(redis.call('TIME')[1])
	local minimum, maximum, ttl = tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3])
	local result = {}
	for i = 1, #KEYS, 4 do
		redis.call('ZREMRANGEBYSCORE', KEYS[i], '-inf', now - ttl)
		redis.call('ZREMRANGEBYSCORE', KEYS[i+1], '-inf', now - 60)
		local count = redis.call('ZCARD', KEYS[i]) + redis.call('ZCARD', KEYS[i+1])
		table.insert(result, count)
		table.insert(result, tonumber(redis.call('GET', KEYS[i+2])) or 0)
		table.insert(result, capacity(KEYS[i+3], now, count, minimum, maximum))
	end
	return result
`)

func (c *concurrencyCache) adaptiveUsersLoad(ctx context.Context, users []service.UserWithConcurrency, r service.ConcurrencyRange) (map[int64]*service.UserLoadInfo, error) {
	loads := make(map[int64]*service.UserLoadInfo, len(users))
	for len(users) > 0 {
		batch := users[:min(len(users), 128)]
		keys := make([]string, 0, 4*len(batch))
		for _, u := range batch {
			keys = append(keys, userSlotKey(u.ID), liveUserSlotKey(u.ID), waitQueueKey(u.ID), peakKey(u.ID, r.Min))
		}
		values, err := adaptiveLoads.Run(ctx, c.rdb, keys, r.Min, r.Max, c.slotTTLSeconds).Int64Slice()
		if err != nil {
			return nil, fmt.Errorf("read adaptive user limits: %w", err)
		}
		for i, u := range batch {
			current, waiting, limit := int(values[i*3]), int(values[i*3+1]), int(values[i*3+2])
			loads[u.ID] = &service.UserLoadInfo{UserID: u.ID, CurrentConcurrency: current, WaitingCount: waiting,
				AdaptiveLimit: limit, LoadRate: (current + waiting) * 100 / limit}
		}
		users = users[len(batch):]
	}
	return loads, nil
}
