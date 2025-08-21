package slo

import (
	"strings"
	"testing"
)

func TestEvaluate(t *testing.T) {
	th := Thresholds{ErrorRate: 0.05, LatencyP99Ms: 500, MinRequests: 20}

	tests := []struct {
		name          string
		obs           Observation
		wantEvaluable bool
		wantPassed    bool
		wantContains  string
	}{
		{
			name:          "healthy sample passes",
			obs:           Observation{ErrorRate: 0.001, LatencyP99Ms: 120, Requests: 100},
			wantEvaluable: true,
			wantPassed:    true,
			wantContains:  "within SLO",
		},
		{
			name:          "error rate breach",
			obs:           Observation{ErrorRate: 0.42, LatencyP99Ms: 100, Requests: 100},
			wantEvaluable: true,
			wantPassed:    false,
			wantContains:  "error rate 0.4200 exceeds threshold 0.0500",
		},
		{
			name:          "latency breach",
			obs:           Observation{ErrorRate: 0.0, LatencyP99Ms: 912, Requests: 100},
			wantEvaluable: true,
			wantPassed:    false,
			wantContains:  "p99 latency 912.0ms exceeds threshold 500.0ms",
		},
		{
			name:          "both gates breached",
			obs:           Observation{ErrorRate: 1, LatencyP99Ms: 1500, Requests: 100},
			wantEvaluable: true,
			wantPassed:    false,
			wantContains:  "SLO breach",
		},
		{
			name:          "exactly at threshold passes",
			obs:           Observation{ErrorRate: 0.05, LatencyP99Ms: 500, Requests: 20},
			wantEvaluable: true,
			wantPassed:    true,
			wantContains:  "within SLO",
		},
		{
			name:          "insufficient traffic is inconclusive",
			obs:           Observation{ErrorRate: 1, LatencyP99Ms: 9000, Requests: 3},
			wantEvaluable: false,
			wantPassed:    false,
			wantContains:  "insufficient traffic",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Evaluate(tc.obs, th)
			if got.Evaluable != tc.wantEvaluable {
				t.Fatalf("Evaluable = %v, want %v (message %q)", got.Evaluable, tc.wantEvaluable, got.Message)
			}
			if got.Passed != tc.wantPassed {
				t.Fatalf("Passed = %v, want %v (message %q)", got.Passed, tc.wantPassed, got.Message)
			}
			if !strings.Contains(got.Message, tc.wantContains) {
				t.Fatalf("Message %q does not contain %q", got.Message, tc.wantContains)
			}
		})
	}
}
