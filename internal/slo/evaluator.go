// Package slo evaluates observed metrics against release gates.
package slo

import (
	"fmt"
	"strings"
)

// Observation is a snapshot of workload health for one version.
type Observation struct {
	ErrorRate    float64
	LatencyP99Ms float64
	Requests     float64
}

// Thresholds are the gates a release must satisfy.
type Thresholds struct {
	ErrorRate    float64
	LatencyP99Ms float64
	MinRequests  float64
}

// Decision is the result of a gate evaluation.
type Decision struct {
	// Evaluable is false when the sample lacks enough traffic to be
	// trusted. An inconclusive sample is neither a pass nor a breach.
	Evaluable bool
	// Passed is true only when every gate is within its threshold.
	Passed bool
	// Message explains the decision; it is copied into status.lastAnalysis.
	Message string
}

// Evaluate compares an observation with the configured thresholds.
func Evaluate(obs Observation, th Thresholds) Decision {
	if obs.Requests < th.MinRequests {
		return Decision{
			Evaluable: false,
			Passed:    false,
			Message: fmt.Sprintf(
				"insufficient traffic: %.0f requests in window, need at least %.0f",
				obs.Requests, th.MinRequests),
		}
	}

	var reasons []string
	if obs.ErrorRate > th.ErrorRate {
		reasons = append(reasons, fmt.Sprintf(
			"error rate %.4f exceeds threshold %.4f", obs.ErrorRate, th.ErrorRate))
	}
	if obs.LatencyP99Ms > th.LatencyP99Ms {
		reasons = append(reasons, fmt.Sprintf(
			"p99 latency %.1fms exceeds threshold %.1fms", obs.LatencyP99Ms, th.LatencyP99Ms))
	}
	if len(reasons) > 0 {
		return Decision{
			Evaluable: true,
			Passed:    false,
			Message:   "SLO breach: " + strings.Join(reasons, "; "),
		}
	}
	return Decision{
		Evaluable: true,
		Passed:    true,
		Message: fmt.Sprintf(
			"within SLO: error rate %.4f <= %.4f, p99 %.1fms <= %.1fms over %.0f requests",
			obs.ErrorRate, th.ErrorRate, obs.LatencyP99Ms, th.LatencyP99Ms, obs.Requests),
	}
}
