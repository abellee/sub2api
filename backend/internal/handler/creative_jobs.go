package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"sort"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type creativeAttemptKey struct{}
type creativeAttempt struct{ sent, unavailable, rejected bool }
type creativeJob struct {
	Alias               string    `json:"group,omitempty"`
	Operation           string    `json:"operation_id"`
	Task                string    `json:"task_id,omitempty"`
	Kind                string    `json:"kind,omitempty"`
	Model               string    `json:"model,omitempty"`
	Spec                string    `json:"spec,omitempty"`
	Status              string    `json:"status"`
	Created             time.Time `json:"created_at"`
	Poll                int       `json:"poll_after_seconds,omitempty"`
	Outputs             []gin.H   `json:"outputs,omitempty"`
	Actual              *float64  `json:"actual_cost,omitempty"`
	fingerprint, schema string
	key, group          int64
}

func creativeFingerprint(tool string, a creation.Input) string {
	raw, _ := json.Marshal(a)
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(tool), raw...)))
}
func creativeID(grant, op string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(grant+":"+op)))
}
func repeatCreative(j creativeJob, hash string) (any, error) {
	if hash != j.fingerprint {
		return nil, creativeIssue("此操作编号已用于另一请求")
	}
	return j, nil
}

const jobSelect = `SELECT operation_id,coalesce(task_id,''),kind,model,spec,status,created_at,fingerprint,coalesce(schema_id,''),coalesce(key_id,0),coalesce(group_id,0),group_alias FROM `
const jobWhere = ` WHERE grant_id=$1 AND user_id=$2 `
const taskLookup = jobSelect + "creative_mcp_task_lookup" + jobWhere

