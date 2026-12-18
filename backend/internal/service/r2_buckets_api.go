package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type R2Bucket struct {
	Reserved     int64    `json:"reserved_bytes"`
	Name         string   `json:"name"`
	Location     string   `json:"location"`
	Jurisdiction string   `json:"jurisdiction"`
	StorageClass string   `json:"storage_class"`
	CreatedAt    string   `json:"creation_date"`
	Usage        *R2Usage `json:"usage"`
}

type R2Usage struct {
	MeasuredAt string `json:"measured_at"`
	Payload    uint64 `json:"payload_bytes"`
	Metadata   uint64 `json:"metadata_bytes"`
	Objects    uint64 `json:"objects"`
	Uploads    uint64 `json:"uploads"`
}

var (
	errR2API       = infraerrors.New(http.StatusBadGateway, "R2_API", "无法读取 Cloudflare 数据，请稍后刷新")
	errR2Access    = infraerrors.BadRequest("R2_ACCESS", "请检查账号 ID、API 令牌和 R2 读取权限")
	errR2Analytics = infraerrors.BadRequest("R2_ANALYTICS", "暂时无法读取分桶统计")
)

func (s *R2BucketService) request(req *http.Request, token string, out any) error {
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.client.Do(req)
	if err != nil {
		return errR2API
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		if json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out) != nil {
			return errR2API
		}
		return nil
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusBadRequest, http.StatusNotFound:
		if req.Method == http.MethodPost {
			return errR2Analytics
		}
		return errR2Access
	case http.StatusTooManyRequests:
		return infraerrors.TooManyRequests("R2_LIMIT", "Cloudflare 请求过于频繁，请稍后刷新")
	default:
		return errR2API
	}
}

