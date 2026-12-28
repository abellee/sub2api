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
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type creativeAttemptKey struct{}
type creativeAttempt struct {
	sent, unavailable, rejected bool
	references                  map[string]mediahub.CreativeReference
}

func (assets creativeAssets) referenceMetadata() map[string]mediahub.CreativeReference {
	refs := make(map[string]mediahub.CreativeReference, len(assets))
	for _, src := range assets {
		hash := sha256.Sum256([]byte(src.link))
		refs[fmt.Sprintf("%x", hash[:16])] = mediahub.CreativeReference{MIME: src.mime, Size: src.size}
	}
	return refs
}

type creativeJob struct {
	Details             gin.H     `json:"details,omitempty"`
	Error               string    `json:"error,omitempty"`
	Alias               string    `json:"group,omitempty"`
	Operation           string    `json:"operation_id"`
	Task                string    `json:"task_id,omitempty"`
	Kind                string    `json:"kind,omitempty"`
	Model               string    `json:"model,omitempty"`
	Spec                string    `json:"spec,omitempty"`
	Status              string    `json:"status"`
	Progress            *float64  `json:"progress,omitempty"`
	Created             time.Time `json:"created_at"`
	Poll                int       `json:"poll_after_seconds,omitempty"`
	Outputs             []gin.H   `json:"outputs,omitempty"`
	Actual              *float64  `json:"actual_cost,omitempty"`
	fingerprint, schema string
	key, group, account int64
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

const jobSelect = `SELECT operation_id,coalesce(task_id,''),kind,model,spec,status,created_at,fingerprint,coalesce(schema_id,''),coalesce(key_id,0),coalesce(group_id,0),group_alias,error_message FROM `
const jobWhere = ` WHERE grant_id=$1 AND user_id=$2 `
const taskLookup = jobSelect + "creative_mcp_task_lookup" + jobWhere

func scanJob(row interface{ Scan(...any) error }) (creativeJob, error) {
	var j creativeJob
	err := row.Scan(&j.Operation, &j.Task, &j.Kind, &j.Model, &j.Spec, &j.Status, &j.Created, &j.fingerprint, &j.schema, &j.key, &j.group, &j.Alias, &j.Error)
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
func (x *Creative) generate(ctx context.Context, p *service.MCPPrincipal, user *service.User, a creation.Input, rule creation.Rule, groups []*service.Group, cfg creation.Config, hash string) (result any, err error) {
	// Filter each actual model before claiming an operation. Never silently drop
	// a request feature on a backup route.
	type route struct {
		group  *service.Group
		limits creation.Limits
	}
	var routes []route
	for i, g := range groups {
		in := a
		in.Model = rule.ModelFor(g.ID)
		l := creativeProfile(cfg, g, in.Model, creation.IsVideo(rule.Kind))
		if err := l.Check(in); err != nil {
			if i == 0 {
				return nil, creativeIssue(err.Error())
			}
			continue
		}
		routes = append(routes, route{g, l})
	}
	var assets creativeAssets
	if len(routes) > 0 {
		var err error
		assets, err = x.resolveMedia(ctx, p, a, routes[0].limits)
		if err != nil {
			return nil, err
		}
		if err := assets.check(a, routes[0].limits); err != nil {
			return nil, err
		}
	}
	j := creativeJob{Operation: a.Operation, Kind: rule.Kind, Model: a.Model, Spec: a.Spec(), Created: time.Now(), Status: "submitting", Poll: 3}
	// Claim the operation before any gateway dispatch. Neither a timeout nor a configuration change releases this claim.
	res, err := x.db.ExecContext(ctx, `INSERT INTO creative_mcp_jobs(grant_id,user_id,operation_id,fingerprint,kind,model,spec,config_version) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, p.GrantID, p.UserID, j.Operation, hash, j.Kind, j.Model, j.Spec, cfg.Version)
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
	defer func() {
		if issue, ok := err.(creativeIssue); ok && j.Status == "failed" {
			j.Error = string(issue)
		}
		x.persist(ctx, p, j)
	}()
	references := assets.referenceMetadata()
	reason := creativeIssue("没有可用的媒体账号")
	for i, r := range routes {
		g := r.group
		a.Model = rule.ModelFor(g.ID)
		if i > 0 && assets.check(a, r.limits) != nil {
			continue
		}
		path, body := creativePayload(g.Platform, j.Kind, a, assets, r.limits)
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
		attempt := &creativeAttempt{references: references}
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
			if a.Size == "8K" {
				reason = "当前没有可用的 8K 生图账号"
			}
			j.Status = "failed"
			continue
		}
		if !attempt.sent || attempt.rejected {
			j.Status = "failed"
			if rec.Code >= 400 && gjson.ValidBytes(rec.Body.Bytes()) {
				if msg := mediaTaskErrorMessage(rec.Body.Bytes()); msg != "" {
					return nil, creativeIssue(creativeSensitive.ReplaceAllString(msg, "[redacted]"))
				}
			}
			if rec.Code == 402 {
				return nil, creativeIssue("余额不足")
			}
			return nil, creativeIssue("网关未允许本次生成，请检查模型、规格或额度")
		}
		if rec.Code == 202 || rec.Code == 200 {
			for _, field := range []string{"id", "task_id", "request_id"} {
				if id := gjson.GetBytes(rec.Body.Bytes(), field).String(); id != "" {
					j.Task = id
					break
				}
			}
			if j.Task != "" {
				j.Status = "processing"
			}
		}
		if j.Status == "acceptance_unknown" {
			x.reportUnknown(ctx, p.UserID, j)
		}
		return j, nil
	}
	return nil, reason
}
func (x *Creative) persist(ctx context.Context, p *service.MCPPrincipal, j creativeJob) {
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := x.saveJob(save, p.GrantID, j); err != nil {
		log.Printf("[creative] saving job: %v", err)
	}
}

func (x *Creative) saveJob(ctx context.Context, grant string, j creativeJob) error {
	const update = ` SET task_id=coalesce(task_id,nullif($3,'')),status=$4`
	// A verified success can follow manual recovery of a previously failed task.
	const where = ` WHERE grant_id=$1 AND operation_id=$2 AND
		(status NOT IN ('completed','failed','expired') OR (status='failed' AND $4='completed' AND task_id=$3))`
	updated, err := x.db.ExecContext(ctx, "UPDATE creative_mcp_jobs"+update+",error_message=$5"+where, grant, j.Operation, j.Task, j.Status, j.Error)
	if err != nil {
		return err
	}
	if n, _ := updated.RowsAffected(); n == 0 {
		_, err = x.db.ExecContext(ctx, "UPDATE creative_mcp_receipts"+update+where, grant, j.Operation, j.Task, j.Status)
	}
	return err
}

func creativeLookupKey(uid, key, group int64, schema, grant, operation string) string {
	scope, _ := json.Marshal([]string{fmt.Sprint(uid), fmt.Sprint(key), fmt.Sprint(group), schema, creativeID(grant, operation)})
	return fmt.Sprintf("%x", sha256.Sum256(scope))
}

// A fast callback can arrive before the gateway saves the task ID. Operation IDs
// are grant-scoped, so match that case using the relay's original lookup key.
func (x *Creative) finishJob(ctx context.Context, req mediahub.SettleRequest, failure *service.OpsInsertErrorLogInput) error {
	rows, err := x.db.QueryContext(ctx, `SELECT grant_id,coalesce(task_id,''),coalesce(schema_id,'')
		FROM creative_mcp_task_lookup
		WHERE user_id=$1 AND key_id=$2 AND group_id=$3 AND operation_id=$4
		AND grant_id IN (SELECT id FROM mcp_oauth_grants WHERE user_id=$1)
		AND (task_id=$5 OR task_id IS NULL)`, req.UserID, req.APIKeyID, req.GroupID, req.CreativeOperation, req.TaskID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var grant, task, schema string
		if err := rows.Scan(&grant, &task, &schema); err != nil {
			return err
		}
		if task == "" && req.CreativeLookup != creativeLookupKey(req.UserID, req.APIKeyID, req.GroupID, schema, grant, req.CreativeOperation) {
			continue
		}
		if err := rows.Close(); err != nil {
			return err
		}
		j := creativeJob{Task: req.TaskID, Operation: req.CreativeOperation, Status: "completed"}
		if failure != nil {
			j.Status, j.Error = "failed", failure.ErrorMessage
		}
		return x.saveJob(ctx, grant, j)
	}
	return rows.Err()
}

func (x *Creative) task(ctx context.Context, p *service.MCPPrincipal, a creation.Input) (any, error) {
	j, err := x.lookup(ctx, p, a)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, creativeIssue("创作任务不存在")
	}
	if err != nil {
		return nil, err
	}
	if j.Status == "expired" || j.Status == "failed" && j.Error != "" {
		return j, nil
	}
	// Older jobs and compact receipts have no saved message.
	if j.Status == "failed" && (j.Task == "" || x.hub.relay == nil) {
		j.Error = creativeFailureFallback
		return j, nil
	}
	if x.hub.relay == nil {
		return nil, creativeIssue("媒体服务暂不可用")
	}
	h := x.hub.relay
	in := mediahub.ForwardInput{MediadBaseURL: h.cfg.MediadBaseURL, RelaySecret: h.cfg.RelaySecret, UserID: p.UserID, KeyID: j.key, GroupID: j.group, ClientQuery: "status", ResultFormat: "state"}
	if j.Status == "failed" {
		j.Error = h.creativeTaskMessage(ctx, in, j.Task, nil)
		return j, nil
	}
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
		key := creativeLookupKey(p.UserID, j.key, j.group, j.schema, p.GrantID, j.Operation)
		recovered, err := mediahub.ForwardTaskStatus(ctx, h.client, in, "lookup-"+key)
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
		j.Progress = new(100.0)
		j.Poll = 0
		for _, f := range files {
			if f.DeletedAt == nil {
				out := gin.H{"asset_id": f.ID, "mime_type": f.ContentType, "download_url": f.DownloadURL, "size_bytes": f.SizeBytes}
				j.Outputs = append(j.Outputs, out)
			}
		}
		if len(j.Outputs) == 0 {
			j.Status = "expired"
		}
		if j.Status == "completed" && (a.Metadata || creation.IsVideo(j.Kind) || strings.Contains(j.schema, "gemini") || strings.HasPrefix(j.Model, "gemini-")) {
			j.Details = creativeDetails(ctx, h, in, j)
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
			if retry, e := strconv.Atoi(r.Header.Get("Retry-After")); e == nil && retry > 0 {
				j.Poll = retry
			}
			return j, nil
		case 410:
			j.Status = "expired"
			j.Poll = 0
		case 200:
			if progress := gjson.GetBytes(r.Body, "progress"); progress.Type == gjson.Number {
				j.Progress = new(progress.Num)
			}
			switch gjson.GetBytes(r.Body, "status").String() {
			case "failed":
				j.Error = h.creativeTaskMessage(ctx, in, j.Task, r.Body)
				j.Status = "failed"
				j.Poll = 0
			case "succeeded":
				j.Status = "settling"
			case "recovery_required", "interrupted":
				j.account = mediaTaskAccount(r.Header)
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
		if j.Status == "acceptance_unknown" {
			x.reportUnknown(ctx, p.UserID, j)
		}
		x.persist(ctx, p, j)
	}
	if j.Status == "acceptance_unknown" {
		j.Error = "任务受理状态待核实，请保留编号，不要重新提交"
	}
	return j, nil
}
