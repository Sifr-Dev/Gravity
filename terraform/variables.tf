variable "cluster_name" {
  description = "Name of the kind cluster."
  type        = string
  default     = "gravity"
}

variable "node_image" {
  description = "kind node image. Must match the kind binary's supported Kubernetes version."
  type        = string
  default     = "kindest/node:v1.37.0"
}

variable "namespace" {
  description = "Namespace that receives the operator and bundled monitoring."
  type        = string
  default     = "gravity-system"
}

variable "release_name" {
  description = "Helm release name."
  type        = string
  default     = "gravity"
}

variable "chart_path" {
  description = "Path to the Gravity Helm chart."
  type        = string
  default     = "../charts/gravity"
}

variable "operator_image_repository" {
  description = "Operator image repository loaded into the cluster."
  type        = string
  default     = "gravity/operator"
}

variable "operator_image_tag" {
  description = "Operator image tag."
  type        = string
  default     = "0.2.0"
}

variable "load_images" {
  description = "Run 'kind load docker-image' for the operator image. Requires a local image built by scripts/build-images.sh."
  type        = bool
  default     = true
}

variable "enable_local_prometheus" {
  description = "Deploy the single-replica Prometheus used for SLO evaluation in local clusters."
  type        = bool
  default     = true
}

variable "enable_otel" {
  description = "Deploy the OpenTelemetry Collector."
  type        = bool
  default     = false
}

variable "helm_timeout_seconds" {
  description = "Timeout for the Helm release."
  type        = number
  default     = 600
}
