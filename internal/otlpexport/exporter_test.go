package otlpexport

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestExportSpansSendsOTLPJSON(t *testing.T) {
	var body []byte
	var contentType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/traces" {
			t.Errorf("path = %q, want /v1/traces", r.URL.Path)
		}
		contentType = r.Header.Get("Content-Type")
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	_, span := tp.Tracer("gravity-test").Start(context.Background(), "GET /")
	span.SetAttributes(attribute.String("gravity.track", "canary"), attribute.Int("http.status_code", 500))
	span.SetStatus(codes.Error, "injected failure")
	span.End()

	if err := New(srv.URL+"/v1/traces").ExportSpans(context.Background(), recorder.Ended()); err != nil {
		t.Fatalf("ExportSpans: %v", err)
	}
	if contentType != "application/json" {
		t.Fatalf("content type = %q", contentType)
	}

	var payload struct {
		ResourceSpans []struct {
			Resource struct {
				Attributes []struct {
					Key   string `json:"key"`
					Value struct {
						StringValue string `json:"stringValue"`
					} `json:"value"`
				} `json:"attributes"`
			} `json:"resource"`
			ScopeSpans []struct {
				Spans []struct {
					TraceID    string `json:"traceId"`
					SpanID     string `json:"spanId"`
					Name       string `json:"name"`
					StartNanos string `json:"startTimeUnixNano"`
					Status     struct {
						Code    int    `json:"code"`
						Message string `json:"message"`
					} `json:"status"`
					Attributes []struct {
						Key   string `json:"key"`
						Value struct {
							StringValue string  `json:"stringValue"`
							IntValue    *string `json:"intValue"`
						} `json:"value"`
					} `json:"attributes"`
				} `json:"spans"`
			} `json:"scopeSpans"`
		} `json:"resourceSpans"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode payload: %v\n%s", err, body)
	}
	if len(payload.ResourceSpans) != 1 {
		t.Fatalf("resourceSpans = %d", len(payload.ResourceSpans))
	}
	spans := payload.ResourceSpans[0].ScopeSpans
	if len(spans) != 1 || len(spans[0].Spans) != 1 {
		t.Fatalf("unexpected span shape: %s", body)
	}
	got := spans[0].Spans[0]
	if got.Name != "GET /" {
		t.Fatalf("span name = %q", got.Name)
	}
	if len(got.TraceID) != 32 || len(got.SpanID) != 16 {
		t.Fatalf("ids look wrong: trace=%q span=%q", got.TraceID, got.SpanID)
	}
	if got.StartNanos == "" {
		t.Fatal("startTimeUnixNano is empty")
	}
	if got.Status.Code != 2 || got.Status.Message != "injected failure" {
		t.Fatalf("status = %+v", got.Status)
	}
	var sawString, sawInt bool
	for _, a := range got.Attributes {
		if a.Key == "gravity.track" && a.Value.StringValue == "canary" {
			sawString = true
		}
		if a.Key == "http.status_code" && a.Value.IntValue != nil && *a.Value.IntValue == "500" {
			sawInt = true
		}
	}
	if !sawString || !sawInt {
		t.Fatalf("attributes not encoded correctly: %s", body)
	}
}

func TestExportSpansReportsCollectorErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	_, span := tp.Tracer("t").Start(context.Background(), "op")
	span.End()

	if err := New(srv.URL).ExportSpans(context.Background(), recorder.Ended()); err == nil {
		t.Fatal("expected an error for a 503 response")
	}
}
