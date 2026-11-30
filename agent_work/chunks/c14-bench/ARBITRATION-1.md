VERDICT: FAIL

Arbitration checkpoint: review-2 defects reproduced on 08bd13b. Local repair in progress;
this provisional ruling remains FAIL until validation and archive comparison finish.

`go test -count=1 -timeout 5m -run TestArbitration ./test/analysis/bench ./scripts`
failed before implementation. The retained regression cases reproduce missing arm
histograms, missing TLS-off counters, unknown TLS modes, missing tenant clamp counters,
missing adaptive-limit metrics, invalid boolean strings, campaign-name-only queue
allowance (timestamp and commit mutations), NULL overload detail, and external tampered
margins accepted with either the declared commit or the reviewer's wrong real commit.
Logs during work: /tmp/zgw-c14-arb/before.log (scratch removed at completion).

All four REVIEW-2 findings are real. Findings 1 and 3 violate decision (a); finding 2
invalidates the predeclared-margins claim; finding 4 weakens validation and diagnostics.
No settled attack or narrowed claim is reopened. STATE.md is intentionally untouched,
as the arbitration brief explicitly forbids editing it.

The requested kb search could not run: local, global, and explicit knowledge root each
reported no kb.toml; no search ID was allocated, hence no feedback command is possible.
