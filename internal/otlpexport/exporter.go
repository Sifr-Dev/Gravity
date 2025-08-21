// Package otlpexport implements an OpenTelemetry SpanExporter that speaks
// OTLP/HTTP with JSON encoding. The official exporter pulls in gRPC and a
// protobuf runtime; Gravity's demo only needs HTTP, and the OTel Collector's
// otlp receiver accepts JSON on the same endpoint.
package otlpexport

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Exporter posts finished spans to an OTLP/HTTP endpoint.
type Exporter struct {
	// Endpoint is the full traces URL, for example
	// http://gravity-otel-collector:4318/v1/traces
	Endpoint string
	Client   *http.Client
}

// New returns an exporter with a 5s timeout.
func New(endpoint string) *Exporter {
	return &Exporter{
		Endpoint: endpoint,
		Client:   &http.Client{Timeout: 5 * time.Second},
	}
}

// ExportSpans implements sdktrace.SpanExporter.
func (e *Exporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	if len(spans) == 0 {
		return nil
	}
	payload := payloadFor(spans)
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal otlp payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("collector returned %s", resp.Status)
	}
	return nil
}

// Shutdown implements sdktrace.SpanExporter.
func (e *Exporter) Shutdown(context.Context) error { return nil }

type otlpPayload struct {
	ResourceSpans []resourceSpans `json:"resourceSpans"`
}

type resourceSpans struct {
	Resource   otlpResource `json:"resource"`
	ScopeSpans []scopeSpans `json:"scopeSpans"`
}

type otlpResource struct {
	Attributes []otlpKeyValue `json:"attributes,omitempty"`
}

type scopeSpans struct {
	Scope otlpScope  `json:"scope"`
	Spans []otlpSpan `json:"spans"`
}

type otlpScope struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

type otlpSpan struct {
	TraceID           string         `json:"traceId"`
	SpanID            string         `json:"spanId"`
	ParentSpanID      string         `json:"parentSpanId,omitempty"`
	Name              string         `json:"name"`
	Kind              int            `json:"kind"`
	StartTimeUnixNano string         `json:"startTimeUnixNano"`
	EndTimeUnixNano   string         `json:"endTimeUnixNano"`
	Attributes        []otlpKeyValue `json:"attributes,omitempty"`
	Status            otlpStatus     `json:"status"`
}

type otlpStatus struct {
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

type otlpKeyValue struct {
	Key   string    `json:"key"`
	Value otlpValue `json:"value"`
}

type otlpValue struct {
	StringValue *string  `json:"stringValue,omitempty"`
	BoolValue   *bool    `json:"boolValue,omitempty"`
	IntValue    *string  `json:"intValue,omitempty"`
	DoubleValue *float64 `json:"doubleValue,omitempty"`
}

func payloadFor(spans []sdktrace.ReadOnlySpan) otlpPayload {
	byScope := map[otlpScope][]otlpSpan{}
	var order []otlpScope
	var resourceAttrs []otlpKeyValue

	for _, span := range spans {
		if len(resourceAttrs) == 0 && span.Resource() != nil {
			for _, kv := range span.Resource().Attributes() {
				resourceAttrs = append(resourceAttrs, toKeyValue(kv))
			}
		}
		scope := otlpScope{Name: span.InstrumentationScope().Name, Version: span.InstrumentationScope().Version}
		if _, seen := byScope[scope]; !seen {
			order = append(order, scope)
		}
		byScope[scope] = append(byScope[scope], toSpan(span))
	}

	out := make([]scopeSpans, 0, len(order))
	for _, scope := range order {
		out = append(out, scopeSpans{Scope: scope, Spans: byScope[scope]})
	}
	return otlpPayload{
		ResourceSpans: []resourceSpans{{
			Resource:   otlpResource{Attributes: resourceAttrs},
			ScopeSpans: out,
		}},
	}
}

func toSpan(span sdktrace.ReadOnlySpan) otlpSpan {
	sc := span.SpanContext()
	traceID := sc.TraceID()
	spanID := sc.SpanID()
	out := otlpSpan{
		TraceID:           hex.EncodeToString(traceID[:]),
		SpanID:            hex.EncodeToString(spanID[:]),
		Name:              span.Name(),
		Kind:              int(span.SpanKind()),
		StartTimeUnixNano: strconv.FormatInt(span.StartTime().UnixNano(), 10),
		EndTimeUnixNano:   strconv.FormatInt(span.EndTime().UnixNano(), 10),
	}
	if parent := span.Parent(); parent.IsValid() {
		parentID := parent.SpanID()
		out.ParentSpanID = hex.EncodeToString(parentID[:])
	}
	for _, kv := range span.Attributes() {
		out.Attributes = append(out.Attributes, toKeyValue(kv))
	}
	status := span.Status()
	switch status.Code {
	case codes.Error:
		out.Status = otlpStatus{Code: 2, Message: status.Description}
	case codes.Ok:
		out.Status = otlpStatus{Code: 1, Message: status.Description}
	default:
		out.Status = otlpStatus{Code: 0}
	}
	return out
}

func toKeyValue(kv attribute.KeyValue) otlpKeyValue {
	out := otlpKeyValue{Key: string(kv.Key)}
	switch kv.Value.Type() {
	case attribute.BOOL:
		v := kv.Value.AsBool()
		out.Value.BoolValue = &v
	case attribute.INT64:
		v := strconv.FormatInt(kv.Value.AsInt64(), 10)
		out.Value.IntValue = &v
	case attribute.FLOAT64:
		v := kv.Value.AsFloat64()
		out.Value.DoubleValue = &v
	default:
		v := kv.Value.Emit()
		out.Value.StringValue = &v
	}
	return out
}
