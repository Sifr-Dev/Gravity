{{/* Common names and labels. */}}
{{- define "gravity.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "gravity.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{- define "gravity.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "gravity.labels" -}}
helm.sh/chart: {{ include "gravity.chart" . }}
{{ include "gravity.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "gravity.selectorLabels" -}}
app.kubernetes.io/name: {{ include "gravity.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "gravity.operatorSelectorLabels" -}}
{{ include "gravity.selectorLabels" . }}
app.kubernetes.io/component: operator
{{- end }}

{{- define "gravity.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "gravity.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{- define "gravity.image" -}}
{{- printf "%s:%s" .Values.image.repository (default .Chart.AppVersion .Values.image.tag) }}
{{- end }}

{{- define "gravity.clusterRoleName" -}}
{{- default (printf "%s-manager" (include "gravity.fullname" .)) .Values.rbac.clusterRoleName }}
{{- end }}

{{- define "gravity.otelCollectorName" -}}
{{- printf "%s-otel-collector" (include "gravity.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "gravity.prometheusName" -}}
{{- printf "%s-prometheus" (include "gravity.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}
