package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/patrickmn/go-cache"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

type monitorTeam struct {
	http  *http.Client
	cache *cache.Cache
	group singleflight.Group
}

func newMonitorTeam() *monitorTeam {
	client := newSSRFSafeHTTPClient(5 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &monitorTeam{http: client, cache: cache.New(10*time.Minute, time.Minute)}
}

type TeamChange struct {
	Action   string       `json:"action"`
	Revision int64        `json:"revision"`
	Config   TeamProvider `json:"config"`
	Key      string       `json:"key"`
}
type teamSecret struct {
	Config TeamProvider `json:"config"`
	Key    string       `json:"key"`
}
type teamRow struct {
	id              string
	owner, revision int64
	ciphertext      string
}

func (r teamRow) binding() string {
	return fmt.Sprintf("monitor-team:v1:%d:%s:%d:", r.owner, r.id, r.revision)
}
func (s *MonitorConfigStore) unpack(row teamRow) (teamSecret, error) {
	var item teamSecret
	raw, err := s.secrets.Decrypt(row.ciphertext)
	if err != nil {
		return item, err
	}
	data, ok := strings.CutPrefix(raw, row.binding())
	if !ok {
		return item, errors.New("invalid team upstream binding")
	}
	err = json.Unmarshal([]byte(data), &item)
	return item, err
}

type TeamUpstream struct {
	Config   TeamProvider `json:"config"`
	Revision int64        `json:"revision"`
	Owned    bool         `json:"owned"`
	teamReading
}

func (r teamRow) view(userID int64, p TeamProvider, reading teamReading) TeamUpstream {
	if r.owner != userID {
		p = TeamProvider{ID: p.ID, Name: p.Name, Mode: p.Mode, LowBalanceThreshold: p.LowBalanceThreshold}
	}
	return TeamUpstream{Config: p, Revision: r.revision, Owned: r.owner == userID, teamReading: reading}
}

var ErrTeamConflict = errors.New("该上游已变更，或你不是添加人，请刷新后重试")

type TeamInputError struct{ Message string }

func (e TeamInputError) Error() string { return e.Message }

func (s *MonitorConfigStore) ChangeTeam(ctx context.Context, userID int64, change TeamChange) (*TeamUpstream, error) {
	p := change.Config
	rev := change.Revision
	if change.Action == "remove" {
		result, err := s.db.ExecContext(ctx, "DELETE FROM monitor_team_upstreams WHERE id=$1 AND owner_id=$2 AND revision=$3", p.ID, userID, rev)
		if err != nil {
			return nil, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, ErrTeamConflict
		}
		s.team.cache.Delete("rows")
		return nil, nil
	}
	p.Address = normalizeEndpoint(p.Address)
	if change.Action != "save" || rev < 0 || !p.valid() {
		return nil, TeamInputError{"请检查上游名称、站点类型和 HTTPS 地址"}
	}
	if p.LowBalanceThreshold != nil && *p.LowBalanceThreshold < 0 {
		return nil, TeamInputError{"提醒金额不能为负数"}
	}
	var reading teamReading
	var reuse bool
	key := strings.TrimSpace(change.Key)
	if rev == 0 {
		p.ID = "team-" + uuid.NewString()
	} else {
		old := teamRow{id: p.ID, owner: userID, revision: rev}
		err := s.db.QueryRowContext(ctx, "SELECT ciphertext FROM monitor_team_upstreams WHERE id=$1 AND owner_id=$2 AND revision=$3", p.ID, userID, rev).Scan(&old.ciphertext)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTeamConflict
		}
		if err != nil {
			return nil, err
		}
		if key == "" {
			previous, err := s.unpack(old)
			if err != nil {
				return nil, err
			}
			c := previous.Config
			if c.Mode != p.Mode || c.Address != p.Address || c.UserID != p.UserID {
				return nil, TeamInputError{"更换地址或查询方式后请重填凭据"}
			}
			key = previous.Key
			// Older desktop builds omit the threshold when editing a provider.
			if p.LowBalanceThreshold == nil {
				p.LowBalanceThreshold = c.LowBalanceThreshold
			}
			c.LowBalanceThreshold = p.LowBalanceThreshold
			if c == p {
				if cached, ok := s.team.cache.Get(old.binding()); ok {
					reading = cached.(teamReading)
					reuse = true
				}
			}
		}
	}
	if key == "" {
		return nil, TeamInputError{"请填写上游凭据"}
	}
	if !reuse {
		balance, issue, _ := s.team.probe(ctx, p, key)
		if issue != "" {
			return nil, TeamInputError{issue}
		}
		now := time.Now().UnixMilli()
		reading = teamReading{Balance: balance, Checked: now, Next: now + 5000}
	}
	reading.config = p
	row := teamRow{id: p.ID, owner: userID, revision: rev + 1}
	data, err := json.Marshal(teamSecret{Config: p, Key: key})
	if err != nil {
		return nil, err
	}
	ciphertext, err := s.secrets.Encrypt(row.binding() + string(data))
	if err != nil {
		return nil, err
	}
	var result sql.Result
	if rev == 0 {
		result, err = s.db.ExecContext(ctx, "INSERT INTO monitor_team_upstreams(id,owner_id,revision,ciphertext) VALUES ($1,$2,1,$3)", p.ID, userID, ciphertext)
	} else {
		result, err = s.db.ExecContext(ctx, "UPDATE monitor_team_upstreams SET ciphertext=$1,revision=revision+1 WHERE id=$2 AND owner_id=$3 AND revision=$4", ciphertext, p.ID, userID, rev)
	}
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, ErrTeamConflict
	}
	s.team.cache.SetDefault(row.binding(), reading)
	s.team.cache.Delete("rows")
	out := row.view(userID, p, reading)
	return &out, nil
}

