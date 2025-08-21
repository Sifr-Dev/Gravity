SHELL := /bin/bash
.DEFAULT_GOAL := help

CLUSTER ?= gravity
NAMESPACE ?= gravity-system
IMAGE_TAG ?= 0.1.0
GO ?= go
HELM ?= helm
TERRAFORM ?= terraform

.PHONY: help build test test-race vet fmt fmt-check helm-lint helm-template chart-check charts-unittest tf-fmt tf-init tf-validate tf-check manifests images kind-up deploy demo verify clean

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

build: ## Build the operator, sample app and load generator
	$(GO) build -trimpath -o bin/gravity-operator ./cmd/operator
	$(GO) build -trimpath -o bin/sample-app ./cmd/sample-app
	$(GO) build -trimpath -o bin/loadgen ./cmd/loadgen

test: ## Run unit tests
	$(GO) test ./... -count=1

test-race: ## Run unit tests with the race detector
	$(GO) test ./... -race -count=1

vet: ## go vet
	$(GO) vet ./...

fmt: ## Format Go code
	gofmt -w $$(find . -name '*.go' -not -path './vendor/*')

fmt-check: ## Fail if any Go file is unformatted
	@test -z "$$(gofmt -l $$(find . -name '*.go' -not -path './vendor/*'))" || (echo "gofmt needed:"; gofmt -l $$(find . -name '*.go' -not -path './vendor/*'); exit 1)

helm-lint: ## helm lint
	$(HELM) lint charts/gravity

helm-template: ## Render the chart
	$(HELM) template gravity charts/gravity --namespace $(NAMESPACE) --include-crds > /dev/null

chart-check: ## Render the chart in several modes and assert on objects
	./scripts/check-chart.sh

charts-unittest: ## Run helm-unittest suites (requires the plugin)
	$(HELM) unittest charts/gravity

tf-fmt: ## terraform fmt -check
	$(TERRAFORM) -chdir=terraform fmt -check -recursive

tf-init: ## terraform init (no backend)
	$(TERRAFORM) -chdir=terraform init -backend=false

tf-validate: ## terraform validate
	$(TERRAFORM) -chdir=terraform validate

tf-check: tf-fmt tf-validate ## Terraform formatting and validation

manifests: ## Validate YAML, JSON and the Grafana dashboard
	python3 scripts/validate-manifests.py

images: ## Build the container images locally
	./scripts/build-images.sh

kind-up: ## Create the local kind cluster
	./scripts/kind-up.sh

deploy: ## Install the operator and sample workload
	./scripts/deploy-local.sh

demo: ## Promote a version, then force an SLO breach and roll back
	./scripts/demo.sh

verify: ## Run every check that does not need a cluster
	./scripts/verify.sh

clean: ## Remove build artefacts (not the kind cluster)
	rm -rf bin