func (s *R2BucketService) listBuckets(ctx context.Context, id, token, jurisdiction string) ([]R2Bucket, error) {
	endpoint := s.apiURL + "/accounts/" + id + "/r2/buckets?per_page=1000"
	buckets := make([]R2Bucket, 0)
	cursor := ""
	for {
		address := endpoint
		if cursor != "" {
			address += "&cursor=" + url.QueryEscape(cursor)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("cf-r2-jurisdiction", jurisdiction)
		var page struct {
			Success bool
			Result  struct{ Buckets []R2Bucket }
			Info    struct{ Cursor string } `json:"result_info"`
		}
		if err := s.request(req, token, &page); err != nil {
			return nil, err
		}
		if !page.Success {
			return nil, errR2Access
		}
		if page.Result.Buckets == nil {
			return nil, errR2API
		}
		for _, bucket := range page.Result.Buckets {
			bucket.Jurisdiction = jurisdiction
			buckets = append(buckets, bucket)
		}
		if page.Info.Cursor == "" {
			return buckets, nil
		}
		if page.Info.Cursor == cursor {
			return nil, errR2API
		}
		cursor = page.Info.Cursor
	}
}

// Storage is a series of snapshots. Keep the newest point per bucket, never sum across time.
const r2UsageQuery = `query Storage($accountTag:string!, $start:Time!, $end:Time!) {
 viewer { accounts(filter:{accountTag:$accountTag}) {
  usage:r2StorageAdaptiveGroups(limit:10000, filter:{datetime_geq:$start,datetime_leq:$end},orderBy:[datetime_DESC]) {
   dimensions { bucketName datetime }
   max { payload_bytes:payloadSize metadata_bytes:metadataSize objects:objectCount uploads:uploadCount }
  }
 } }
}`

type r2Sample struct {
	Dimensions struct{ BucketName, Datetime string }
	Max        *R2Usage
}

func (s *R2BucketService) usage(ctx context.Context, id, token string) (map[string]*R2Usage, error) {
	now := time.Now().UTC()
	body, err := json.Marshal(map[string]any{"query": r2UsageQuery, "variables": map[string]string{
		"accountTag": id, "start": now.Add(-24 * time.Hour).Format(time.RFC3339), "end": now.Format(time.RFC3339),
	}})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.apiURL+"/graphql", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	var result struct {
		Errors []json.RawMessage
		Data   struct {
			Viewer struct{ Accounts []struct{ Usage []r2Sample } }
		}
	}
	if err := s.request(req, token, &result); err != nil {
		return nil, err
	}
	accounts := result.Data.Viewer.Accounts
	if len(result.Errors) > 0 || len(accounts) != 1 || accounts[0].Usage == nil {
		return nil, errR2Analytics
	}
	latest := make(map[string]*R2Usage)
	for _, sample := range accounts[0].Usage {
		key := sample.Dimensions.BucketName
		if latest[key] == nil && sample.Max != nil {
			sample.Max.MeasuredAt = sample.Dimensions.Datetime
			latest[key] = sample.Max
		}
	}
	return latest, nil
}

// The R2 admin token may list buckets without access to GraphQL Analytics.
// The REST endpoint only reports account totals, across both storage classes.
func (s *R2BucketService) accountUsage(ctx context.Context, id, token string) (*R2Usage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.apiURL+"/accounts/"+id+"/r2/metrics", nil)
	if err != nil {
		return nil, err
	}
	type counts struct {
		Payload  *uint64 `json:"payloadSize"`
		Metadata uint64  `json:"metadataSize"`
		Objects  uint64  `json:"objects"`
	}
	type storageClass struct{ Published, Uploaded *counts }
	var result struct {
		Success bool
		Result  struct{ Standard, InfrequentAccess storageClass }
	}
	total := &R2Usage{MeasuredAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if err := s.request(req, token, &result); err != nil {
		return nil, err
	}
	if !result.Success || (result.Result.Standard.Published == nil && result.Result.InfrequentAccess.Published == nil) {
		return nil, errR2API
	}
	for _, class := range []storageClass{result.Result.Standard, result.Result.InfrequentAccess} {
		for _, group := range []*counts{class.Published, class.Uploaded} {
			if group == nil {
				continue
			}
			if group.Payload == nil {
				return nil, errR2API
			}
			total.Payload += *group.Payload
			total.Metadata += group.Metadata
		}
		if class.Published != nil {
			total.Objects += class.Published.Objects
		}
		if class.Uploaded != nil {
			total.Uploads += class.Uploaded.Objects
		}
	}
	return total, nil
}

func (s *R2BucketService) fetch(ctx context.Context, id, token string) (R2Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	buckets, err := s.listBuckets(ctx, id, token, "default")
	if err != nil {
		return R2Snapshot{}, err
	}
	// A new account can have no buckets, or only jurisdiction-specific ones.
	unavailable := map[string]bool{}
	for _, region := range []string{"eu", "us", "fedramp", "fedramp-high"} {
		more, err := s.listBuckets(ctx, id, token, region)
		if err == errR2Access {
			unavailable[region] = true
			continue
		}
		if err != nil {
			return R2Snapshot{}, err
		}
		buckets = append(buckets, more...)
	}
	snap := R2Snapshot{Buckets: buckets}
	if len(buckets) == 0 {
		return snap, nil
	}
	analyticsCtx, stop := context.WithTimeout(ctx, 8*time.Second)
	latest, err := s.usage(analyticsCtx, id, token)
	stop()
	if err != nil || len(latest) == 0 {
		// Listing validates the token. Missing statistics must not prevent saving.
		total, err := s.accountUsage(ctx, id, token)
		if err == nil {
			if len(buckets) == 1 {
				buckets[0].Usage = total
			} else {
				snap.AccountUsage = total
			}
		}
		return snap, nil
	}
	// An inaccessible jurisdiction with recorded usage cannot be skipped safely.
	for key := range latest {
		if region, _, ok := strings.Cut(key, "_"); ok && unavailable[region] {
			return R2Snapshot{}, errR2Access
		}
	}
	for i, b := range buckets {
		key := b.Name
		if b.Jurisdiction != "default" {
			key = b.Jurisdiction + "_" + key
		}
		buckets[i].Usage = latest[key]
	}
	return snap, nil
}
