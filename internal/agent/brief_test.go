package agent

import (
	"strings"
	"testing"
)

func TestReadingCitations(t *testing.T) {
	hits := []Hit{
		BriefHit(21, 3, "第一个", "说明。[[成本]] 中的 ROI 是一项比值。#结算", "ROI"),
		BriefHit(24, 1, "第二个", "【成本】。"+strings.Repeat("日报", 240)+"ROI 不是直接相加。#结算", "ROI"),
		BriefHit(32, 7, "第三个", "没有提到该指标。", "ROI"),
	}
	values, links := Readings("ROI", hits)
	if len(values) != 3 || len(links) != 3 || !values[0].Matched || !values[1].Matched || values[2].Matched {
		t.Fatal(values, links)
	}
	for i, v := range values {
		if v.Citation != i+1 || !strings.Contains(hits[i].Content, v.Quote) || len([]rune(v.Quote)) > 380 {
			t.Fatal(v)
		}
	}
	for _, v := range links {
		if len(v.References) != 2 || v.References[0] != 1 || v.References[1] != 2 {
			t.Fatal(v)
		}
	}
}
