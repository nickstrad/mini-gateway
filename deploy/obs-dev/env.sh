# Shared settings of the Collector and Prometheus pair (make obs-up, make obs-down, make run-up OTLP=1).
#   MG_OBS_PROJECT    compose project and container-name prefix (default mg-obs-dev; must start with mg-)
#   MG_OBS_OTLP_PORT  the Collector's OTLP/HTTP port on 127.0.0.1 (default 4318)
#   MG_OBS_PROM_PORT  Prometheus on 127.0.0.1 (default 9090)
export MG_OBS_PROJECT=${MG_OBS_PROJECT:-mg-obs-dev}
export MG_OBS_OTLP_PORT=${MG_OBS_OTLP_PORT:-4318}
export MG_OBS_PROM_PORT=${MG_OBS_PROM_PORT:-9090}
obs_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)
obs_compose=(docker compose -p "$MG_OBS_PROJECT" -f "$obs_root/deploy/obs-dev/docker-compose.yml")
case "$MG_OBS_PROJECT" in mg-*) ;; *) echo "obs: MG_OBS_PROJECT must start with mg- (got $MG_OBS_PROJECT)" >&2; exit 2 ;; esac
# obs_wait_target <seconds>: wait until Prometheus reports its Collector target up.
obs_wait_target() {
  local i t
  for i in $(seq 1 $(($1 * 2))); do
    t=$(curl -fsS "http://127.0.0.1:$MG_OBS_PROM_PORT/api/v1/targets?state=active" 2>/dev/null || true)
    if printf '%s' "$t" | grep -q '"scrapeUrl":"http://otelcol:8889/metrics"' && printf '%s' "$t" | grep -q '"health":"up"'; then
      return 0
    fi
    sleep 0.5
  done
  return 1
}
# obs_down: remove the pair's containers, network and volumes. Exit status 1 if anything is left.
obs_down() {
  local rc=0 left n
  "${obs_compose[@]}" down -v --remove-orphans --timeout 10 >/dev/null 2>&1 || true
  left=$(docker ps -aq --filter "name=^${MG_OBS_PROJECT}-" 2>/dev/null) || rc=1
  [ -n "$left" ] && { docker rm -f -v $left >/dev/null 2>&1 || rc=1; }
  for n in $(docker network ls -q --filter "name=^${MG_OBS_PROJECT}_" 2>/dev/null); do docker network rm "$n" >/dev/null 2>&1 || rc=1; done
  for n in $(docker volume ls -q --filter "name=^${MG_OBS_PROJECT}_" 2>/dev/null); do docker volume rm "$n" >/dev/null 2>&1 || rc=1; done
  return $rc
}
