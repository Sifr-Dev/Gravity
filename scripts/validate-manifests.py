import glob
import json
import os
import sys

import yaml

failures = []


def check(cond, message):
    if not cond:
        failures.append(message)


def load_yaml(path):
    with open(path) as fh:
        return [d for d in yaml.safe_load_all(fh) if d is not None]


# Helm templates are not valid YAML before rendering; they are checked by
# helm lint/template and scripts/check-chart.sh instead.
yaml_files = (
    ["charts/gravity/values.yaml", "charts/gravity/Chart.yaml"]
    + glob.glob("charts/gravity/crds/*.yaml")
    + glob.glob("examples/**/*.yaml", recursive=True)
    + glob.glob("observability/**/*.yaml", recursive=True)
    + glob.glob(".github/workflows/*.yml", recursive=True)
)
for path in yaml_files:
    try:
        load_yaml(path)
    except Exception as exc:  # noqa: BLE001 - report the file and continue
        failures.append(f"{path}: invalid YAML: {exc}")

# Chart metadata.
chart = load_yaml("charts/gravity/Chart.yaml")[0]
check(chart.get("apiVersion") == "v2", "Chart.yaml must use apiVersion v2")
check(chart.get("name") == "gravity", "Chart.yaml name must be gravity")

# CRD structure.
crd = load_yaml("charts/gravity/crds/gravityapp-crd.yaml")[0]
check(crd["kind"] == "CustomResourceDefinition", "CRD kind")
check(crd["spec"]["group"] == "gravity.sifr.dev", "CRD group")
check(crd["spec"]["names"]["kind"] == "GravityApp", "CRD kind name")
check("status" in crd["spec"]["versions"][0]["subresources"], "CRD status subresource")

# Prometheus rules.
rules = load_yaml("observability/prometheus/rules.yaml")[0]
groups = {group["name"]: group for group in rules["groups"]}
check("gravity.recording" in groups, "recording rule group missing")
check("gravity.slo" in groups, "alert rule group missing")
alerts = [r["alert"] for r in groups["gravity.slo"]["rules"] if "alert" in r]
check("GravityErrorRatioHigh" in alerts, "error ratio alert missing")
check("GravityLatencyP99High" in alerts, "latency alert missing")
for group in rules["groups"]:
    for rule in group["rules"]:
        check(bool(rule.get("expr")), f"rule without expr in {group['name']}")
        check(bool(rule.get("record") or rule.get("alert")), f"rule without record/alert in {group['name']}")

# Grafana dashboard.
with open("observability/grafana/dashboard.json") as fh:
    dashboard = json.load(fh)
check(dashboard.get("uid") == "gravity-slo", "dashboard uid")
check(len(dashboard.get("panels", [])) >= 5, "dashboard should have at least 5 panels")
panel_ids = set()
for panel in dashboard["panels"]:
    check(panel.get("id") not in panel_ids, f"duplicate panel id {panel.get('id')}")
    panel_ids.add(panel.get("id"))
    for target in panel.get("targets", []):
        check(isinstance(target.get("expr"), str) and target["expr"], f"panel {panel.get('id')} has an empty query")

# OpenTelemetry collector config.
otel = load_yaml("observability/otel/collector-config.yaml")[0]
check("otlp" in otel["receivers"], "collector has no otlp receiver")
for pipeline in ("traces", "metrics", "logs"):
    check(pipeline in otel["service"]["pipelines"], f"collector has no {pipeline} pipeline")

# Demo manifests.
app = load_yaml("examples/sample-app/app.yaml")[0]
check(app["kind"] == "GravityApp", "example app kind")
check(app["spec"]["canary"]["steps"], "example app has no canary steps")
check(app["spec"]["slo"]["endpoint"].startswith("http://"), "example SLO endpoint")

# project.json.
with open("project.json") as fh:
    project = json.load(fh)
for key in ("name", "description", "summary", "license"):
    check(bool(project.get(key)), f"project.json missing {key}")

if failures:
    print("validation failed:")
    for failure in failures:
        print(f"  - {failure}")
    sys.exit(1)

print(f"validated {len(yaml_files)} YAML files, dashboard ({len(dashboard['panels'])} panels), rules ({len(alerts)} alerts), collector config")
