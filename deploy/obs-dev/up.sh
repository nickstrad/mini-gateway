#!/bin/bash
# make obs-up: start the OpenTelemetry Collector and Prometheus (deploy/obs-dev), wait until
# Prometheus reports the Collector target up, and print the endpoint to configure and the URLs.
# Settings: deploy/obs-dev/env.sh. Stop with `make obs-down`.
# Exit status: 0 up, 1 a step failed (the pair is taken down again), 2 usage or setup error.
set -u
. "$(dirname "$0")/env.sh"
command -v docker >/dev/null 2>&1 || { echo "obs-up: docker is not on PATH" >&2; exit 2; }
docker info >/dev/null 2>&1 || { echo "obs-up: the Docker daemon is not reachable" >&2; exit 2; }
fail() { echo "obs-up: $*" >&2; obs_down; exit 1; }
echo "obs-up: starting the Collector and Prometheus (compose project $MG_OBS_PROJECT)"
out=$("${obs_compose[@]}" up -d --quiet-pull 2>&1) || { printf '%s\n' "$out" >&2; fail "docker compose up failed"; }
obs_wait_target 60 || fail "Prometheus did not report the Collector target up"
cat <<MSG

The Collector and Prometheus are up.
  OTLP endpoint  http://127.0.0.1:$MG_OBS_OTLP_PORT/v1/metrics   (set obs.otlp.endpoint to this)
  Prometheus     http://127.0.0.1:$MG_OBS_PROM_PORT/
  targets        http://127.0.0.1:$MG_OBS_PROM_PORT/targets
Next: make obs-down
MSG
