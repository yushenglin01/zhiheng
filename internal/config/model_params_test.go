package config

import "testing"

func TestModelParams(t *testing.T) {
	v, high, zero := 0.25, 1.2, 0.0
	p := ModelService{Protocol: "anthropic", OutputLimit: 1200, ContextLimit: 4096}
	for _, bad := range []Generation{{MaxOutput: 15}, {MaxOutput: 1201}, {Temperature: &high}, {TopP: &zero}, {TopP: &v, Temperature: &v}} {
		if bad.ValidFor(p) {
			t.Errorf("invalid tuning %+v", bad)
		}
	}
	if !(Generation{MaxOutput: 1200, Temperature: &zero}).ValidFor(p) {
		t.Error("zero temperature")
	}
	for _, svc := range []ModelService{{Protocol: "public"}, {Concurrency: -1}, {Price: &Tariff{Input: -1}}, {Modalities: []string{"shell"}}, {ContextLimit: 256}} {
		svc.Name = "test"
		svc.Endpoint = "https://private/v1"
		if (Services{Models: map[string]ModelService{"test": svc}}).validateProviders() == nil {
			t.Errorf("invalid policy %+v", svc)
		}
	}
}
