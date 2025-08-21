package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Sifr-Dev/Gravity/api/v1alpha1"
)

func TestSampleParsesPrometheusResponses(t *testing.T) {
	// Values returned by kind: error rate 0.25, p99 812ms, 400 requests.
	responses := []string{
		`{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1700000000,"0.25"]}]}}`,
		`{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1700000000,"812.4"]}]}}`,
		`{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1700000000,"400"]}]}}`,
	}

	var gotQueries []string
	idx := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		gotQueries = append(gotQueries, r.URL.Query().Get("query"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(responses[idx]))
		if idx < len(responses)-1 {
			idx++
		}
	}))
	defer srv.Close()

	src := NewPrometheus(srv.URL, v1alpha1.QueryTemplates{}, 2*time.Second)
	got, err := src.Sample(context.Background(), Query{
		Namespace: "default", App: "sample", Track: "canary", Window: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if got.ErrorRate != 0.25 {
		t.Errorf("ErrorRate = %v, want 0.25", got.ErrorRate)
	}
	if got.LatencyP99Ms != 812.4 {
		t.Errorf("LatencyP99Ms = %v, want 812.4", got.LatencyP99Ms)
	}
	if got.Requests != 400 {
		t.Errorf("Requests = %v, want 400", got.Requests)
	}

	// The rendered queries must scope on the track label and the window.
	for i, q := range gotQueries {
		if !strings.Contains(q, `track="canary"`) {
			t.Errorf("query %d missing track selector: %s", i, q)
		}
		if !strings.Contains(q, "[30s]") {
			t.Errorf("query %d missing 30s window: %s", i, q)
		}
		if !strings.Contains(q, `namespace="default"`) {
			t.Errorf("query %d missing namespace selector: %s", i, q)
		}
	}
}

func TestSampleEmptyResultIsZero(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	}))
	defer srv.Close()

	src := NewPrometheus(srv.URL, v1alpha1.QueryTemplates{}, time.Second)
	got, err := src.Sample(context.Background(), Query{Namespace: "n", App: "a", Track: "canary", Window: time.Minute})
	if err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if got != (Result{}) {
		t.Fatalf("expected zero result, got %+v", got)
	}
}

func TestSampleReportsUpstreamErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad gateway"))
	}))
	defer srv.Close()

	src := NewPrometheus(srv.URL, v1alpha1.QueryTemplates{}, time.Second)
	if _, err := src.Sample(context.Background(), Query{Window: time.Minute}); err == nil {
		t.Fatal("expected an error for a 502 response")
	}
}

func TestCustomQueryTemplates(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Query().Get("query"))
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	}))
	defer srv.Close()

	src := NewPrometheus(srv.URL, v1alpha1.QueryTemplates{
		ErrorRate:  `sum(rate(custom_errors{app="{{.App}}"}[{{.Window}}]))`,
		LatencyP99: `1`,
		Requests:   `2`,
	}, time.Second)
	if _, err := src.Sample(context.Background(), Query{App: "checkout", Window: 45 * time.Second}); err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 queries, got %d: %v", len(got), got)
	}
	if !strings.Contains(got[0], `app="checkout"`) || !strings.Contains(got[0], "[45s]") {
		t.Fatalf("custom template not expanded: %s", got[0])
	}
}

func TestInvalidQueryTemplateFails(t *testing.T) {
	src := NewPrometheus("http://127.0.0.1:1", v1alpha1.QueryTemplates{ErrorRate: "{{.Missing"}, time.Second)
	if _, err := src.Sample(context.Background(), Query{Window: time.Minute}); err == nil {
		t.Fatal("expected a template error")
	}
}
