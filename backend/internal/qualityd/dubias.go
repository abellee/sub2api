package qualityd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	"github.com/google/uuid"
)

const (
	dubiasCount       = 3
	dubiasInputBudget = 1024
	dubiasOutputLimit = 8192
	// Local scoring policy, not a threshold supplied by the detector.
	dubiasMinProbability = 0.80
)

// Only persist the bank's predictions. Prompts and raw model replies stay in memory.
type DubiasResult struct {
	Retry                     string `json:",omitempty"`
	Expected, Status, BuiltAt string
	Calls, Used, ExpectedRank int
	Samples                   []lmfpd.Diagnostic
	Candidates                []DubiasCandidate
}

type DubiasCandidate struct {
	Model       string
	Probability *float64
}

type DubiasDetector interface {
	Analyze([]lmfpd.Output, bool) (*lmfpd.Analysis, error)
	BuiltAt() string
}

// The gateway and qualityd each reuse their detector. The SDK refreshes its disk
// cache in the background. A failed initial download can be retried on the next run.
var dubiasBank struct {
	sync.Mutex
	detector *lmfpd.Detector
	loaded   time.Time
}

var LoadDubias = func(ctx context.Context) (DubiasDetector, error) {
	dubiasBank.Lock()
	defer dubiasBank.Unlock()
	if dubiasBank.detector != nil && time.Since(dubiasBank.loaded) < time.Hour {
		return dubiasBank.detector, nil
	}
	opts := lmfpd.LoadOptions{Cache: filepath.Join("data", "quality", "dubias", "data.bin")}
	if dir := os.Getenv("QUALITY_DUBIAS_DIR"); dir != "" {
		opts.Sources = []string{filepath.Clean(dir)}
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	d, err := lmfpd.Load(ctx, opts)
	if err != nil {
		return nil, err
	}
	dubiasBank.detector, dubiasBank.loaded = d, time.Now()
	return d, nil
}

func (r *Result) detectDubias(ctx context.Context, in Input) {
	d := &DubiasResult{Expected: in.model()}
	r.Dubias = d
	detector, err := LoadDubias(ctx)
	if err != nil {
		d.Status = "指纹库加载失败"
		return
	}
	d.BuiltAt = detector.BuiltAt()
	challenges, err := lmfpd.GenerateChallenges(dubiasCount)
	if err != nil {
		d.Status = "生成检测题失败"
		return
	}
	// Use the existing guarded transport and billing parser. Each challenge has a
	// fresh context and never contributes to latency, cache or throughput metrics.
	outputs := make([]lmfpd.Output, 0, dubiasCount)
	for i, challenge := range challenges {
		if ctx.Err() != nil {
			d.Status = "检测已停止"
			return
		}
		// Responses' max_output_tokens also counts hidden reasoning tokens. A fixed
		// cap can make a valid number sequence end with response.incomplete before
		// any visible text is returned, so Dubias requests leave the cap unset.
		attempt := func() (Turn, string) {
			turn, text := in.call(ctx, []message{{"user", challenge.Prompt}}, uuid.NewString(), 0)
			r.charge(turn, in.Job.Plan)
			d.Calls++
			return turn, text
		}
		turn, text := attempt()
		if turn.transient && in.RetryDubias && d.Retry == "" {
			select {
			case <-ctx.Done():
				d.Status = "检测已停止"
				return
			case <-time.After(time.Second):
			}
			d.Retry = fmt.Sprintf("第 %d 份因%s补试 1 次", i+1, turn.Error)
			turn, text = attempt()
		}
		if turn.Error != "" {
			d.Status = fmt.Sprintf("第 %d 份指纹请求失败，%s", i+1, turn.Error)
			if ctx.Err() != nil {
				d.Status = "检测已停止"
			}
			break
		}
		outputs = append(outputs, lmfpd.Output{Text: text, ExpectedCount: challenge.ExpectedCount})
	}
	if len(outputs) == 0 {
		return
	}
	analysis, err := detector.Analyze(outputs, false)
	if err != nil {
		if d.Status == "" {
			d.Status = "指纹分析失败"
		}
		return
	}
	d.evaluate(analysis, r.Data)
}

func (d *DubiasResult) evaluate(a *lmfpd.Analysis, data map[string]float64) {
	d.Used = a.UsedOutputs
	d.Samples = a.Diagnostics
	for i, c := range a.Results {
		if i < 3 {
			d.Candidates = append(d.Candidates, DubiasCandidate{Model: c.Model, Probability: c.Probability})
		}
		if strings.EqualFold(d.Expected, c.Model) {
			d.ExpectedRank = i + 1
		}
	}
	switch {
	case d.Status != "": // Preserve the request failure even if a partial ranking exists.
		return
	case a.Decision == "not_model":
		d.Status = "数字序列不符合模型样本特征"
	case a.Decision != "scored" || d.Used != dubiasCount:
		d.Status = "有效样本不足"
	case d.ExpectedRank == 0:
		d.Status = "目标模型未收录"
	case a.Probability == nil:
		d.Status = "没有校准概率"
	case *a.Probability < dubiasMinProbability:
		d.Status = "首选概率低于 80%"
	case d.ExpectedRank == 1:
		d.Status = "匹配"
		data["dubias"] = 100
	default:
		d.Status = "疑似不匹配"
		data["dubias"] = 0
	}
}
