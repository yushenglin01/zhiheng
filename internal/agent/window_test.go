package agent

import (
	"strings"
	"testing"
	"unicode/utf8"
	"zhiheng/internal/config"
)

func TestRollingWindowAndLimits(t *testing.T) {
	services := []config.ModelService{{ContextLimit: 64000}}
	in := ChatInput{Message: "比较上月"}
	first := "2026 年六月 · 华东运营 · 净回款"
	timeline := []TimelineTurn{{1, Turn{first, "收到"}}}
	var cache Earlier
	for i := 2; i <= 100; i++ {
		q := in
		v, reuse, e := Window(&q, services, timeline, cache)
		if e != nil || len(q.History) != min(i-1, 6) || v.Turns != max(0, i-7) || reuse != (i > 8) || i > 7 && !strings.Contains(q.Digest, first) {
			t.Fatalf("turn=%d cache=%+v reuse=%v err=%v", i, v, reuse, e)
		}
		if len(v.Text) > 12000 {
			t.Fatal("cache was not bounded")
		}
		cache = v
		timeline = append(timeline, TimelineTurn{int64(i), Turn{"修正" + strings.Repeat("数", 150), "已确认"}})
	}
	cache.Through++
	if _, reused, _ := Window(&in, services, timeline, cache); reused {
		t.Fatal("reused a cache from a different branch")
	}
}
func TestWindowReservesCurrentAndFallback(t *testing.T) {
	in := ChatInput{Message: "再问", Files: []Attachment{{MIME: "image/png", Data: []byte("a")}}}
	services := []config.ModelService{{ContextLimit: 128000}, {ContextLimit: 5600}}
	v := []TimelineTurn{{1, Turn{"组织范围", strings.Repeat("财务", 950)}}, {2, Turn{"第二轮", "回复"}}}
	c, _, e := Window(&in, services, v, Earlier{})
	cost, err := ContextCost(in, services[1])
	if e != nil || err != nil || cost > 4200 || c.Turns != 1 || !utf8.ValidString(in.Digest) || !strings.Contains(in.Digest, "组织范围") {
		t.Fatal(e, err, c.Turns, cost)
	}
	tiny := ChatInput{Message: strings.Repeat("x", 4700)}
	if _, _, e := Window(&tiny, services, v, Earlier{}); e == nil {
		t.Fatal("dropped scope silently")
	}
}
