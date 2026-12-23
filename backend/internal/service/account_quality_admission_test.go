package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/stretchr/testify/require"
)

type admissionAdminStub struct {
	AccountRepository
	created []*CreateAccountInput
}

func (a *admissionAdminStub) ListByGroup(context.Context, int64) ([]Account, error) {
	var out []Account
	for _, in := range a.created {
		out = append(out, Account{Platform: in.Platform, Type: in.Type, Credentials: in.Credentials})
	}
	return out, nil
}

func (*admissionAdminStub) GetGroup(context.Context, int64) (*Group, error) {
	return &Group{ID: 2, Platform: PlatformOpenAI, Status: StatusActive}, nil
}
func (a *admissionAdminStub) CreateAccount(_ context.Context, in *CreateAccountInput) (*Account, error) {
	a.created = append(a.created, in)
	return &Account{ID: 99}, nil
}

type admissionDetector struct{}

func (admissionDetector) BuiltAt() string { return "test-bank" }
func (admissionDetector) Analyze(outputs []lmfpd.Output, strict bool) (*lmfpd.Analysis, error) {
	prob := 0.96
	return &lmfpd.Analysis{Decision: "scored", UsedOutputs: len(outputs), Probability: &prob, Results: []lmfpd.AnalysisResult{{Model: "sample", Probability: &prob}}}, nil
}

func TestQualityAdmissionEndToEnd(t *testing.T) {
	ctx := context.Background()
	token := strings.Repeat("a", 32)
	server, err := q.Open(ctx, ":memory:", token, "")
	require.NoError(t, err)
	defer server.Close()
	api := httptest.NewServer(server)
	defer api.Close()
	iq := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"candy_prompt":"candy-question","candy_answer":"42"}`)
	}))
	defer iq.Close()
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		answer := "rain"
		if bytes.Contains(data, []byte("candy-question")) {
			answer = "<final_answer>42</final_answer>"
			if r.Header.Get("Authorization") == "Bearer wrong-secret" {
				answer = "<final_answer>43</final_answer>"
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":%q}\n\n", answer)
		w.(http.Flusher).Flush()
		time.Sleep(8 * time.Millisecond)
		fmt.Fprintln(w, `data: {"type":"response.completed","response":{"model":"sample","usage":{"input_tokens":300,"output_tokens":1,"input_tokens_details":{"cached_tokens":300}}}}`)
	}))
	defer upstream.Close()
	oldLoader := q.LoadDubias
	q.LoadDubias = func(context.Context) (q.DubiasDetector, error) { return admissionDetector{}, nil }
	t.Cleanup(func() { q.LoadDubias = oldLoader })
	prev := q.Client
	q.Client = upstream.Client()
	defer func() { q.Client = prev }()
	b := QualityBridge{ctx: ctx, url: api.URL, token: token, admissions: make(chan struct{}, 3), iq: &IQDetectService{baseURL: iq.URL, client: iq.Client()}}
	p := q.DefaultPlan()
	p.Group, p.Model, p.Enabled, p.Delay, p.Hold = 2, "sample", true, 0, 1
	cfg := q.Defaults()
	cfg.Plans = []q.Plan{p}
	data, _ := json.Marshal(cfg)
	res, err := b.Do(ctx, "PUT", q.Prefix+"config", bytes.NewReader(data))
	require.NoError(t, err)
	res.Body.Close()
	require.Equal(t, 200, res.StatusCode)
	admin := &admissionAdminStub{}
	b.repo = admin
	c := QualityCandidate{Admission: q.Admission{Revision: 1, Target: q.Target{Point: q.Point{Group: 2, Model: p.Model, Protocol: p.Protocol}, Name: "unit"}}, URL: upstream.URL, Priority: 1, Concurrency: 1, RateMultiplier: 1}
	for i, key := range []string{"wrong-secret", "right-secret"} {
		c.Key = key
		id, err := b.Admit(ctx, admin, c)
		require.NoError(t, err)
		_, duplicateErr := b.Admit(ctx, admin, c)
		require.ErrorContains(t, duplicateErr, "重复提交")
		b.wg.Wait()
		res, err = b.Do(ctx, "GET", q.Prefix+"state", nil)
		require.NoError(t, err)
		raw, err := io.ReadAll(res.Body)
		res.Body.Close()
		require.NoError(t, err)
		require.NotContains(t, string(raw), key)
		require.NotContains(t, string(raw), "candy-question")
		var state struct {
			Data struct {
				Results []q.Result
				Rows    []q.Row
			}
		}
		require.NoError(t, json.Unmarshal(raw, &state))
		r := state.Data.Results[0]
		require.Equal(t, id, r.ID)
		require.Len(t, r.Turns, 3)
		require.Equal(t, 7, r.Calls)
		require.Equal(t, "匹配", r.Dubias.Status)
		require.Len(t, admin.created, i, r.AdmissionNote)
		if i == 0 {
			require.Equal(t, "rejected", r.Admission)
			continue
		}
		require.Equal(t, "joined", r.Admission)
		require.Equal(t, []int64{2}, admin.created[0].GroupIDs)
		require.True(t, admin.created[0].atomicGroups)
		require.Equal(t, key, admin.created[0].Credentials["api_key"])
		require.NotNil(t, state.Data.Rows[0].Trial)
	}
	_, err = b.Admit(ctx, admin, c)
	require.ErrorContains(t, err, "已在目标分组")
}
