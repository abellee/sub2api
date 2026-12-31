package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/model"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func creativeOpsTest(t *testing.T) (*service.OpsService, func() *service.OpsInsertErrorLogInput) {
	t.Helper()
	setupOpsErrorLogTestQueue(t, 8)
	t.Cleanup(func() { resetOpsErrorLoggerStateForTest(t) })
	repo := &ingressRejectOpsRepo{}
	ops := service.NewOpsService(repo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	return ops, func() *service.OpsInsertErrorLogInput {
		t.Helper()
		require.Len(t, opsErrorLogQueue, 1)
		flushOpsErrorLogBatch([]opsErrorLogJob{<-opsErrorLogQueue})
		require.NotEmpty(t, repo.entries)
		return repo.entries[len(repo.entries)-1]
	}
}

func TestCreativeErrorReport(t *testing.T) {
	ops, next := creativeOpsTest(t)
	secret := strings.Repeat("a", 32)
	t.Setenv("CREATIVE_MCP_SECRET", secret)
	x := &Creative{ops: ops}
	router := gin.New()
	router.POST("/internal/creative/:tool", x.Internal, func(c *gin.Context) { x.Call(c, &service.MCPPrincipal{Scope: service.MCPScopeUser, UserID: 2}) })
	post := func(key, tool, body string) int {
		req := httptest.NewRequest("POST", "/internal/creative/"+tool, strings.NewReader(body))
		req.Header.Set("X-Creative-Service", key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}
	const report = `{"tool":"media_generate_video","code":"invalid_arguments","field":"last_frame","operation_id":"operation-02","model":"sk-hidden","prompt":"secret","user_id":1,"task_id":"https://private/"}`
	require.Equal(t, 404, post("invalid", "report_error", report))
	require.Equal(t, 400, post(secret, "report_error", `{"code":"made_up"}`))
	require.Empty(t, opsErrorLogQueue)
	require.Equal(t, 204, post(secret, "report_error", report))
	e := next()
	require.Equal(t, "mcp", e.ErrorSource)
	require.Equal(t, int64(2), *e.UserID)
	require.Equal(t, "operation-02", e.ClientRequestID)
	require.Contains(t, e.ErrorMessage, "last_frame")
	require.Contains(t, e.ErrorBody, "media_generate_video")
	for _, s := range []string{"secret", "hidden", "private", "user_id"} {
		require.NotContains(t, e.ErrorBody, s)
	}
	require.Equal(t, 400, post(secret, "media_generate_image", `{"prompt":"secret","bogus":true}`))
	require.NotContains(t, next().ErrorBody, "secret")
	require.Equal(t, 400, post(secret, "media_generate_video", `{"operation_id":"operation-02"}`))
	require.Contains(t, next().ErrorMessage, "提示词")
}

func TestCreativeTransferFailureReport(t *testing.T) {
	ops, next := creativeOpsTest(t)
	x := &Creative{ops: ops}
	report := func(body string) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/api/v1/mcp/reference/cancel", strings.NewReader(body))
		x.recordTransferFailure(c, 2)
	}
	report(`{}`)
	report(`{"reason":"https://private/"}`)
	report(`{"reason":"timeout","url":"` + strings.Repeat("a", 1024) + `"}`)
	require.Empty(t, opsErrorLogQueue)
	report(`{"reason":"timeout","detail":"private"}`)
	e := next()
	require.Equal(t, int64(2), *e.UserID)
	require.Equal(t, "mcp", e.ErrorSource)
	require.Contains(t, e.ErrorBody, "upload_transfer")
	require.Contains(t, e.ErrorMessage, "超时")
	require.NotContains(t, e.ErrorBody, "private")
	report(`{"reason":"http","status":403,"url":"https://private/"}`)
	e = next()
	require.Contains(t, e.ErrorMessage, "HTTP 403")
	require.NotContains(t, e.ErrorBody, "private")
}

