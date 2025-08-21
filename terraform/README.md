# Terraform module: kind + namespace + Helm release

This module provisions a disposable local platform:

1. a `kind` cluster (`tehcyx/kind`),
2. the `gravity-system` namespace,
3. the Gravity Helm chart (operator, CRD, optional bundled Prometheus),
4. optionally loads the locally built operator image with `kind load docker-image`.

It is intentionally cloud-free: no cloud credentials, no managed services.

## Prerequisites

- `terraform >= 1.5`
- `kind`, `kubectl`, and a working Docker or Podman runtime
- the operator image present locally (`make images`)

## Usage

```bash
make images
terraform -chdir=terraform init
terraform -chdir=terraform plan
terraform -chdir=terraform apply
```

Then deploy the demo workload:

```bash
kubectl --context kind-gravity apply -f examples/sample-app/app.yaml
```

Destroy everything with:

```bash
terraform -chdir=terraform destroy
```

## Notes

- The Helm release is installed with `atomic = true` and waits for the operator
  Deployment to become ready.
- `load_images = false` skips the `kind load` step when images are pushed to a
  registry that the cluster can reach.
- Provider plugins are locked in `.terraform.lock.hcl` for `linux_amd64`.
  Other platforms will extend the lock file on `terraform init`.
