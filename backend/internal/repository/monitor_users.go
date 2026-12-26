package repository

import (
	"context"
	"strconv"

	dbuser "github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

var _ service.MonitorConcurrencyReader = (*concurrencyCache)(nil)
var _ service.MonitorIdentityReader = (*userRepository)(nil)

// Index entries are candidates only. Count unexpired slots, excluding waiters
// and released leases, without scanning the user table or modifying slots.
func (c *concurrencyCache) MonitorUserCounts(ctx context.Context) (map[int64]int, error) {
	now, err := c.redisUnixSeconds(ctx)
	if err != nil {
		return nil, err
	}
	pipe := c.rdb.Pipeline()
	regular := pipe.ZRange(ctx, userActiveIndexKey, 0, -1)
	live := pipe.ZRange(ctx, liveUserActiveIndexKey, 0, -1)
	if _, err = pipe.Exec(ctx); err != nil {
		return nil, err
	}
	counts := make(map[int64]int)
	read := func(members []string, key func(int64) string, ttl int64) error {
		minScore := "(" + strconv.FormatInt(now-ttl, 10)
		for len(members) > 0 {
			n := min(len(members), activeIndexPipelineChunkSize)
			cmds := make(map[int64]*redis.IntCmd, n)
			for _, m := range members[:n] {
				id, err := strconv.ParseInt(m, 10, 64)
				if err == nil && id > 0 {
					cmds[id] = pipe.ZCount(ctx, key(id), minScore, "+inf")
				}
			}
			if _, err := pipe.Exec(ctx); err != nil {
				return err
			}
			for id, cmd := range cmds {
				if value := cmd.Val(); value > 0 {
					counts[id] += int(value)
				}
			}
			members = members[n:]
		}
		return nil
	}
	if err := read(regular.Val(), userSlotKey, int64(c.slotTTLSeconds)); err != nil {
		return nil, err
	}
	if err := read(live.Val(), liveUserSlotKey, liveLeaseTTLSeconds); err != nil {
		return nil, err
	}
	return counts, nil
}

func (r *userRepository) MonitorUserIdentities(ctx context.Context, ids []int64) ([]service.User, error) {
	rows, err := r.client.User.Query().Where(dbuser.IDIn(ids...), dbuser.StatusEQ(service.StatusActive)).
		Select(dbuser.FieldID, dbuser.FieldEmail, dbuser.FieldNotes).All(ctx)
	if err != nil {
		return nil, err
	}
	users := make([]service.User, 0, len(rows))
	for _, row := range rows {
		users = append(users, service.User{ID: row.ID, Email: row.Email, Notes: row.Notes})
	}
	return users, nil
}