func TestCreativeGatewayReportsOnce(t *testing.T) {
	ops, next := creativeOpsTest(t)
	r := gin.New()
	r.Use(OpsErrorLoggerMiddleware(ops))
	r.POST("/generate", func(c *gin.Context) {
		c.JSON(400, gin.H{"error": gin.H{"message": "invalid size", "type": "invalid_request_error"}})
	})
	trace := &creativeTrace{userID: 2, report: creation.ErrorReport{Operation: "operation-02", Tool: "media_generate_image"}}
	req := httptest.NewRequest("POST", "/generate", nil)
	r.ServeHTTP(httptest.NewRecorder(), req.WithContext(context.WithValue(req.Context(), creativeTraceKey{}, trace)))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	(&Creative{ops: ops}).toolFailure(c, 2, trace, 400, "rejected", nil)
	e := next()
	require.Equal(t, "mcp", e.ErrorSource)
	require.Equal(t, int64(2), *e.UserID)
	require.Nil(t, e.ClientIP)
	require.Equal(t, "operation-02", e.ClientRequestID)
	require.Equal(t, "invalid size", e.ErrorMessage)
	r.ServeHTTP(httptest.NewRecorder(), req)
	require.NotEqual(t, "mcp", next().ErrorSource)
}

func TestCreativeRecoveryAccountIsPrivate(t *testing.T) {
	ops, next := creativeOpsTest(t)
	ctx := context.WithValue(context.Background(), creativeTraceKey{}, &creativeTrace{})
	job := creativeJob{Task: "mtask_2", account: 344, Status: "acceptance_unknown"}
	(&Creative{ops: ops}).reportUnknown(ctx, 2, job)
	entry := next()
	require.NotNil(t, entry.AccountID)
	require.Equal(t, int64(344), *entry.AccountID)
	require.NotContains(t, entry.ErrorBody, "344")
	body, err := json.Marshal(job)
	require.NoError(t, err)
	require.NotContains(t, string(body), "344")
}

func TestCreativeSignedFailureReport(t *testing.T) {
	ops, next := creativeOpsTest(t)
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	h := &MediaHubRelayHandler{oai: &OpenAIGatewayHandler{opsService: ops}, billingSink: mediahub.NoopSink{}, creative: &Creative{db: db}}
	srv := mediahub.NewSettleServer(func() string { return "cb-secret" }, &mediaHubSettleChain{h: h}, time.Minute)
	post := func(body string) {
		ts := fmt.Sprint(time.Now().Unix())
		req := httptest.NewRequest("POST", "/internal/media/settle", strings.NewReader(body))
		req.Header.Set(mediahub.HeaderTimestamp, ts)
		req.Header.Set(mediahub.HeaderSignature, mediahub.Sign("cb-secret", ts, req.Method, req.URL.Path, []byte(body)))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code, w.Body.String())
	}
	const body = `{"event":"task.completed","status":"failed","task_id":"mtask_2","creative_operation":"operation-02","inbound_endpoint":"/v1/videos/generations","user_id":"2","key_id":"4","group_id":"5","account_id":344,"response_status":400,"error_message":"invalid_image https://cdn.example/a?X-Amz-Signature=secret Bearer secret sk-secret token=secret","model":"paint"}`
	post(`{"event":"task.completed","status":"failed","task_id":"mtask_other","user_id":"2"}`)
	m.ExpectQuery("SELECT grant_id,coalesce").WithArgs(2, 4, 5, "operation-02", "mtask_2").
		WillReturnRows(sqlmock.NewRows([]string{"grant", "task", "schema"}).AddRow("grant-2", "mtask_2", "paint"))
	m.ExpectExec("UPDATE creative_mcp_jobs SET task_id").WithArgs("grant-2", "operation-02", "mtask_2", "failed", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	post(body)
	post(body)
	require.NoError(t, m.ExpectationsWereMet())
	e := next()
	require.Equal(t, "mcp", e.ErrorSource)
	require.Equal(t, "provider", e.ErrorOwner)
	require.Equal(t, "mtask_2", e.RequestID)
	require.NotNil(t, e.AccountID)
	require.Equal(t, int64(344), *e.AccountID)
	require.Equal(t, 400, *e.UpstreamStatusCode)
	require.Contains(t, *e.UpstreamErrorMessage, "invalid_image")
	require.NotContains(t, *e.UpstreamErrorMessage, "secret")
	view := service.ToUserErrorRequestDetail(&service.OpsErrorLogDetail{OpsErrorLog: service.OpsErrorLog{Source: e.ErrorSource, Message: e.ErrorMessage}, ErrorBody: e.ErrorBody, UpstreamErrorMessage: *e.UpstreamErrorMessage})
	require.True(t, view.MCPReported)
	data, err := json.Marshal(view)
	require.NoError(t, err)
	require.Contains(t, string(data), "media_generate_video")
	require.Contains(t, string(data), "invalid_image")
	require.NotContains(t, string(data), "secret")
	require.NotContains(t, string(data), "cdn.example")
	require.Nil(t, h.creativeTaskError(context.Background(), mediahub.SettleRequest{ResponseStatus: 202}).UpstreamStatusCode)
	blocked := h.creativeTaskError(context.Background(), mediahub.SettleRequest{ResponseStatus: 200, ErrorMessage: "生成的视频未通过内容安全审核"})
	require.Equal(t, 400, blocked.StatusCode)
	require.Equal(t, "client", blocked.ErrorOwner)
	require.Equal(t, 200, *blocked.UpstreamStatusCode)
	require.Equal(t, mediaSafetyMessage, blocked.ErrorMessage)
}

