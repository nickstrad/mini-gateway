#!/bin/bash
# make obs-down: remove the Collector and Prometheus containers, network and volumes. Safe when
# nothing is up. Exit status: 0 nothing is left, 1 something could not be removed.
set -u
. "$(dirname "$0")/env.sh"
command -v docker >/dev/null 2>&1 || exit 0
if obs_down; then echo "obs-down: the Collector and Prometheus are down"; else echo "obs-down: something was left" >&2; exit 1; fi
