package effects

import (
	"errors"
	"time"
)

var itemTimeZone = time.FixedZone("Asia/Shanghai", 8*60*60)

type ItemTimeWindow struct {
	Mode      string `json:"mode"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
	StartDate string `json:"start_date,omitempty"`
	EndDate   string `json:"end_date,omitempty"`
}

func (w ItemTimeWindow) Validate() error {
	invalid := errors.New("道具起效时间无效")
	for _, value := range []string{w.StartTime, w.EndTime} {
		parsed, err := time.Parse("15:04", value)
		if err != nil || parsed.Format("15:04") != value {
			return invalid
		}
	}
	validDate := func(value string) bool {
		parsed, err := time.Parse("2006-01-02", value)
		return err == nil && parsed.Format("2006-01-02") == value
	}
	switch w.Mode {
	case "daily":
		if w.StartDate != "" || w.EndDate != "" {
			return invalid
		}
	case "date":
		if !validDate(w.StartDate) || w.EndDate != "" {
			return invalid
		}
	case "date_range":
		if !validDate(w.StartDate) || !validDate(w.EndDate) || w.StartDate > w.EndDate {
			return invalid
		}
	default:
		return invalid
	}
	return nil
}

func (w ItemTimeWindow) Matches(at time.Time) bool {
	if at.IsZero() || w.Validate() != nil {
		return false
	}
	local := at.In(itemTimeZone)
	clock := local.Format("15:04")
	anchor := local
	if w.StartTime < w.EndTime {
		if clock < w.StartTime || clock >= w.EndTime {
			return false
		}
	} else {
		// Overnight windows belong to the date they start on; equal clocks mean 24 hours.
		if clock < w.EndTime {
			anchor = local.AddDate(0, 0, -1)
		} else if clock < w.StartTime {
			return false
		}
	}
	day := anchor.Format("2006-01-02")
	switch w.Mode {
	case "daily":
		return true
	case "date":
		return day == w.StartDate
	case "date_range":
		return day >= w.StartDate && day <= w.EndDate
	}
	return false
}