// Cache only ciphertext, and coalesce simultaneous desktop requests per revision.
func (s *MonitorConfigStore) teamRows(ctx context.Context) ([]teamRow, error) {
	if v, ok := s.team.cache.Get("rows"); ok {
		return v.([]teamRow), nil
	}
	v, err, _ := s.team.group.Do("rows", func() (any, error) {
		rows, err := s.db.QueryContext(ctx, "SELECT id,owner_id,revision,ciphertext FROM monitor_team_upstreams ORDER BY created_at,id")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var list []teamRow
		for rows.Next() {
			var row teamRow
			if err := rows.Scan(&row.id, &row.owner, &row.revision, &row.ciphertext); err != nil {
				return nil, err
			}
			list = append(list, row)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		s.team.cache.Set("rows", list, 4*time.Second)
		return list, nil
	})
	if err != nil {
		return nil, err
	}
	return v.([]teamRow), nil
}

func (s *MonitorConfigStore) teamReading(ctx context.Context, row teamRow, force bool) (teamReading, error) {
	t := s.team
	id := row.binding()
	v, err, _ := t.group.Do(id, func() (any, error) {
		now := time.Now().UnixMilli()
		var r teamReading
		if v, ok := t.cache.Get(id); ok {
			r = v.(teamReading)
			if !force && (r.Next == 0 || r.Next > now+100) {
				return r, nil
			}
		}
		item, err := s.unpack(row)
		if err != nil {
			return nil, err
		}
		b, issue, retry := t.probe(ctx, item.Config, item.Key)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		end := time.Now().UnixMilli()
		if issue == "" {
			r = teamReading{Balance: b, Checked: end, Next: now + 5000}
		} else {
			r.Error = issue
			r.Next = 0
			if retry && r.Retry < 3 {
				r.Retry++
				r.Next = end + 10000
			} else {
				r.Retry = 0
				if retry {
					r.Next = end + 5000
				}
			}
		}
		r.config = item.Config
		t.cache.SetDefault(id, r)
		return r, nil
	})
	if err != nil {
		return teamReading{}, err
	}
	return v.(teamReading), nil
}

func (s *MonitorConfigStore) TeamBalances(ctx context.Context, userID int64, retryID string) ([]TeamUpstream, error) {
	rows, err := s.teamRows(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]TeamUpstream, len(rows))
	var g errgroup.Group
	g.SetLimit(4)
	for i, row := range rows {
		g.Go(func() error {
			reading, err := s.teamReading(ctx, row, retryID == row.id)
			if err != nil {
				return err
			}
			result[i] = row.view(userID, reading.config, reading)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return result, nil
}
