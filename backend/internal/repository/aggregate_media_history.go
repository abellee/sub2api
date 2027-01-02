package repository

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const mediaHistoryWindow = 24 * time.Hour
const mediaHistoryLimit = 256

// One bounded history per group/model across gateway instances. The first
// terminal event wins except when recovery replaces a failure with success.
// Repeated polls neither add samples nor refresh their timestamps.
var storeMediaOutcome = redis.NewScript(`
local previous = redis.call('HGET', KEYS[1], ARGV[1])
if previous and (ARGV[4] == '0' or cjson.decode(previous).Success) then return 0 end
redis.call('HSET', KEYS[1], ARGV[1], ARGV[2])
redis.call('ZADD', KEYS[2], ARGV[3], ARGV[1])
local old = redis.call('ZRANGE', KEYS[2], 0, -tonumber(ARGV[5])-1)
if #old > 0 then
  redis.call('HDEL', KEYS[1], unpack(old))
  redis.call('ZREM', KEYS[2], unpack(old))
end
redis.call('EXPIRE', KEYS[1], ARGV[6])
redis.call('EXPIRE', KEYS[2], ARGV[6])
return 1
`)

type timedMediaOutcome struct {
	service.MediaOutcome
	At int64
}

func mediaHistoryKey(groupID int64, model string) string {
	return fmt.Sprintf("media:history:{%d:%x}", groupID, sha256.Sum256([]byte(model)))
}

func (c *gatewayCache) RecordMediaOutcome(ctx context.Context, groupID int64, model, task string, sample service.MediaOutcome) error {
	key := mediaHistoryKey(groupID, model)
	now := time.Now().UnixMilli()
	payload, err := json.Marshal(timedMediaOutcome{MediaOutcome: sample, At: now})
	if err != nil {
		return err
	}
	id := sha256.Sum256([]byte(task))
	return storeMediaOutcome.Run(ctx, c.rdb, []string{key, key + ":time"}, id[:], payload, now, sample.Success, mediaHistoryLimit, int(mediaHistoryWindow.Seconds())).Err()
}

func (c *gatewayCache) MediaOutcomes(ctx context.Context, ids []int64, model string) (map[int64][]service.MediaOutcome, error) {
	pipe := c.rdb.Pipeline()
	rows := make(map[int64]*redis.StringSliceCmd, len(ids))
	for _, id := range ids {
		rows[id] = pipe.HVals(ctx, mediaHistoryKey(id, model))
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, err
	}
	cutoff := time.Now().Add(-mediaHistoryWindow).UnixMilli()
	out := make(map[int64][]service.MediaOutcome, len(ids))
	for id, row := range rows {
		for _, value := range row.Val() {
			var sample timedMediaOutcome
			if json.Unmarshal([]byte(value), &sample) == nil && sample.At >= cutoff {
				out[id] = append(out[id], sample.MediaOutcome)
			}
		}
	}
	return out, nil
}
