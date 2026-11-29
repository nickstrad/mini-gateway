#!/bin/bash
# Chunk 13 gate extra (G10): the fleet configuration and drain chunk's own list.
# 1. The drain and fleet canaries on their own, so a skip elsewhere cannot hide them: the
#    engine's drain invariants (a new request lent while draining, an unwritten request left out
#    of the books, a class counter missed on the coalesced reply path, the bound not armed), the
#    pool's drain plant against its model, the fleet invariant and its one-engine plant, the
#    shell's listener left open, the draining health rule, the config warnings and nesting rows.
# 2. The randomized drain test over every stage of a request (300 sequences).
set -u
root=$(cd "$(dirname "$0")/../../../.." && pwd -P)
cd "$root" || exit 2
command -v go >/dev/null 2>&1 || PATH="/usr/local/go/bin:$PATH"
go test -count=1 -run '^(TestDrain.*|TestShutdownWithoutDrainCountsWhatItCuts)$' ./internal/proxy || exit 1
go test -count=1 -run '^TestPoolDrain' ./internal/pool || exit 1
go test -count=1 -run '^TestFleet' ./internal/proxy/proxysim ./internal/config || exit 1
go test -count=1 -race -run '^TestDrain' ./internal/shell || exit 1
go test -count=1 -run '^(TestDraining.*|TestDrainGauges.*)$' ./internal/obs/enginesrc || exit 1
go test -count=1 -run '^(TestMerge.*Reference.*|TestMergeLawsAgainstTheReference|TestTheMergeReferenceCatchesAWrongMerge)$' ./internal/obs || exit 1
echo "NOTE: drain, fleet and merge canaries caught; 300 randomized drain sequences kept the invariants"
