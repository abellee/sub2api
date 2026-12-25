package qualityd

type LossPolicy struct {
	Minutes, Interval int
}

type LossRequest struct {
	Group, Through int64
	Policy         LossPolicy
}

type AccountLoss struct {
	Account, Requests         int64
	Revenue, Cost, Difference float64
}

type LossReport struct {
	LossRequest
	Failed   bool
	Accounts []AccountLoss
}

type lossCheck struct {
	request LossRequest
	report  *LossReport
}

// One read per group, even when multiple bridges sync during a rolling upgrade.
// Keep the last snapshot visible during a refresh. Retry missing or failed reads after a minute.
func (s *Server) scheduleLosses(states monitorStore, now int64) []LossRequest {
	next := make(map[int64]lossCheck)
	var due []LossRequest
	for _, v := range states {
		group, policy := v.Row.Group, v.Row.Plan.Loss
		if _, seen := next[group]; seen || policy.Interval == 0 {
			continue
		}
		check := s.losses[group]
		if check.request.Policy != policy {
			check = lossCheck{}
		}
		wait := int64(60)
		if check.report != nil && !check.report.Failed && check.report.Through == check.request.Through {
			wait = int64(policy.Interval) * 60
		}
		if check.request.Group == 0 || now >= check.request.Through+wait {
			check.request = LossRequest{Group: group, Through: now, Policy: policy}
			due = append(due, check.request)
		}
		next[group] = check
	}
	s.losses = next
	return due
}

func (s *Server) recordLosses(reports []LossReport) {
	for _, report := range reports {
		check, ok := s.losses[report.Group]
		if ok && check.request == report.LossRequest {
			check.report = &report
			s.losses[report.Group] = check
		}
	}
}

func (s *Server) lossReports() map[int64]*LossReport {
	result := make(map[int64]*LossReport)
	for _, p := range s.cfg.Monitors {
		report := s.losses[p.Group].report
		if p.Enabled && report != nil && report.Policy == p.Loss {
			result[p.Group] = report
		}
	}
	return result
}
