package agent

import (
	"strings"
	"unicode/utf8"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

// ContextCost follows the same conservative units as the transport, including
// the output reservation and binary attachments. The endpoint remains final.
func ContextCost(in ChatInput, service config.ModelService) (int, error) {
	messages, err := chatMessages(in)
	if err != nil {
		return 0, err
	}
	n := Limit(service, ChatTokens, true)
	for _, m := range messages {
		n += len(m.Content) + 8
	}
	for _, f := range in.Files {
		n += 1024 + len(f.Data)/64
	}
	return n, nil
}

func fitsWindow(in ChatInput, services []config.ModelService, percent int) (bool, error) {
	for _, s := range services {
		cost, e := ContextCost(in, s)
		if e != nil {
			return false, e
		}
		cap := s.ContextLimit
		if cap == 0 {
			cap = 128000
		}
		if cost > cap*percent/100 {
			return false, nil
		}
	}
	return true, nil
}

type Earlier struct {
	Through int64  `json:"through"`
	Turns   int    `json:"turns"`
	Text    string `json:"text"`
}
type TimelineTurn struct {
	ID int64
	Turn
}

func excerpt(s string, n int) string {
	v := strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(v) <= n {
		return v
	}
	runes := []rune(v)
	return string(runes[:n*2/3]) + "…" + string(runes[len(runes)-n/3:])
}

// Always retain the initial constraints and the latest corrections. Keep
// extracts local: compression cannot disclose a thread to another service.
func summarize(turns []TimelineTurn, old Earlier) (Earlier, bool) {
	end := len(turns)
	next := Earlier{Through: turns[end-1].ID, Turns: end}
	l := []string{"初始问题 · " + excerpt(turns[0].Question, 480), "初始答复 · " + excerpt(turns[0].Answer, 160)}
	start := 1
	reuse := old.Turns > 0 && old.Turns <= end && old.Through == turns[old.Turns-1].ID && old.Text != ""
	if reuse {
		l = strings.Split(old.Text, "\n")
		start = old.Turns
	}
	// Only the last few complete pairs can fit. Never split a UTF-8 sequence.
	for i := max(start, end-8); i < end; i++ {
		t := turns[i]
		l = append(l, "问 · "+excerpt(t.Question, 180)+" 答 · "+excerpt(t.Answer, 120))
	}
	if len(l) > 10 {
		l = append(l[:2:2], l[len(l)-8:]...)
	}
	next.Text = strings.Join(l, "\n")
	return next, reuse
}

// Window folds history before the provider's hard limit. Large user messages
// may consume the soft allowance alone. In that case retain a smaller digest
// inside the hard limit or fail explicitly instead of silently dropping scope.
func Window(in *ChatInput, services []config.ModelService, turns []TimelineTurn, old Earlier) (Earlier, bool, error) {
	var empty Earlier
	if len(turns) == 0 {
		return empty, false, nil
	}
	if len(services) == 0 {
		return empty, false, core.Conflict
	}
	limit := 75
	if fit, err := fitsWindow(*in, services, limit); err != nil {
		return empty, false, err
	} else if !fit {
		limit = 100
	}
	for keep := min(6, len(turns)); keep >= 0; keep-- {
		in.History = nil
		in.Digest = ""
		split := len(turns) - keep
		for _, t := range turns[split:] {
			in.History = append(in.History, t.Turn)
		}
		cache := empty
		reused := false
		if split > 0 {
			cache, reused = summarize(turns[:split], old)
			in.Digest = cache.Text
		}
		if fit, err := fitsWindow(*in, services, limit); err != nil {
			return empty, false, err
		} else if fit {
			return cache, reused, nil
		}
		if split == 0 {
			continue
		}
		for _, n := range []int{1200, 600, 300, 160, 80} {
			if utf8.RuneCountInString(cache.Text) <= n {
				continue
			}
			in.Digest = excerpt(cache.Text, n)
			if fit, err := fitsWindow(*in, services, limit); err != nil {
				return empty, false, err
			} else if fit {
				return cache, reused, nil
			}
		}
		if keep == 0 {
			for _, n := range []int{1200, 600, 300, 160, 80} {
				in.Digest = excerpt(cache.Text, n)
				if fit, err := fitsWindow(*in, services, 100); err != nil {
					return empty, false, err
				} else if fit {
					return cache, reused, nil
				}
			}
		}
	}
	return empty, false, core.Bad("当前问题或附件过长，无法保留对话范围，请缩短或新开会话")
}
