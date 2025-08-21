package v1alpha1

import (
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Deployment strategies supported by Gravity.
const (
	StrategyCanary    = "canary"
	StrategyBlueGreen = "blueGreen"
)

// GravityApp phases. A phase is only reported after the controller has
// observed the state it describes; phases are never set optimistically.
const (
	PhaseInitializing = "Initializing"
	PhaseProgressing  = "Progressing"
	PhaseHealthy      = "Healthy"
	PhaseDegraded     = "Degraded"
	PhaseFailed       = "Failed"
)

// Release workflow phases.
const (
	ReleasePausing     = "Pausing"
	ReleaseAnalyzing   = "Analyzing"
	ReleaseCuttingOver = "CuttingOver"
	ReleasePromoting   = "Promoting"
)

// Track labels distinguish the stable, canary and green workloads.
const (
	TrackStable = "stable"
	TrackCanary = "canary"
	TrackGreen  = "green"
)

// Condition types reported on every GravityApp.
const (
	ConditionAvailable   = "Available"
	ConditionProgressing = "Progressing"
	ConditionSLOBreached = "SLOBreached"
	ConditionRolledBack  = "RolledBack"
)

// GravityAppSpec describes a versioned stateless web workload and how Gravity
// should roll it out.
type GravityAppSpec struct {
	// Image is the desired container image. Changing it starts a release.
	// +kubebuilder:validation:MinLength=1
	Image string `json:"image"`

	// Replicas is the total number of replicas across stable and canary
	// workloads.
	// +kubebuilder:default=2
	// +kubebuilder:validation:Minimum=1
	Replicas int32 `json:"replicas,omitempty"`

	// Port is the container port serving HTTP.
	// +kubebuilder:default=8080
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	Port int32 `json:"port,omitempty"`

	// ServicePort is the port exposed by the Service.
	// +kubebuilder:default=80
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	ServicePort int32 `json:"servicePort,omitempty"`

	// Strategy is "canary" or "blueGreen".
	// +kubebuilder:default="canary"
	// +kubebuilder:validation:Enum=canary;blueGreen
	Strategy string `json:"strategy,omitempty"`

	// Canary configures the progressive traffic steps for the canary
	// strategy.
	Canary CanarySpec `json:"canary,omitempty"`

	// SLO defines the health gates evaluated during a release. A release is
	// rolled back when any gate is breached FailureLimit times in a row.
	SLO SLOSpec `json:"slo,omitempty"`

	// RollbackOnFailure enables automatic rollback. When false a breached
	// release is held in the Degraded phase instead of being reverted.
	// +kubebuilder:default=true
	RollbackOnFailure *bool `json:"rollbackOnFailure,omitempty"`

	// HistoryLimit caps the number of revisions kept in status.history.
	// +kubebuilder:default=10
	// +kubebuilder:validation:Minimum=1
	HistoryLimit int32 `json:"historyLimit,omitempty"`

	// Env is appended to the workload containers.
	Env []corev1.EnvVar `json:"env,omitempty"`

	// Resources are applied to the workload containers.
	Resources corev1.ResourceRequirements `json:"resources,omitempty"`

	// PodAnnotations are merged into the workload pod template annotations.
	PodAnnotations map[string]string `json:"podAnnotations,omitempty"`
}

// CanarySpec holds the progressive delivery steps.
type CanarySpec struct {
	// Steps are applied in order. Weight is the percentage of replicas
	// serving the new version.
	Steps []CanaryStep `json:"steps,omitempty"`
}

// CanaryStep is a single traffic weight and dwell time.
type CanaryStep struct {
	// Weight is the percentage (0-100) of replicas running the new version.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	Weight int32 `json:"weight"`

	// Pause is how long to hold this weight before analysis.
	// +kubebuilder:default="30s"
	Pause metav1.Duration `json:"pause,omitempty"`

	// Analysis evaluates the SLO gates after the pause. A final promotion
	// step normally sets analysis to false.
	Analysis bool `json:"analysis,omitempty"`
}

// SLOSpec configures the metric gates.
type SLOSpec struct {
	// Provider is the metric backend. Only "prometheus" is implemented.
	// +kubebuilder:default="prometheus"
	// +kubebuilder:validation:Enum=prometheus
	Provider string `json:"provider,omitempty"`

	// Endpoint is the Prometheus HTTP API base URL.
	// +kubebuilder:default="http://prometheus.monitoring.svc:9090"
	Endpoint string `json:"endpoint,omitempty"`

	// Window is the PromQL rate window.
	// +kubebuilder:default="60s"
	Window metav1.Duration `json:"window,omitempty"`

	// MinRequests is the minimum request volume in the window before a
	// sample is considered conclusive.
	// +kubebuilder:default=20
	// +kubebuilder:validation:Minimum=0
	MinRequests float64 `json:"minRequests,omitempty"`

	// FailureLimit is the number of consecutive breaching samples that
	// triggers rollback.
	// +kubebuilder:default=2
	// +kubebuilder:validation:Minimum=1
	FailureLimit int32 `json:"failureLimit,omitempty"`

	// ErrorRateThreshold is the maximum tolerated 5xx fraction (0-1).
	// +kubebuilder:default=0.05
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=1
	ErrorRateThreshold float64 `json:"errorRateThreshold,omitempty"`

	// LatencyP99ThresholdMs is the maximum tolerated p99 latency in
	// milliseconds.
	// +kubebuilder:default=500
	// +kubebuilder:validation:Minimum=0
	LatencyP99ThresholdMs float64 `json:"latencyP99ThresholdMs,omitempty"`

	// AnalysisInterval is the delay between samples.
	// +kubebuilder:default="10s"
	AnalysisInterval metav1.Duration `json:"analysisInterval,omitempty"`

	// AnalysisTimeout bounds a single analysis step. When it elapses without
	// a conclusive sample the step fails.
	// +kubebuilder:default="3m"
	AnalysisTimeout metav1.Duration `json:"analysisTimeout,omitempty"`

	// Queries overrides the PromQL used for the gates. The following
	// placeholders are expanded: {{.Namespace}}, {{.App}}, {{.Track}},
	// {{.Window}} and {{.Pod}}.
	Queries QueryTemplates `json:"queries,omitempty"`
}

// QueryTemplates override the built-in PromQL expressions.
type QueryTemplates struct {
	// ErrorRate must return a fraction between 0 and 1.
	ErrorRate string `json:"errorRate,omitempty"`
	// LatencyP99 must return milliseconds.
	LatencyP99 string `json:"latencyP99,omitempty"`
	// Requests must return the number of requests observed in the window.
	Requests string `json:"requests,omitempty"`
}

// GravityAppStatus reports observed state. Every field is derived from a
// successful reconciliation; the controller never reports a rollout as
// complete before the new pods are ready.
type GravityAppStatus struct {
	// ObservedGeneration is the spec generation last reconciled.
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Phase is one of Initializing, Progressing, Healthy, Degraded, Failed.
	Phase string `json:"phase,omitempty"`

	// Message is a human readable explanation of the phase.
	Message string `json:"message,omitempty"`

	// StableImage is the image currently serving production traffic.
	StableImage string `json:"stableImage,omitempty"`

	// TargetImage is the image Gravity is rolling out, if any.
	TargetImage string `json:"targetImage,omitempty"`

	// ServiceName is the Service fronting the workload.
	ServiceName string `json:"serviceName,omitempty"`

	// TotalReplicas is the configured total replica count.
	TotalReplicas int32 `json:"totalReplicas,omitempty"`

	// StableReplicas is the number of ready stable pods.
	StableReplicas int32 `json:"stableReplicas,omitempty"`

	// CandidateReplicas is the number of ready new-version pods (canary or
	// green depending on the strategy).
	CandidateReplicas int32 `json:"candidateReplicas,omitempty"`

	// CandidateWeight is the traffic percentage currently assigned to the
	// new version.
	CandidateWeight int32 `json:"candidateWeight,omitempty"`

	// Release describes the in-flight rollout.
	Release *ReleaseStatus `json:"release,omitempty"`

	// LastAnalysis is the most recent SLO sample.
	LastAnalysis *AnalysisResult `json:"lastAnalysis,omitempty"`

	// History records completed releases, newest first.
	History []RevisionRecord `json:"history,omitempty"`

	// LastFailedImage is the image whose release was most recently rolled
	// back. It prevents an automatic retry of the same failing image until
	// the spec changes.
	LastFailedImage string `json:"lastFailedImage,omitempty"`

	// LastFailureReason explains the most recent rollback. It is preserved
	// while the app is held in the Degraded phase.
	LastFailureReason string `json:"lastFailureReason,omitempty"`

	// RollbackCount is the number of automatic rollbacks performed.
	RollbackCount int32 `json:"rollbackCount,omitempty"`

	// Conditions follow the standard Kubernetes conventions.
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// ReleaseStatus tracks an in-flight rollout.
type ReleaseStatus struct {
	// ID is a stable identifier for the release attempt.
	ID string `json:"id,omitempty"`

	// Image is the version being rolled out.
	Image string `json:"image,omitempty"`

	// Strategy is canary or blueGreen.
	Strategy string `json:"strategy,omitempty"`

	// StepIndex is the current canary step (0-based).
	StepIndex int32 `json:"stepIndex,omitempty"`

	// TotalSteps is the number of configured steps.
	TotalSteps int32 `json:"totalSteps,omitempty"`

	// Phase is Pausing, Analyzing, CuttingOver or Promoting.
	Phase string `json:"phase,omitempty"`

	// StepDeadline is when the current pause or analysis ends.
	StepDeadline *metav1.Time `json:"stepDeadline,omitempty"`

	// AnalysisDeadline bounds the analysis step.
	AnalysisDeadline *metav1.Time `json:"analysisDeadline,omitempty"`

	// RolloutDeadline bounds the whole release, including waiting for pods
	// to become ready. Exceeding it forces a rollback.
	RolloutDeadline *metav1.Time `json:"rolloutDeadline,omitempty"`

	// ConsecutiveFailures counts breaching samples in the current step.
	ConsecutiveFailures int32 `json:"consecutiveFailures,omitempty"`

	// StartedAt is when the release began.
	StartedAt metav1.Time `json:"startedAt,omitempty"`

	// UpdatedAt is when the release last changed.
	UpdatedAt metav1.Time `json:"updatedAt,omitempty"`
}

// AnalysisResult is one SLO evaluation.
type AnalysisResult struct {
	// Time is when the sample was taken.
	Time metav1.Time `json:"time,omitempty"`

	// Track is the workload that was measured (canary or green).
	Track string `json:"track,omitempty"`

	// ErrorRate is the observed 5xx fraction.
	ErrorRate float64 `json:"errorRate"`

	// LatencyP99Ms is the observed p99 latency.
	LatencyP99Ms float64 `json:"latencyP99Ms"`

	// Requests is the request volume in the window.
	Requests float64 `json:"requests"`

	// Passed reports whether both gates were satisfied.
	Passed bool `json:"passed"`

	// Message explains the decision.
	Message string `json:"message,omitempty"`
}

// RevisionRecord is an entry in the release history.
type RevisionRecord struct {
	// Image is the released image.
	Image string `json:"image"`

	// StartedAt is when the release began.
	StartedAt metav1.Time `json:"startedAt,omitempty"`

	// CompletedAt is when the release finished.
	CompletedAt *metav1.Time `json:"completedAt,omitempty"`

	// Outcome is promoted, rolledBack or failed.
	Outcome string `json:"outcome"`

	// Reason explains the outcome.
	Reason string `json:"reason,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=gapp;gravity
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Stable",type=string,JSONPath=`.status.stableImage`,priority=1
// +kubebuilder:printcolumn:name="Target",type=string,JSONPath=`.status.targetImage`,priority=1
// +kubebuilder:printcolumn:name="Weight",type=integer,JSONPath=`.status.candidateWeight`
// +kubebuilder:printcolumn:name="Rollbacks",type=integer,JSONPath=`.status.rollbackCount`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// GravityApp is a versioned stateless web workload managed by Gravity.
type GravityApp struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   GravityAppSpec   `json:"spec,omitempty"`
	Status GravityAppStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// GravityAppList contains GravityApps.
type GravityAppList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []GravityApp `json:"items"`
}

func init() {
	SchemeBuilder.Register(&GravityApp{}, &GravityAppList{})
}

// DefaultCanarySteps are used when spec.canary.steps is empty.
func DefaultCanarySteps() []CanaryStep {
	return []CanaryStep{
		{Weight: 25, Pause: metav1.Duration{Duration: 30 * time.Second}, Analysis: true},
		{Weight: 50, Pause: metav1.Duration{Duration: 30 * time.Second}, Analysis: true},
		{Weight: 100, Pause: metav1.Duration{Duration: 10 * time.Second}, Analysis: false},
	}
}

// Effective returns a fully defaulted copy of the spec. It never mutates the
// stored object, so the controller can apply defaults without writing them
// back to the API server.
func (s GravityAppSpec) Effective() GravityAppSpec {
	out := *s.DeepCopy()

	if out.Replicas == 0 {
		out.Replicas = 2
	}
	if out.Port == 0 {
		out.Port = 8080
	}
	if out.ServicePort == 0 {
		out.ServicePort = 80
	}
	if out.Strategy == "" {
		out.Strategy = StrategyCanary
	}
	if len(out.Canary.Steps) == 0 {
		out.Canary.Steps = DefaultCanarySteps()
	}
	if out.SLO.Provider == "" {
		out.SLO.Provider = "prometheus"
	}
	if out.SLO.Endpoint == "" {
		out.SLO.Endpoint = "http://prometheus.monitoring.svc:9090"
	}
	if out.SLO.Window.Duration == 0 {
		out.SLO.Window.Duration = 60 * time.Second
	}
	if out.SLO.MinRequests == 0 {
		out.SLO.MinRequests = 20
	}
	if out.SLO.FailureLimit == 0 {
		out.SLO.FailureLimit = 2
	}
	if out.SLO.ErrorRateThreshold == 0 {
		out.SLO.ErrorRateThreshold = 0.05
	}
	if out.SLO.LatencyP99ThresholdMs == 0 {
		out.SLO.LatencyP99ThresholdMs = 500
	}
	if out.SLO.AnalysisInterval.Duration == 0 {
		out.SLO.AnalysisInterval.Duration = 10 * time.Second
	}
	if out.SLO.AnalysisTimeout.Duration == 0 {
		out.SLO.AnalysisTimeout.Duration = 3 * time.Minute
	}
	if out.RollbackOnFailure == nil {
		v := true
		out.RollbackOnFailure = &v
	}
	if out.HistoryLimit == 0 {
		out.HistoryLimit = 10
	}
	for i := range out.Canary.Steps {
		if out.Canary.Steps[i].Pause.Duration == 0 {
			out.Canary.Steps[i].Pause.Duration = 30 * time.Second
		}
	}
	return out
}

// Validate checks semantic constraints that CRD schema validation cannot
// express. It returns an error suitable for status.message.
func (s GravityAppSpec) Validate() error {
	if s.Image == "" {
		return fmt.Errorf("spec.image must not be empty")
	}
	if s.Replicas < 1 {
		return fmt.Errorf("spec.replicas must be at least 1")
	}
	if s.Strategy != StrategyCanary && s.Strategy != StrategyBlueGreen {
		return fmt.Errorf("spec.strategy must be %q or %q", StrategyCanary, StrategyBlueGreen)
	}
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Errorf("spec.port must be between 1 and 65535")
	}
	if len(s.Canary.Steps) == 0 {
		return fmt.Errorf("spec.canary.steps must not be empty")
	}
	last := int32(-1)
	for i, step := range s.Canary.Steps {
		if step.Weight < 0 || step.Weight > 100 {
			return fmt.Errorf("spec.canary.steps[%d].weight must be between 0 and 100", i)
		}
		if step.Weight < last {
			return fmt.Errorf("spec.canary.steps[%d].weight must not decrease", i)
		}
		last = step.Weight
	}
	if s.SLO.ErrorRateThreshold < 0 || s.SLO.ErrorRateThreshold > 1 {
		return fmt.Errorf("spec.slo.errorRateThreshold must be between 0 and 1")
	}
	if s.SLO.FailureLimit < 1 {
		return fmt.Errorf("spec.slo.failureLimit must be at least 1")
	}
	if s.SLO.Window.Duration <= 0 {
		return fmt.Errorf("spec.slo.window must be positive")
	}
	return nil
}

// RollbackEnabled reports whether automatic rollback is enabled.
func (s GravityAppSpec) RollbackEnabled() bool {
	return s.RollbackOnFailure == nil || *s.RollbackOnFailure
}