func TestCreativeFailureMessage(t *testing.T) {
	const reason = "非常抱歉，生成的图片可能违反了关于潜在欺诈或诈骗活动的防护限制。如果你认为此判断有误，请重试或修改提示语。"
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/relay/tasks/mtask_2" || r.Header.Get(mediahub.HeaderSignature) == "" || r.Header.Get(mediahub.HeaderUserID) != "2" || r.Header.Get(mediahub.HeaderKeyID) != "4" {
			t.Error("unexpected task or identity")
		}
		switch r.URL.Query().Get("response_format") {
		case "state":
			fmt.Fprint(w, `{"status":"failed","error_message":"upstream HTTP 400"}`)
		case "error_context":
			w.Header().Set("X-Media-Error-Status", "400")
			fmt.Fprintf(w, `{"error":{"message":%q,"type":"invalid_request_error","code":"moderation","param":null},"token":"private"}`, reason)
		default:
			t.Error("unexpected format")
		}
	}))
	defer media.Close()
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	relay := &MediaHubRelayHandler{client: media.Client(), cfg: MediaHubConfig{MediadBaseURL: media.URL, RelaySecret: "test"}}
	x := &Creative{db: db, hub: &MediaHubController{relay: relay, links: mediahub.NewResultLinkStore(db)}}
	p := &service.MCPPrincipal{UserID: 2, GrantID: "grant-2"}
	check := func(status, saved, want string) {
		t.Helper()
		m.ExpectQuery("SELECT operation_id").WithArgs(p.GrantID, 2, "mtask_2").WillReturnRows(sqlmock.NewRows([]string{"op", "task", "kind", "model", "spec", "status", "created", "hash", "schema", "key", "group", "alias", "error"}).AddRow("operation-02", "mtask_2", "image", "paint", "1K", status, time.Now(), "hash", "paint", 4, 4, "daily", saved))
		if status == "processing" {
			m.ExpectQuery("SELECT id,user_id,task_id").WithArgs(2, "mtask_2").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			m.ExpectExec("UPDATE creative_mcp_jobs SET task_id").WithArgs(p.GrantID, "operation-02", "mtask_2", "failed", want).WillReturnResult(sqlmock.NewResult(1, 1))
		}
		result, err := x.task(context.Background(), p, creation.Input{Task: "mtask_2"})
		require.NoError(t, err)
		job := result.(creativeJob)
		require.Equal(t, "failed", job.Status)
		require.Equal(t, want, job.Error)
		require.Zero(t, job.Poll)
		require.NoError(t, m.ExpectationsWereMet())
	}
	check("processing", "", reason)
	check("failed", "", reason)
	custom := "管理员指定的提示"
	relay.oai = newBodyLimitPassthroughHandler(t, &model.ErrorPassthroughRule{Enabled: true, Keywords: []string{"诈骗"}, MatchMode: model.MatchModeAny, Platforms: []string{service.PlatformOpenAI}, CustomMessage: &custom})
	check("failed", "", custom)
	check("failed", reason, reason)
	require.Equal(t, custom, relay.creativeTaskError(context.Background(), mediahub.SettleRequest{ResponseStatus: 400, ErrorMessage: reason}).ErrorMessage)
	_, fallback := relay.creativeFailure(context.Background(), 4, 502, "dial internal service", "")
	require.Equal(t, creativeFailureFallback, fallback)
}
