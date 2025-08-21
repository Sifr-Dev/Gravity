#!/usr/bin/env bash
# Render the chart in several configurations and assert on the resulting
# objects. This is the chart test that runs everywhere, without requiring the
# helm-unittest plugin.
set -euo pipefail
cd "$(dirname "$0")/.."

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

echo "==> helm lint"
helm lint charts/gravity

echo "==> render: defaults"
helm template gravity charts/gravity --namespace gravity-system --include-crds >"$TMP/default.yaml"

echo "==> render: every optional component"
helm template gravity charts/gravity --namespace gravity-system --include-crds \
  --set monitoring.serviceMonitor.enabled=true \
  --set monitoring.podMonitor.enabled=true \
  --set monitoring.prometheusRule.enabled=true \
  --set monitoring.localPrometheus.enabled=true \
  --set otel.enabled=true >"$TMP/full.yaml"

echo "==> render: production alert thresholds"
helm template gravity charts/gravity --namespace monitoring \
  --set monitoring.prometheusRule.enabled=true \
  --set monitoring.prometheusRule.thresholds.errorRatio=0.02 >"$TMP/thresholds.yaml"

python3 - "$TMP/default.yaml" "$TMP/full.yaml" "$TMP/thresholds.yaml" <<'PY'
import sys
import yaml


def load(path):
    with open(path) as fh:
        return [d for d in yaml.safe_load_all(fh) if d]


def by_kind(docs):
    out = {}
    for doc in docs:
        out.setdefault(doc["kind"], []).append(doc)
    return out


def require(cond, message):
    if not cond:
        raise SystemExit(f"FAIL: {message}")


default = load(sys.argv[1])
full = load(sys.argv[2])
thresholds = load(sys.argv[3])

for name, docs in (("default", default), ("full", full), ("thresholds", thresholds)):
    for doc in docs:
        require("apiVersion" in doc and "kind" in doc, f"{name}: document missing apiVersion/kind: {doc}")
        require(doc.get("metadata", {}).get("name"), f"{name}: {doc['kind']} has no name")

kinds = by_kind(default)
for required in ("CustomResourceDefinition", "ServiceAccount", "ClusterRole", "ClusterRoleBinding", "Deployment", "Service"):
    require(required in kinds, f"default render is missing {required}")

crd = kinds["CustomResourceDefinition"][0]
require(crd["metadata"]["name"] == "gravityapps.gravity.sifr.dev", "unexpected CRD name")
version = crd["spec"]["versions"][0]
require(version["name"] == "v1alpha1", "unexpected CRD version")
require("status" in version.get("subresources", {}), "CRD has no status subresource")
spec_props = version["schema"]["openAPIV3Schema"]["properties"]["spec"]["properties"]
for field in ("image", "replicas", "canary", "slo", "rollbackOnFailure"):
    require(field in spec_props, f"CRD spec is missing {field}")
require("steps" in spec_props["canary"]["properties"], "CRD canary.spec is missing steps")
require(spec_props["slo"]["properties"]["errorRateThreshold"]["default"] == 0.05, "default error threshold changed")

dep = kinds["Deployment"][0]
require(dep["metadata"]["name"] == "gravity", f"unexpected deployment name {dep['metadata']['name']}")
container = dep["spec"]["template"]["spec"]["containers"][0]
require(container["image"].endswith(":0.1.0"), f"unexpected image {container['image']}")
args = " ".join(container["args"])
for flag in ("--leader-elect", "--metrics-bind-address", "--prometheus-timeout"):
    require(flag in args, f"operator args missing {flag}")
require(container["readinessProbe"]["httpGet"]["path"] == "/readyz", "missing readiness probe")

rbac = kinds["ClusterRole"][0]
crd_verbs = set()
for rule in rbac["rules"]:
    if "gravity.sifr.dev" in rule.get("apiGroups", []):
        crd_verbs.update(rule["verbs"])
require(crd_verbs >= {"get", "list", "watch", "update", "patch", "delete"}, "CRD RBAC is incomplete")

full_kinds = by_kind(full)
for required in ("ServiceMonitor", "PodMonitor", "PrometheusRule"):
    require(required in full_kinds, f"full render is missing {required}")

rule = full_kinds["PrometheusRule"][0]
alerts = [r["alert"] for group in rule["spec"]["groups"] for r in group["rules"] if "alert" in r]
for alert in ("GravityErrorRatioHigh", "GravityLatencyP99High", "GravityOperatorReconcileErrors"):
    require(alert in alerts, f"missing alert {alert}")

monitor = full_kinds["ServiceMonitor"][0]
require(monitor["spec"]["endpoints"][0]["port"] == "metrics", "ServiceMonitor must scrape the metrics port")
podmonitor = full_kinds["PodMonitor"][0]
require(podmonitor["spec"]["selector"]["matchLabels"]["gravity.sifr.dev/managed"] == "true", "PodMonitor selector is wrong")

configmaps = [cm for cm in full_kinds["ConfigMap"] if "gravity" in cm["metadata"]["name"]]
otel = [cm for cm in configmaps if "otel-collector" in cm["metadata"]["name"]]
require(otel, "OTel collector ConfigMap missing")
otel_cfg = otel[0]["data"]["config.yaml"]
for needle in ("otlp", "processors:", "pipelines:", "prometheus"):
    require(needle in otel_cfg, f"OTel config missing {needle}")

prom = [cm for cm in configmaps if "prometheus-config" in cm["metadata"]["name"]]
require(prom, "local Prometheus ConfigMap missing")
require("gravity-rules.yaml" in prom[0]["data"], "local Prometheus is not loading the rule file")

threshold_rule = by_kind(thresholds)["PrometheusRule"][0]
exprs = [r.get("expr", "") for group in threshold_rule["spec"]["groups"] for r in group["rules"]]
require(any("0.02" in e for e in exprs), "overridden error-ratio threshold not rendered")

print(f"chart checks passed: {len(default)} default objects, {len(full)} objects with all components")
PY
