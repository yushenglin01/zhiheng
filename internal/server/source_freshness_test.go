package server

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"zhiheng/internal/agent"
	"zhiheng/internal/analytics"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func TestSourceFreshnessThresholds(t *testing.T) {
	for _, p := range []sourceThresholds{{0, 0}, {8, 0}, {1, 1}, {12, 8760}} {
		if !p.valid() {
			t.Errorf("invalid: %v", p)
		}
	}
	for _, p := range []sourceThresholds{{-1, 0}, {0, 1}, {7, 6}, {1, -1}, {1, 8761}, {8761, 0}} {
		if p.valid() {
			t.Errorf("accepted: %v", p)
		}
	}
	day := time.Date(2026, 12, 31, 0, 0, 0, 0, config.Shanghai)
	src := analytics.Source{To: "2026-12-30", Name: "投放", WarnHours: 8, StopHours: 12, AsOf: day.Add(48 * time.Hour)}
	lookup := src
	lookup.Lookup = true
	unchecked := analytics.Source{To: "2020-12-30"}
	v := analysisView{Rolling: true, Sources: []analytics.Source{lookup, src, unchecked}}
	for _, tc := range []struct {
		after    time.Duration
		warnings int
		held     bool
	}{
		{-time.Hour, 0, false}, {8*time.Hour - time.Second, 0, false}, {8 * time.Hour, 1, false},
		{12*time.Hour - time.Second, 1, false}, {12 * time.Hour, 1, true}, {2 * 24 * time.Hour, 1, true},
	} {
		now := day.Add(tc.after).UTC()
		delays := sourceDelays(v.Sources, now)
		if len(delays) != tc.warnings || v.holdDispatch(now) != tc.held {
			t.Fatalf("%v: %v", tc, delays)
		}
		if len(delays) > 0 && (delays[0].Name != src.Name || delays[0].Hours != int(tc.after/time.Hour)) {
			t.Fatal(delays)
		}
	}
	v.Rolling = false
	if v.holdDispatch(day.AddDate(0, 1, 0)) {
		t.Fatal("fixed dates blocked")
	}
	v.Rolling = true
	v.Sources[1].StopHours = 0
	if v.holdDispatch(day.AddDate(0, 1, 0)) {
		t.Fatal("warning alone blocked task")
	}
}

type slowBriefing struct{}

func (slowBriefing) Chat(ctx context.Context, _ agent.ChatInput) (agent.ChatOutput, error) {
	<-ctx.Done()
	return agent.ChatOutput{}, core.EngineDown
}

func TestAnalysisBudget(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=localhost dbname=unused"}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	app := &App{querySlots: make(chan struct{}, 1), queryQueue: make(chan struct{}, 1)}
	// Retry immediately after the slow model deadline.
	for _, short := range []bool{true, false} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx, cancel := context.WithCancel(t.Context())
		if short {
			var stop context.CancelFunc
			ctx, stop = context.WithTimeout(ctx, 50*time.Millisecond)
			defer stop()
		}
		original := httptest.NewRequestWithContext(ctx, "POST", "/analysis", nil)
		c.Request = original
		req := &request{Context: c, DB: db.WithContext(ctx)}
		var seen context.Context
		_, e := interactiveAnalysis(func(r *request) (any, error) {
			seen = r.Ctx()
			end, ok := seen.Deadline()
			if !ok || time.Until(end) > analysisTimeout || seen != r.DB.Statement.Context {
				t.Fatal("query and SQL must share one bounded context")
			}
			if err := app.acquire(seen); err != nil {
				t.Fatal(err)
			}
			defer app.releaseSlot()
			if short {
				report := analysisReport{Insight: analytics.Insight{Evidence: []analytics.Fact{{ID: "x", Text: "evidence"}}}}
				_, err := report.interpret(seen, slowBriefing{})
				if report.timing.model <= 0 || !errors.Is(seen.Err(), context.DeadlineExceeded) {
					t.Fatal("model did not inherit the remaining budget")
				}
				return nil, err
			}
			return "ok", nil
		})(req)
		if len(app.querySlots) != 0 || c.Request != original || req.DB.Statement.Context != ctx || seen.Err() == nil {
			t.Fatal("scope escaped handler")
		}
		if short && !errors.Is(e, context.DeadlineExceeded) || !short && e != nil {
			t.Fatal(e)
		}
		cancel()
	}
}
