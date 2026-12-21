package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
)

const admissionField = "quality_admission_id"

type QualityCandidate struct {
	q.Admission
	URL, Key              string
	Concurrency, Priority int
	RateMultiplier        float64
}

type qualityAdmin interface {
	GetGroup(context.Context, int64) (*Group, error)
	CreateAccount(context.Context, *CreateAccountInput) (*Account, error)
}

func (b *QualityBridge) Admit(ctx context.Context, admin qualityAdmin, c QualityCandidate) (string, error) {
	c.Name = strings.TrimSpace(c.Name)
	c.URL = strings.TrimRight(strings.TrimSpace(c.URL), "/")
	c.Key = strings.TrimSpace(c.Key)
	if c.Group <= 0 || c.Name == "" || len(c.Name) > 100 || c.Key == "" || strings.ContainsAny(c.Key, " \t\n\r") || c.Concurrency < 1 || c.Priority < 1 || c.RateMultiplier < 0 || strings.Contains(c.Model, "*") {
		return "", errors.New("请核对名称、单个密钥、模型、并发、优先级和倍率")
	}
	if err := q.CheckURL(c.URL); err != nil {
		return "", err
	}
	group, err := admin.GetGroup(ctx, c.Group)
	if err != nil || group == nil || !group.IsActive() || group.Platform != PlatformOpenAI {
		return "", errors.New("请选择可用的 OpenAI 分组")
	}
	select {
	case b.admissions <- struct{}{}:
	default:
		return "", errors.New("已有三项入组检测运行中")
	}
	identity := struct {
		group    int64
		url, key string
	}{c.Group, strings.TrimSuffix(c.URL, "/v1"), c.Key}
	if _, busy := b.checking.LoadOrStore(identity, true); busy {
		<-b.admissions
		return "", errors.New("该账号正在检测，请勿重复提交")
	}
	release := func() { b.checking.Delete(identity); <-b.admissions }
	started := false
	defer func() {
		if !started {
			release()
		}
	}()
	members, err := b.repo.ListByGroup(ctx, c.Group)
	if err != nil {
		return "", errors.New("无法核对分组账号")
	}
	for i := range members {
		a := &members[i]
		if a.Type == AccountTypeAPIKey && a.GetOpenAIProtocolAPIKey() == c.Key && strings.TrimSuffix(strings.TrimRight(a.GetOpenAIBaseURL(), "/"), "/v1") == identity.url {
			return "", errors.New("此账号已在目标分组，请使用复测")
		}
	}
	d, err := b.iq.GetDetectionModels(ctx)
	if err != nil || len(d.CandyPrompt) > 32768 || strings.TrimSpace(d.CandyPrompt) == "" || strings.TrimSpace(d.CandyAnswer) == "" {
		return "", errors.New("请检查智商检测服务的糖果题目和答案")
	}
	var j q.Job
	if err = b.call(ctx, "admit", c.Admission, &j); err != nil {
		return "", err
	}
	started = true
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer release()
		in := q.Input{Job: j, URL: c.URL, Key: c.Key, Prompt: d.CandyPrompt, Answer: d.CandyAnswer}
		r := q.Probe(b.ctx, in)
		if err := b.completeAdmission(b.ctx, admin, c, r); err != nil {
			slog.Warn("quality admission incomplete", "job", j.ID, "error", err)
		}
	}()
	return j.ID, nil
}

func (b *QualityBridge) completeAdmission(ctx context.Context, admin qualityAdmin, c QualityCandidate, r q.Result) error {
	var passed bool
	if err := b.call(ctx, "check", r, &passed); err != nil || !passed {
		return err
	}
	confirmation := q.Enrollment{ID: r.ID}
	writeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	account, err := admin.CreateAccount(writeCtx, &CreateAccountInput{
		Name: c.Name, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": c.Key, "base_url": c.URL, "model_mapping": map[string]any{c.Model: c.Model}},
		Extra:       map[string]any{admissionField: r.ID}, GroupIDs: []int64{c.Group}, atomicGroups: true,
		Concurrency: c.Concurrency, Priority: c.Priority, RateMultiplier: &c.RateMultiplier,
	})
	if err == nil {
		confirmation.Account = account.ID
	}
	return b.call(ctx, "join", confirmation, nil)
}
