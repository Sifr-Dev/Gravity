locals {
  chart_path = abspath("${path.module}/${var.chart_path}")
}

provider "kind" {}

resource "kind_cluster" "this" {
  name           = var.cluster_name
  node_image     = var.node_image
  wait_for_ready = true

  kind_config {
    kind        = "Cluster"
    api_version = "kind.x-k8s.io/v1alpha4"

    node {
      role = "control-plane"
    }
  }
}

provider "kubernetes" {
  host                   = kind_cluster.this.endpoint
  client_certificate     = kind_cluster.this.client_certificate
  client_key             = kind_cluster.this.client_key
  cluster_ca_certificate = kind_cluster.this.cluster_ca_certificate
}

provider "helm" {
  kubernetes {
    host                   = kind_cluster.this.endpoint
    client_certificate     = kind_cluster.this.client_certificate
    client_key             = kind_cluster.this.client_key
    cluster_ca_certificate = kind_cluster.this.cluster_ca_certificate
  }
}

resource "null_resource" "load_images" {
  count = var.load_images ? 1 : 0

  triggers = {
    cluster    = kind_cluster.this.name
    repository = var.operator_image_repository
    tag        = var.operator_image_tag
  }

  provisioner "local-exec" {
    command = "kind load docker-image ${var.operator_image_repository}:${var.operator_image_tag} --name ${kind_cluster.this.name}"
  }

  depends_on = [kind_cluster.this]
}

resource "kubernetes_namespace_v1" "gravity" {
  metadata {
    name = var.namespace
    labels = {
      "app.kubernetes.io/part-of"    = "gravity"
      "app.kubernetes.io/managed-by" = "terraform"
    }
  }
}

resource "helm_release" "gravity" {
  name        = var.release_name
  namespace   = kubernetes_namespace_v1.gravity.metadata[0].name
  chart       = local.chart_path
  wait        = true
  timeout     = var.helm_timeout_seconds
  atomic      = true
  max_history = 5

  values = [
    yamlencode({
      image = {
        repository = var.operator_image_repository
        tag        = var.operator_image_tag
        pullPolicy = "IfNotPresent"
      }
      monitoring = {
        localPrometheus = {
          enabled = var.enable_local_prometheus
        }
      }
      otel = {
        enabled = var.enable_otel
      }
    })
  ]

  depends_on = [
    kubernetes_namespace_v1.gravity,
    null_resource.load_images,
  ]
}
