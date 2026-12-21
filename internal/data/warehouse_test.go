package data

import (
	"encoding/csv"
	"strings"
	"testing"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func TestSafeAnalyticsRead(t *testing.T) {
	for _, engine := range []string{"mysql", "mariadb", "clickhouse"} {
		target := config.PGTarget{Host: "warehouse", Port: 3306, Database: "sales", Engine: engine}
		x := Input{Kind: engine, Schema: "sales", Table: "daily", Fields: []string{"日期", "收入"}}
		stmt, e := extractSQL(target, x)
		if e != nil || !strings.HasPrefix(stmt, "SELECT ") || !strings.HasSuffix(stmt, " LIMIT 150001") {
			t.Fatal(stmt, e)
		}
		for _, v := range []string{"daily;", "other.daily", "a,b", "currentUser()", "a\nb", "*", "数字 总额"} {
			x.Table = v
			if _, e := extractSQL(target, x); e == nil {
				t.Error(v)
			}
		}
	}
	for grant, v := range map[string]bool{"GRANT USAGE ON *.* TO user": true, "GRANT SELECT ON sales.day TO user": true, "GRANT SELECT ON other.day TO user": false, "GRANT SELECT ON *.* TO user": false, "GRANT SELECT, INSERT ON sales.day TO user": false, "GRANT SELECT ON sales.day TO user WITH GRANT OPTION": false, "GRANT role TO user": false} {
		ok, _ := validSelectGrant(grant, "sales")
		if ok != v {
			t.Error(grant)
		}
	}
}
func TestCHPreservesPrecision(t *testing.T) {
	var b bounded
	w := csv.NewWriter(&b)
	if e := decodeCompact(strings.NewReader("[\"amt\",\"k\"]\n[1000000000000000.3150,\"a,b\"]\n"), w); e != nil {
		t.Fatal(e)
	}
	w.Flush()
	if !strings.Contains(b.String(), "1000000000000000.3150,\"a,b\"") {
		t.Fatal(b.String())
	}
	for _, raw := range []string{`["amount","value"] [1]`, `["amount","value"] [1,{}]`, `["amount","value"] [1,"a"] invalid`} {
		if decodeCompact(strings.NewReader(raw), w) == nil {
			t.Error(raw)
		}
	}
}
func TestCompatibilityOldApprovedPGTargets(t *testing.T) {
	p := config.PGTarget{Host: "source", Database: "biz", Port: 5432}
	if p.Kind() != "postgres" || core.JSON(p) != `{"host":"source","port":5432,"database":"biz","allowPlaintext":false}` {
		t.Fatal("existing connector snapshot incompatible", core.JSON(p))
	}
}
