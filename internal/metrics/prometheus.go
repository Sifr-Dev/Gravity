// Package metrics queries a Prometheus-compatible backend for the signals
// Gravity uses to gate a release.
package metrics

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/Sifr-Dev/Gravity/api/v1alpha1"
)

// Query identifies the workload and window to measure.
type Query struct {
	Namespace string
	App       string
	Track     string
	Window    time.Duration
}

// Result is one aggregated sample.
type Result struct {
	ErrorRate    float64
	LatencyP99Ms float64
	Requests     float64
}

// Source produces samples for SLO evaluation.
type Source interface {
	Sample(ctx context.Context, q Query) (Result, error)
}

// DefaultPromQL is used when spec.slo.queries does not override a gate.
const (
	DefaultErrorRateQuery = `sum(rate(gravity_http_requests_total{namespace="{{.Namespace}}",gravity_app="{{.App}}",track="{{.Track}}",code=~"5.."}[{{.Window}}])) / clamp_min(sum(rate(gravity_http_requests_total{namespace="{{.Namespace}}",gravity_app="{{.App}}",track="{{.Track}}"}[{{.Window}}])), 0.000001)`

	DefaultLatencyP99Query = `histogram_quantile(0.99, sum(rate(gravity_http_request_duration_seconds_bucket{namespace="{{.Namespace}}",gravity_app="{{.App}}",track="{{.Track}}"}[{{.Window}}])) by (le)) * 1000`

	DefaultRequestsQuery = `sum(increase(gravity_http_requests_total{namespace="{{.Namespace}}",gravity_app="{{.App}}",track="{{.Track}}"}[{{.Window}}]))`
)

// Prometheus is a Source backed by the Prometheus HTTP API.
type Prometheus struct {
	Endpoint string
	Client   *http.Client
	Queries  v1alpha1.QueryTemplates
}

// NewPrometheus returns a Source. A zero timeout is replaced with 10s.
func NewPrometheus(endpoint string, queries v1alpha1.QueryTemplates, timeout time.Duration) *Prometheus {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Prometheus{
		Endpoint: strings.TrimRight(endpoint, "/"),
		Client:   &http.Client{Timeout: timeout},
		Queries:  queries,
	}
}

func (p *Prometheus) templateFor(kind string) string {
	switch kind {
	case "errorRate":
		if p.Queries.ErrorRate != "" {
			return p.Queries.ErrorRate
		}
		return DefaultErrorRateQuery
	case "latencyP99":
		if p.Queries.LatencyP99 != "" {
			return p.Queries.LatencyP99
		}
		return DefaultLatencyP99Query
	default:
		if p.Queries.Requests != "" {
			return p.Queries.Requests
		}
		return DefaultRequestsQuery
	}
}

// Sample queries the three gates. A missing series is reported as zero, which
// the controller treats as inconclusive until MinRequests is reached.
func (p *Prometheus) Sample(ctx context.Context, q Query) (Result, error) {
	var out Result
	data := map[string]string{
		"Namespace": q.Namespace,
		"App":       q.App,
		"Track":     q.Track,
		"Window":    durationExpr(q.Window),
	}

	queries := []struct {
		kind   string
		target *float64
	}{
		{"errorRate", &out.ErrorRate},
		{"latencyP99", &out.LatencyP99Ms},
		{"requests", &out.Requests},
	}

	for _, item := range queries {
		expr, err := render(p.templateFor(item.kind), data)
		if err != nil {
			return out, fmt.Errorf("render %s query: %w", item.kind, err)
		}
		value, err := p.query(ctx, expr)
		if err != nil {
			return out, fmt.Errorf("%s query: %w", item.kind, err)
		}
		if math.IsNaN(value) || math.IsInf(value, 0) {
			value = 0
		}
		*item.target = value
	}
	return out, nil
}

func durationExpr(d time.Duration) string {
	seconds := int64(d / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	return strconv.FormatInt(seconds, 10) + "s"
}

func render(tpl string, data map[string]string) (string, error) {
	t, err := template.New("query").Option("missingkey=error").Parse(tpl)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

type promResponse struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Data   struct {
		ResultType string       `json:"resultType"`
		Result     []promSeries `json:"result"`
	} `json:"data"`
}

type promSeries struct {
	Metric map[string]string `json:"metric"`
	Value  promValue         `json:"value"`
}

type promValue [2]json.RawMessage

func (v promValue) Float() (float64, error) {
	if len(v) < 2 {
		return 0, fmt.Errorf("malformed value")
	}
	var s string
	if err := json.Unmarshal(v[1], &s); err == nil {
		return strconv.ParseFloat(s, 64)
	}
	var f float64
	if err := json.Unmarshal(v[1], &f); err != nil {
		return 0, err
	}
	return f, nil
}

func (p *Prometheus) query(ctx context.Context, expr string) (float64, error) {
	u, err := url.Parse(p.Endpoint + "/api/v1/query")
	if err != nil {
		return 0, err
	}
	params := url.Values{}
	params.Set("query", expr)
	u.RawQuery = params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := p.Client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("prometheus returned %s: %s", resp.Status, truncate(string(body), 300))
	}
	var parsed promResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return 0, fmt.Errorf("decode response: %w", err)
	}
	if parsed.Status != "success" {
		return 0, fmt.Errorf("prometheus error: %s", parsed.Error)
	}
	if len(parsed.Data.Result) == 0 {
		return 0, nil
	}
	if len(parsed.Data.Result) > 1 {
		return 0, fmt.Errorf("query returned %d series, expected a single aggregate", len(parsed.Data.Result))
	}
	return parsed.Data.Result[0].Value.Float()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
