// Command sample-app is the workload Gravity deploys in the demo. It exposes
// Prometheus metrics, a health endpoint and a fault-injection endpoint used to
// prove SLO-gated rollback.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	gravityotlp "github.com/Sifr-Dev/Gravity/internal/otlpexport"
)

// buildDefault* are overridden with -ldflags "-X main.buildDefaultErrorRate=0.9"
// to produce a deliberately faulty image for the rollback demo.
var (
	buildDefaultErrorRate = "0"
	buildDefaultLatencyMs = "0"
)

type faultState struct {
	errorRateBits atomic.Uint64
	latencyMs     atomic.Int64
}

func (f *faultState) errorRate() float64 {
	return math.Float64frombits(f.errorRateBits.Load())
}

func (f *faultState) setErrorRate(v float64) {
	f.errorRateBits.Store(math.Float64bits(v))
}

type app struct {
	name      string
	namespace string
	track     string
	version   string
	faults    faultState
	requests  *prometheus.CounterVec
	durations *prometheus.HistogramVec
	tracer    trace.Tracer
	logger    *slog.Logger
	started   time.Time
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})).With(
		"service", "gravity-sample-app",
		"track", env("GRAVITY_TRACK", "unknown"),
	)

	port := envInt("PORT", 8080)
	a := &app{
		name:      env("GRAVITY_APP", "sample"),
		namespace: env("GRAVITY_NAMESPACE", "default"),
		track:     env("GRAVITY_TRACK", "unknown"),
		version:   env("GRAVITY_VERSION", "dev"),
		logger:    logger,
		started:   time.Now(),
	}
	a.faults.setErrorRate(parseFloat(buildDefaultErrorRate))
	a.faults.latencyMs.Store(int64(parseFloat(buildDefaultLatencyMs)))
	if a.faults.errorRate() > 0 || a.faults.latencyMs.Load() > 0 {
		logger.Warn("built-in fault injection active", "error_rate", a.faults.errorRate(), "latency_ms", a.faults.latencyMs.Load())
	}

	shutdownTracing, err := setupTracing(context.Background(), a)
	if err != nil {
		logger.Warn("tracing disabled", "error", err)
	} else {
		defer shutdownTracing()
	}

	registry := prometheus.NewRegistry()
	a.requests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "gravity_http_requests_total",
		Help: "HTTP requests handled by the sample app.",
	}, []string{"gravity_app", "namespace", "track", "code"})
	a.durations = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "gravity_http_request_duration_seconds",
		Help:    "HTTP request latency in seconds.",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5},
	}, []string{"gravity_app", "namespace", "track", "code"})
	registry.MustRegister(a.requests, a.durations)

	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready\n"))
	})
	mux.HandleFunc("/inject", a.handleInject)
	mux.HandleFunc("/", a.handleRoot)

	handler := a.instrument(mux)

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("listening", "port", port, "version", a.version)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

func (a *app) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "gravity sample-app version=%s track=%s app=%s\n", a.version, a.track, a.name)
}

func (a *app) handleInject(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodDelete:
		a.faults.setErrorRate(0)
		a.faults.latencyMs.Store(0)
		a.logger.Warn("fault injection reset")
	case http.MethodPost, http.MethodPut:
		if v := r.URL.Query().Get("error_rate"); v != "" {
			rate, err := strconv.ParseFloat(v, 64)
			if err != nil || rate < 0 || rate > 1 {
				http.Error(w, "error_rate must be between 0 and 1", http.StatusBadRequest)
				return
			}
			a.faults.setErrorRate(rate)
		}
		if v := r.URL.Query().Get("latency_ms"); v != "" {
			ms, err := strconv.ParseInt(v, 10, 64)
			if err != nil || ms < 0 || ms > 60000 {
				http.Error(w, "latency_ms must be between 0 and 60000", http.StatusBadRequest)
				return
			}
			a.faults.latencyMs.Store(ms)
		}
		a.logger.Warn("fault injection updated", "error_rate", a.faults.errorRate(), "latency_ms", a.faults.latencyMs.Load())
	default:
		w.Header().Set("Allow", "GET, POST, PUT, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"app":        a.name,
		"track":      a.track,
		"version":    a.version,
		"error_rate": a.faults.errorRate(),
		"latency_ms": a.faults.latencyMs.Load(),
		"uptime_s":   int64(time.Since(a.started).Seconds()),
	})
}

// instrument records metrics and injects faults for business traffic. Health
// and scrape endpoints are never faulted so the pod stays Ready during a
// deliberate failure.
func (a *app) instrument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" || r.URL.Path == "/metrics" || r.URL.Path == "/inject" {
			next.ServeHTTP(w, r)
			return
		}

		ctx, span := a.tracer.Start(r.Context(), "handle "+r.URL.Path,
			trace.WithAttributes(
				attribute.String("gravity.app", a.name),
				attribute.String("gravity.track", a.track),
				attribute.String("gravity.version", a.version),
			))
		defer span.End()

		start := time.Now()
		if latency := a.faults.latencyMs.Load(); latency > 0 {
			select {
			case <-time.After(time.Duration(latency) * time.Millisecond):
			case <-ctx.Done():
			}
		}

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		if a.faults.errorRate() > 0 && rand.Float64() < a.faults.errorRate() {
			rec.WriteHeader(http.StatusInternalServerError)
			_, _ = rec.Write([]byte("injected failure\n"))
			span.SetAttributes(attribute.Bool("gravity.injected", true))
			span.SetStatus(codes.Error, "injected failure")
		} else {
			next.ServeHTTP(rec, r.WithContext(ctx))
		}

		elapsed := time.Since(start)
		code := strconv.Itoa(rec.status)
		a.requests.WithLabelValues(a.name, a.namespace, a.track, code).Inc()
		a.durations.WithLabelValues(a.name, a.namespace, a.track, code).Observe(elapsed.Seconds())

		a.logger.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", elapsed.Milliseconds(),
			"trace_id", span.SpanContext().TraceID().String(),
		)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.wroteHeader {
		s.status = code
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func setupTracing(ctx context.Context, a *app) (func(), error) {
	endpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	if endpoint == "" || os.Getenv("OTEL_SDK_DISABLED") == "true" {
		a.tracer = otel.Tracer("gravity-sample-app")
		return func() {}, nil
	}

	tracesURL := endpoint
	if !strings.HasSuffix(tracesURL, "/v1/traces") {
		tracesURL = strings.TrimRight(tracesURL, "/") + "/v1/traces"
	}
	exporter := gravityotlp.New(tracesURL)
	res, err := resource.New(ctx, resource.WithAttributes(
		attribute.String("service.name", "gravity-sample-app"),
		attribute.String("service.version", a.version),
		attribute.String("gravity.track", a.track),
	))
	if err != nil {
		res = resource.Default()
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	a.tracer = tp.Tracer("gravity-sample-app")
	return func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tp.Shutdown(shutdownCtx)
	}, nil
}

func parseFloat(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}
