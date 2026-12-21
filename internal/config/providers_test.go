package config

import "testing"

func TestOutputPolicy(t *testing.T) {
	for _, n := range []int64{-1, 0, 1606, 1000000000000, 1000000000001} {
		s := Services{Models: map[string]ModelService{"office": {Endpoint: "https://test.corp/v1", Name: "writer", DailyOutputTokens: n}}}
		e := s.validateProviders()
		if (e == nil) != (n >= 0 && n <= 1000000000000) {
			t.Fatalf("output policy %d: %v", n, e)
		}
	}
}