func scanJob(row interface{ Scan(...any) error }) (creativeJob, error) {
	var j creativeJob
	err := row.Scan(&j.Operation, &j.Task, &j.Kind, &j.Model, &j.Spec, &j.Status, &j.Created, &j.fingerprint, &j.schema, &j.key, &j.group, &j.Alias)
	if j.Status == "acceptance_unknown" {
		j.Poll = 30
	}
	if j.Status == "processing" || j.Status == "submitting" || j.Status == "settling" {
		j.Poll = 3
	}
	return j, err
}
func (x *Creative) lookup(ctx context.Context, p *service.MCPPrincipal, a creation.Input) (creativeJob, error) {
	if a.Operation != "" {
		return scanJob(x.db.QueryRowContext(ctx, taskLookup+`AND operation_id=$3`, p.GrantID, p.UserID, a.Operation))
	}
	return scanJob(x.db.QueryRowContext(ctx, taskLookup+`AND task_id=$3`, p.GrantID, p.UserID, a.Task))
}
func (x *Creative) list(ctx context.Context, p *service.MCPPrincipal, limit int) (any, error) {
	if limit < 1 || limit > 10 {
		limit = 10
	}
	rows, err := x.db.QueryContext(ctx, jobSelect+"creative_mcp_jobs"+jobWhere+`ORDER BY created_at DESC, operation_id DESC LIMIT $3`, p.GrantID, p.UserID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []creativeJob{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, j)
	}
	return gin.H{"items": items, "hint": "Use media_get_task for live status and downloads."}, rows.Err()
}
func (x *Creative) billingKey(ctx context.Context, uid, gid int64) (*service.APIKey, error) {
	marker := fmt.Sprintf("%s%d:%d", service.CreativeKeyPrefix, uid, gid)
	var id int64
	err := x.db.QueryRowContext(ctx, `SELECT id FROM api_keys WHERE key=$1`, marker).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = x.db.QueryRowContext(ctx, `INSERT INTO api_keys(user_id,group_id,key,name) VALUES($1,$2,$3,'MCP Creative') ON CONFLICT(key) DO UPDATE SET key=excluded.key RETURNING id`, uid, gid, marker).Scan(&id)
	}
	if err != nil {
		return nil, err
	}
	key, err := x.keys.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if key.UserID != uid || key.GroupID == nil || *key.GroupID != gid || key.Group == nil || key.Group.IsSubscriptionType() || key.Key != marker || !key.IsActive() {
		return nil, creativeIssue("创作绑定已停用或发生变更")
	}
	return key, nil
}
func (x *Creative) generate(ctx context.Context, p *service.MCPPrincipal, user *service.User, a creation.Input, rule creation.Rule, groups []*service.Group, version int64, hash string) (any, error) {
	refs, err := x.references(ctx, p, a.References)
	if err != nil {
		return nil, err
	}
	j := creativeJob{Operation: a.Operation, Kind: rule.Kind, Model: a.Model, Spec: a.Spec(), Created: time.Now(), Status: "submitting", Poll: 3}
	// Claim the operation before any gateway dispatch. Neither a timeout nor a configuration change releases this claim.
	res, err := x.db.ExecContext(ctx, `INSERT INTO creative_mcp_jobs(grant_id,user_id,operation_id,fingerprint,kind,model,spec,config_version) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, p.GrantID, p.UserID, j.Operation, hash, j.Kind, j.Model, j.Spec, version)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		prev, e := x.lookup(ctx, p, a)
		if e != nil {
			return nil, e
		}
		return repeatCreative(prev, hash)
	}
	j.Status = "failed"
	defer func() { x.persist(ctx, p, j) }()
	reason := creativeIssue("没有可用的媒体账号")
	for _, g := range groups {
		a.Model = rule.ModelFor(g.ID)
		path, body := creativePayload(g.Platform, j.Kind, a, refs)
		if body == nil {
			reason = "GPT Image 不支持此比例，请选择 1:1、3:2、2:3、16:9、9:16、4:3、3:4 或 21:9"
			continue
		}
		b, _ := x.hub.bindings.Get(g.ID)
		if creation.IsVideo(j.Kind) {
			b.EstimateKind = "video"
		}
		estimate, known := x.hub.relay.oai.gatewayService.EstimateInflightReservation(ctx, &service.APIKey{UserID: p.UserID, User: user, GroupID: &g.ID, Group: g}, inflightEstimate(b, a.Model, body))
		if user.Balance <= 0 || known && estimate > user.Balance {
			reason = "余额不足，请充值后再创建新任务"
			continue
		}
		key, err := x.billingKey(ctx, p.UserID, g.ID)
		if err != nil {
			return nil, err
		}
		if key.Group.Platform != g.Platform {
			return nil, creativeIssue("分组已变更，请刷新")
		}
		key.User = user
		j.Alias = rule.Aliases[g.ID]
		j.key = key.ID
		j.group = g.ID
		j.schema = x.schema(g.ID, j.Kind)
		if j.schema == "" {
			continue
		}
		j.Model = a.Model
		updated, err := x.db.ExecContext(ctx, `UPDATE creative_mcp_jobs SET key_id=$3,group_id=$4,schema_id=$5,group_alias=$6,group_name=$7,model=$8 WHERE grant_id=$1 AND operation_id=$2`, p.GrantID, j.Operation, j.key, j.group, j.schema, j.Alias, g.Name, j.Model)
		if err != nil {
			return nil, err
		}
		// Another ten requests may have displaced this call while it was in flight.
		if n, _ := updated.RowsAffected(); n == 0 {
			_, err = x.db.ExecContext(ctx, `UPDATE creative_mcp_receipts SET key_id=$3,group_id=$4,schema_id=$5 WHERE grant_id=$1 AND operation_id=$2`, p.GrantID, j.Operation, j.key, j.group, j.schema)
			if err != nil {
				return nil, err
			}
		}
		attempt := new(creativeAttempt)
		call := context.WithValue(service.WithCreativeIdentity(ctx, key), creativeAttemptKey{}, attempt)
		req, err := http.NewRequestWithContext(call, "POST", path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+key.Key)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "TokenFree-Creative/1")
		req.Header.Set("X-Idempotency-Key", creativeID(p.GrantID, j.Operation))
		rec := httptest.NewRecorder()
		j.Status = "acceptance_unknown"
		x.gateway.ServeHTTP(rec, req)
		if attempt.unavailable {
			j.Status = "failed"
			continue
		}
		if !attempt.sent || attempt.rejected {
			j.Status = "failed"
			if rec.Code == 402 {
				return nil, creativeIssue("余额不足")
			}
			return nil, creativeIssue("网关未允许本次生成，请检查模型、规格或额度")
		}
		if rec.Code == 202 || rec.Code == 200 {
			j.Task = gjson.GetBytes(rec.Body.Bytes(), "id").String()
			if j.Task != "" {
				j.Status = "processing"
			}
		}
		return j, nil
	}
	return nil, reason
}
func (x *Creative) persist(ctx context.Context, p *service.MCPPrincipal, j creativeJob) {
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	const update = ` SET task_id=coalesce(task_id,nullif($3,'')),status=$4 WHERE grant_id=$1 AND operation_id=$2 AND status NOT IN ('completed','failed','expired')`
	updated, err := x.db.ExecContext(save, "UPDATE creative_mcp_jobs"+update, p.GrantID, j.Operation, j.Task, j.Status)
	if err == nil {
		if n, _ := updated.RowsAffected(); n == 0 {
			_, err = x.db.ExecContext(save, "UPDATE creative_mcp_receipts"+update, p.GrantID, j.Operation, j.Task, j.Status)
		}
	}
	if err != nil {
		log.Printf("[creative] saving job: %v", err)
	}
}
func (x *Creative) task(ctx context.Context, p *service.MCPPrincipal, a creation.Input) (any, error) {
	j, err := x.lookup(ctx, p, a)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, creativeIssue("创作任务不存在")
	}
	if err != nil {
		return nil, err
	}
	if j.Status == "failed" || j.Status == "expired" {
		return j, nil
	}
	if x.hub.relay == nil {
		return nil, creativeIssue("媒体服务暂不可用")
	}
	h := x.hub.relay
	in := mediahub.ForwardInput{MediadBaseURL: h.cfg.MediadBaseURL, RelaySecret: h.cfg.RelaySecret, UserID: p.UserID, KeyID: j.key, GroupID: j.group, ClientQuery: "status", ResultFormat: "state"}
	if j.Task == "" {
		if j.Status == "submitting" && time.Since(j.Created) < time.Minute {
			return j, nil
		}
		j.Status = "acceptance_unknown"
		j.Poll = 30
		if j.key == 0 {
			j.Status = "failed"
			j.Poll = 0
			x.persist(ctx, p, j)
			return j, nil
		}
		scope, _ := json.Marshal([]string{fmt.Sprint(p.UserID), fmt.Sprint(j.key), fmt.Sprint(j.group), j.schema, creativeID(p.GrantID, j.Operation)})
		recovered, err := mediahub.ForwardTaskStatus(ctx, h.client, in, fmt.Sprintf("lookup-%x", sha256.Sum256(scope)))
		if err != nil || recovered.StatusCode != 200 {
			return j, nil
		}
		j.Task = gjson.GetBytes(recovered.Body, "task_id").String()
		if j.Task == "" {
			return j, nil
		}
		j.Status = "processing"
		x.persist(ctx, p, j)
	}
	files, err := x.hub.links.List(ctx, p.UserID, j.Task)
	if err != nil {
		return nil, err
	}
	before := j.Status
	if len(files) > 0 {
		sort.Slice(files, func(i, k int) bool { return files[i].FileID < files[k].FileID })
		j.Status = "completed"
		j.Poll = 0
		for _, f := range files {
			if f.DeletedAt == nil {
				j.Outputs = append(j.Outputs, gin.H{"asset_id": f.ID, "mime_type": f.ContentType, "download_url": f.DownloadURL})
			}
		}
		if len(j.Outputs) == 0 {
			j.Status = "expired"
		}
		err = x.db.QueryRowContext(ctx, `SELECT actual_cost FROM usage_logs WHERE user_id=$1 AND api_key_id=$2 AND request_id=$3 LIMIT 1`, p.UserID, j.key, "media_task_settle:"+j.Task).Scan(&j.Actual)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	} else {
		r, err := mediahub.ForwardTaskStatus(ctx, h.client, in, j.Task)
		if err != nil {
			return nil, err
		}
		j.Poll = 3
		switch r.StatusCode {
		case 429:
			return j, nil
		case 410:
			j.Status = "expired"
			j.Poll = 0
		case 200:
			switch gjson.GetBytes(r.Body, "status").String() {
			case "failed":
				j.Status = "failed"
				j.Poll = 0
			case "succeeded":
				j.Status = "settling"
			case "recovery_required", "interrupted":
				j.Status = "acceptance_unknown"
				j.Poll = 30
			default:
				j.Status = "processing"
			}
		default:
			return nil, creativeIssue("暂时无法查询原任务，请稍后重查，不要重新生成")
		}
	}
	if j.Status != before {
		x.persist(ctx, p, j)
	}
	return j, nil
}
