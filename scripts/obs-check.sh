#!/usr/bin/env bash
# Checks the obs compose profile: the Tape dashboard is provisioned in Grafana,
# and calls through tape-obs arrive as spans in Tempo and metrics in Prometheus.
# Usage: docker compose --profile obs up -d --build && scripts/obs-check.sh
set -euo pipefail
grafana="${GRAFANA_URL:-http://localhost:3000}"
tape="${TAPE_OBS_URL:-http://localhost:8789}"

wait_for() {
  for _ in $(seq 1 60); do
    if curl -fsS "$1" >/dev/null 2>&1; then return 0; fi
    sleep 2
  done
  echo "$1 did not come up"
  return 1
}
wait_for "$grafana/api/health"
wait_for "$tape/__tape/health"

title=$(curl -fsS "$grafana/api/dashboards/uid/tape" | jq -r .dashboard.title)
if [ "$title" != "Tape" ]; then
  echo "dashboard not provisioned (title: $title)"
  exit 1
fi
echo "dashboard provisioned: $title"

body='{"model":"example-model","stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}'
for _ in 1 2 3; do
  curl -fsS -o /dev/null -H 'Content-Type: application/json' -d "$body" "$tape/v1/chat/completions"
done

query() { curl -fsS -G "$grafana/api/datasources/proxy/uid/$1" --data-urlencode "$2"; }
spans=0
points=0
for _ in $(seq 1 30); do
  spans=$(query tempo/api/search 'q={resource.service.name="tape" && name="chat example-model"}' | jq '.traces | length')
  points=$(query prometheus/api/v1/query 'query=sum(gen_ai_client_inference_duration_seconds_count{tape_mode="replay"})' | jq -r '.data.result[0].value[1] // "0"')
  if [ "$spans" -ge 1 ] && [ "${points%.*}" -ge 3 ]; then
    echo "traces: $spans, replayed calls in metrics: $points"
    exit 0
  fi
  sleep 3
done
echo "telemetry did not arrive (traces: $spans, metric count: $points)"
exit 1
