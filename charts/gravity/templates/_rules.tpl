{{/*
Recording rules and alerts for the metrics Gravity actually emits:
gravity_http_requests_total, gravity_http_request_duration_seconds_bucket and
controller-runtime's reconcile metrics. Shared by the PrometheusRule CR and
the bundled local Prometheus so the two cannot drift.
*/}}
{{- define "gravity.rules" -}}
groups:
  - name: gravity.recording
    rules:
      - record: gravity:slo_error_ratio:rate5m
        expr: |
          sum by (gravity_app, track) (rate(gravity_http_requests_total{code=~"5.."}[5m]))
          /
          clamp_min(sum by (gravity_app, track) (rate(gravity_http_requests_total[5m])), 0.001)
      - record: gravity:slo_latency_p99:rate5m
        expr: |
          histogram_quantile(0.99,
            sum by (le, gravity_app, track) (rate(gravity_http_request_duration_seconds_bucket[5m]))
          )
  - name: gravity.slo
    rules:
      - alert: GravityErrorRatioHigh
        expr: gravity:slo_error_ratio:rate5m > {{ .Values.monitoring.prometheusRule.thresholds.errorRatio }}
        for: 5m
        labels:
          severity: warning
          component: gravity
        annotations:
          summary: "Error ratio above SLO for {{ "{{" }} $labels.gravity_app {{ "}}" }} ({{ "{{" }} $labels.track {{ "}}" }})"
          description: "5xx ratio is {{ "{{" }} $value | humanizePercentage {{ "}}" }}, above the {{ .Values.monitoring.prometheusRule.thresholds.errorRatio }} threshold for 5 minutes."
      - alert: GravityLatencyP99High
        expr: gravity:slo_latency_p99:rate5m > {{ .Values.monitoring.prometheusRule.thresholds.latencyP99Seconds }}
        for: 5m
        labels:
          severity: warning
          component: gravity
        annotations:
          summary: "p99 latency above SLO for {{ "{{" }} $labels.gravity_app {{ "}}" }} ({{ "{{" }} $labels.track {{ "}}" }})"
          description: "p99 latency is {{ "{{" }} $value | humanizeDuration {{ "}}" }}, above the {{ .Values.monitoring.prometheusRule.thresholds.latencyP99Seconds }}s threshold for 5 minutes."
      - alert: GravityOperatorReconcileErrors
        expr: rate(controller_runtime_reconcile_errors_total{controller="gravityapp"}[5m]) > {{ .Values.monitoring.prometheusRule.thresholds.reconcileErrorRate }}
        for: 10m
        labels:
          severity: warning
          component: gravity
        annotations:
          summary: "Gravity operator is failing reconciles"
          description: "Reconcile error rate is {{ "{{" }} $value | humanize {{ "}}" }}/s over 5 minutes."
      - alert: GravityOperatorDown
        expr: absent(up{job="gravity-operator"} == 1)
        for: 10m
        labels:
          severity: critical
          component: gravity
        annotations:
          summary: "Gravity operator metrics are missing"
          description: "No scrape target for the Gravity operator has been up for 10 minutes."
{{- end }}
