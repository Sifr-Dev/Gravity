output "cluster_name" {
  description = "kind cluster name."
  value       = kind_cluster.this.name
}

output "kubeconfig" {
  description = "Kubeconfig for the kind cluster."
  value       = kind_cluster.this.kubeconfig
  sensitive   = true
}

output "namespace" {
  description = "Namespace containing the Gravity operator."
  value       = kubernetes_namespace_v1.gravity.metadata[0].name
}

output "operator_image" {
  description = "Operator image deployed through Helm."
  value       = "${var.operator_image_repository}:${var.operator_image_tag}"
}

output "release_status" {
  description = "Helm release status."
  value       = helm_release.gravity.status
}

output "prometheus_url" {
  description = "In-cluster URL of the bundled Prometheus (when enabled)."
  value       = var.enable_local_prometheus ? "http://${var.release_name}-prometheus.${var.namespace}.svc:9090" : ""
}

output "next_step" {
  description = "Command to deploy the demo workload."
  value       = "kubectl --context kind-${kind_cluster.this.name} apply -f examples/sample-app/app.yaml"
}
