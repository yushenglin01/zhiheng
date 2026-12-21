package editorial

import (
	"strings"
	"testing"
)

func TestDesign(t *testing.T) {
	const base = `{"name":"交接","layout":"bulletin","theme":"pine","sections":["反馈","事实"]}`
	v, e := ParseDesign("```json\n" + base + "\n```")
	if e != nil || v.Theme != "pine" {
		t.Fatal(v, e)
	}
	for _, s := range []string{base + "{}", strings.Replace(base, "反馈", "<b>", 1), strings.Replace(base, "反馈", "事实", 1), strings.Replace(base, "pine", "css", 1), strings.Replace(base, "{", `{"script":"run",`, 1)} {
		if _, e := ParseDesign(s); e == nil {
			t.Fatal(s)
		}
	}
}
func TestRecheck(t *testing.T) {
	s := Story{Body: "值得一提的是，今天由财务组复核账单，明天运营组集中登记异常情况。\n下周三复查结果。\n下周三复查结果。"}
	v := s.Check(nil, nil)
	if v.Score != 76 || len(v.Signals) != 2 {
		t.Fatal(v)
	}
	s.Body, _ = s.Suggest("polish", "", Preferences{}, nil)
	if w := s.Check(nil, nil); w.Score != 100 || len(w.Signals) != 0 {
		t.Fatal(w)
	}
	s.Body = "足够短"
	if w := s.Check(nil, nil); w.Score >= v.Score || len(w.Blocks) == 0 {
		t.Fatal(w)
	}
}
