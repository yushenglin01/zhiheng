package server

import (
	"slices"
	"time"

	"zhiheng/internal/analytics"
	"zhiheng/internal/config"
)

type sourceThresholds struct {
	WarnHours int `json:"warnHours"`
	StopHours int `json:"stopHours"`
}

func (p sourceThresholds) valid() bool {
	return p.WarnHours >= 0 && p.WarnHours <= 8760 && (p.StopHours == 0 || p.WarnHours > 0 && p.StopHours >= p.WarnHours && p.StopHours <= 8760)
}

type sourceDelay struct {
	Name    string `json:"name"`
	To      string `json:"to"`
	Hours   int    `json:"hours"`
	Blocked bool   `json:"blocked,omitempty"`
}

// Daily data is expected after its business day ends in Shanghai. An
// unconfigured source has no SLA, even if a snapshot is many days old.
func sourceDelays(ss []analytics.Source, now time.Time) []sourceDelay {
	var delays []sourceDelay
	for _, s := range ss {
		if s.Lookup || s.WarnHours == 0 {
			continue
		}
		day, err := time.ParseInLocation(time.DateOnly, s.To, config.Shanghai)
		if err != nil {
			continue
		} // Only validated publication dates enter a bound plan.
		hours := int(now.Sub(day.AddDate(0, 0, 1)) / time.Hour)
		if hours >= s.WarnHours {
			delays = append(delays, sourceDelay{Name: s.Name, To: s.To, Hours: hours, Blocked: s.StopHours > 0 && hours >= s.StopHours})
		}
	}
	return delays
}

func (v analysisView) holdDispatch(now time.Time) bool {
	return v.Rolling && slices.ContainsFunc(sourceDelays(v.Sources, now), func(d sourceDelay) bool { return d.Blocked })
}
