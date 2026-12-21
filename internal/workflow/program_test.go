package workflow

import (
	"strings"
	"testing"
	"time"
	"zhiheng/internal/core"
)

func TestReviewBarrier(t *testing.T) {
	s := example()
	s.Recipients = nil
	s.Nodes = s.Nodes[:4]
	s.Nodes[3].Needs = []string{"spend"}
	s.Nodes[0].Needs = []string{"review", "roi"}
	if s.Validate() == nil {
		t.Fatal("review would park another running step")
	}
	s.Nodes[3].Needs = []string{"join"}
	s.Nodes[0].Needs = []string{"spend", "roi"}
	s.Nodes = append(s.Nodes, Node{Name: "判断", Key: "check", Kind: "condition", Needs: []string{"spend"}, Expression: "true"})
	s.Nodes[2].Needs = []string{"check"}
	s.Nodes[2].Branch = "yes"
	if s.Validate() == nil {
		t.Fatal("review must not be conditional")
	}
	s.Nodes = append(s.Nodes, Node{Name: "其他", Key: "other", Kind: "compose", Needs: []string{"check"}, Branch: "no", Template: "其他"})
	s.Nodes[0].Needs = append(s.Nodes[0].Needs, "other")
	if e := s.Validate(); e != nil {
		t.Fatal(e)
	}
}
func TestFinitePlan(t *testing.T) {
	spec := Spec{Name: "迭代", Inputs: []Parameter{{Key: "region", Name: "区域", Type: "choice", Choices: []string{"华东", "华南"}, Default: "华东"}}, Nodes: []Node{{Kind: "agent", Name: "检索", Key: "read", AgentID: 4, SkillID: 3, Each: []string{"价格", "渠道", "产品"}, Serial: true, Question: "{{inputs.region}} {{item}}"}, {Kind: "compose", Name: "摘要", Key: "report", Needs: []string{"read"}, Template: "{{input}}"}}}
	prog, e := spec.Compile()
	if e != nil || len(prog.Nodes) != 5 || prog.Nodes[2].Needs[0] != "read__2" || prog.Nodes[3].Kind != "merge" {
		t.Fatal(e, prog)
	}
	vals, e := prog.Bind(map[string]string{"region": "华南"})
	if e != nil {
		t.Fatal(e)
	}
	if s, e := prog.Nodes[1].Task(vals); s != "华南 渠道" || e != nil {
		t.Fatal(s, e)
	}
	if _, e := prog.Bind(map[string]string{"region": "其他"}); e == nil {
		t.Error("invalid choice")
	}
	if _, e := prog.Bind(map[string]string{"different": "text"}); e == nil {
		t.Error("undeclared")
	}
	spec.Nodes[0].Each = []string{"a", "b", "a"}
	if spec.Validate() == nil {
		t.Fatal("duplicate expansion")
	}
}
func TestProgramExpressions(t *testing.T) {
	env := Context{Values: map[string]string{"enabled": "true", "minimum": "25"}, Spec: Spec{Inputs: []Parameter{{Key: "enabled", Type: "bool"}, {Key: "minimum", Type: "number"}}}, At: time.Now(), Outputs: map[string]Value{"daily": {Text: "Daily \"x\"", Total: core.Row{"sales": float64(50)}}}}
	n := Node{Kind: "condition", Needs: []string{"daily"}, Expression: "inputs.enabled && outputs.daily.total.sales >= inputs.minimum + 12"}
	if ok, e := env.Condition(n); !ok || e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{"1", "1 / 0 > 2", "os.Getenv(\"test\") == \"\"", "inputs.hidden == 1", "outputs.other.text == \"\"", "inputs.enabled > 1", "inputs.enabled && false || exec()"} {
		n.Expression = bad
		if _, e := env.Condition(n); e == nil {
			t.Error(bad)
		}
	}
	n.Kind = "compose"
	n.JSON = true
	n.Template = `{"value":{{outputs.daily.total.sales}},"text":{{input|lower|toJson}}}`
	s, e := env.Compose(n)
	if e != nil || !strings.Contains(s, "daily") {
		t.Fatal(s, e)
	}
	n.Template = "{{outputs.other.text}}"
	if _, e := env.Compose(n); e == nil {
		t.Error("unreachable data")
	}
}
