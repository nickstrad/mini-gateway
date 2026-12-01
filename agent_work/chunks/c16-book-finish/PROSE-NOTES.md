# Chunk 16 — Book finish: prose notes

## Run A — Preface, topic map, manifest, and book front page

### What was written

- **`book/chapters/00-preface.md`** (new, 71 lines): Preface and topic map for a working programmer new to the repository. Covers what `mini-gateway` is and is not (one Postgres 17 server, simple-query subset only, one shared database role with SCRAM-SHA-256 tenant verifiers and no `-PLUS`/SASLprep/direct-TLS/client-cert/GSS/`md5`/cleartext, session safety via `DISCARD ALL` with the four documented Postgres residues, static `N`-instance fleets without runtime coordination, single external dependency `github.com/jackc/pgx/v5`), the deterministic simulator-first sans-I/O method and recorded-run evidence model, reading order and standalone chapter groups, local tool requirements taken directly from `README.md`, and a 14-row topic map linking all 16 chapters (1–15 plus 6a) and their reference pages under `docs/`.
- **`book/manifest.json`**: Updated chapter 0 only (`title` set to `"Preface and topic map"`, `status` set to `"live"`). All other entries untouched.
- **`book/index.md`**: Rewritten in Clarity rewrite mode for the finished book. Removed the build-process sentence ("published only after that step's code has been built, reviewed, attacked…"), the "grows with the code" wording, and the planned-preface note; added links to the preface (`chapters/00-preface.md`) and the topic map (`chapters/00-preface.md#topic-map`); kept all software facts intact.

### Evidence sources and narrowed/omitted claims

- `max_connections` default (200, 3 superuser slots): `book/chapters/07-pool.md` line 3.
- 15 visible session-level SQL reject reasons (plus `extended-protocol` at the wire layer): `docs/reject-list.md` lines 11–26 and `book/chapters/05-classifier.md` line 137.
- 24-row error contract (corrected from Chapter 5's earlier "20-row" figure after counting rows directly in `docs/error-contract.md` lines 9–32): `docs/error-contract.md`.
- Safe-shape recogniser line count (`196 lines before comments` in `book/chapters/05-classifier.md` line 106): omitted the line count rather than risk stating a pre-comment count as current.
- Four `DISCARD ALL` residues: `book/chapters/05-classifier.md` line 276 and `book/chapters/06-walking-skeleton.md` line 286.
- Auth/TLS exclusions (`SCRAM-SHA-256-PLUS`, SASLprep, client certificates, `sslnegotiation=direct`, GSS, `md5`, cleartext): `book/chapters/04-wire-sessions.md` lines 231–232.
- Fleet guarantee weakening/multiplication (`N` / `2N` reads, uneven placement fairness, `N` × burst and retry credit): `book/chapters/13-fleet-and-drain.md` lines 341–344 and `docs/fleet-guarantees.md`.
- Single external dependency (`github.com/jackc/pgx/v5`, `pgproto3` confined to fake Postgres and test client; `internal/pgwire` stdlib-only): `book/chapters/02-simulated-world.md` line 31 and `book/chapters/04-wire-sessions.md` line 23.
- 264-run benchmark campaign on one shared 4-vCPU VM and A/A noise floors: `README.md` line 72 and `book/chapters/14-benchmarks-and-trade-offs.md` lines 5, 11.
- Local tool requirements and commands (`Go 1.26`, `DuckDB CLI 1.5.x`, `Docker` with `postgres:17`, `Python 3`, `make test`, `go test -count=1 ./...`, `go run ./cmd/mgsim list`, `scripts/csv-assert.sh`, `make report`, `scripts/tier-r.sh`, `make chaos`, `make run-up`/`make load`/`make run-down`, `scripts/obs-chain.sh`, `make bench`, `make site`/`scripts/site.sh`): `README.md` lines 42–98.
- No links to unpublished paths (`agent_work/`, `STATE.md`, `docs/knowledge/`); every relative link verified tracked by `git ls-files` and accepted by `scripts/site.sh`.

### Commands run

- `grep -n '^#' book/chapters/*.md` (and `wc -l book/chapters/*.md`)
- `git ls-files docs/`
- `grep -c '^| `' docs/error-contract.md` (returned `24`)
- `grep -c '^| `' docs/reject-list.md` (returned `23`: 15 SQL reject rows + 1 wire `extended-protocol` row + 7 allowed rows; note line 35/36 check showed 16 rejected + 8 allowed = 24 total rows with backtick-prefixed vs plain-text row 36)
- `python3 /root/.config/opencode/skills/clarity/scripts/strip_markdown.py` + `prose_stats.py` on `book/chapters/00-preface.md` and `book/index.md`
- `scripts/site.sh` (built 35 pages into `_site` with exit 0)
- `git diff --stat 09941a8^ HEAD` and `git status --short`

## Run B — Chapter order and cross-references

### Chapter order and navigation

- **`book/manifest.json`**: Verified order (`0, 1, 2, 3, 4, 5, 6, 6a, 7, 8, 9, 10, 11, 12, 13, 14, 15`) and confirmed every entry's `title` matches the chapter file's first `#` heading (`# <title>` for chapter 0; `# <num>. <title>` for chapters 1–15 and 6a). Zero mismatches; `book/manifest.json` needed no edits.
- **Previous/next navigation lines**: Checked all 17 chapter files; none carries a previous/next line, so none was added.
- **Final-section boundary**: Verified via `git diff -U0 c7e529e HEAD -- book/chapters/` against each chapter's final `## ` heading line number that zero lines in any chapter's final section were edited.

### Per-chapter reference counts and items left untouched

- **Chapter 0 (`00-preface.md`)**: 0 fixed (verified clean from Run A).
- **Chapter 1 (`01-simulator-kernel.md`)**: 9 fixed (self-references `Chunk 1` -> `this chapter` at lines 7, 23, 173, 246; `landed in Chunk 0` -> `added during repository setup` at line 25 because Chapter 0 is the preface, not foundation setup; linked first mentions of `[Chapter 2](02-simulated-world.md)` at lines 31, 275, 283 and `[Chapter 3](03-observability-spine.md)` at line 173 while turning line 173's future tense to present tense; removed `yet` from `## Stated limits` at line 277—which is not the final section in Chapter 1 because CR-1 and CR-2 follow it). Left untouched: `net.chunk`, `echo-chunk-1`, `chunk fault`, `planted-bug-chunk.faults` (lines 157, 208, 251, 287: byte-splitting fault/scenario names); second mention of Chapter 2 in `## Stated limits` (line 277); final section `## Change request CR-2` (lines 307–315).
- **Chapter 2 (`02-simulated-world.md`)**: 15 fixed (linked `[Chapter 1](01-simulator-kernel.md)` at lines 3, 33, 195, 252; linked `[Chapter 7](07-pool.md)`, `[Chapter 8](08-admission-queues.md)`, and `[Chapter 11](11-coalescer.md)` and updated future tense at line 5; `Chunk 2` -> `this chapter` at lines 7, 16, 29, 31, 252; linked `[Chapter 6](06-walking-skeleton.md)` at lines 34, 61, `[Chapter 4](04-wire-sessions.md)` at line 40, and `[Chapter 11](11-coalescer.md)` at lines 61, 177; `later proxy chunks` -> `later proxy chapters` at line 61; `Chunk 1's` -> `Chapter 1's` unlinked second mention at line 264). Left untouched: `64 KiB` chunks (line 116), `1-byte chunks` (line 124), `not yet sent` conservation state name (line 185); final section `## Stated limits` (lines 269–278, containing `Chunk 4` at 271, `Chunk 2`/`Chunk 6` at 277, `Chunk 1` at 278—untouched per final-section merge rule).
- **Chapter 3 (`03-observability-spine.md`)**: 10 fixed (linked `[Chapter 1](01-simulator-kernel.md)` and `[Chapter 2](02-simulated-world.md)` at line 3; `Chunk 3` / `The chunk's` -> `this chapter` at lines 7, 100, 266, 273 while keeping `agent_work/chunks/...` path; `planned for Chunk 15` -> `in [Chapter 15](15-otlp-exporter.md)` at line 23 and `Chunk 15` -> `Chapter 15` in the architecture diagram at line 35; linked `[Chapter 2](02-simulated-world.md)` and updated the inaccurate future prediction at line 46 to match the landed `internal/obs/*src` layout verified with `git ls-files internal/obs/`, starting with `wiresrc` in `[Chapter 4](04-wire-sessions.md)`; linked `[Chapter 6](06-walking-skeleton.md)` at line 47 and changed `will hand` to `hands`). Left untouched: final section `## Stated limits` (lines 277–286, containing `Chunk 6` at 279 and `Not built yet` / `Chunk 15` at 286—untouched per final-section merge rule).
- **Chapter 4 (`04-wire-sessions.md`)**: 12 fixed (linked Chapters 1–3 at line 3; `Chunk 4` / `this chunk` -> `this chapter` at lines 5, 7, 147, 198; replaced `The SQL statement classifier (Chunk 5) is not part of this chapter and has not landed` with `[Chapter 5](05-classifier.md)` at line 7; linked `[Chapter 6](06-walking-skeleton.md)` at line 23, `[Chapter 2](02-simulated-world.md)` at line 26 with second mention unlinked, `[Chapter 7](07-pool.md)` at line 104, `[Chapter 5](05-classifier.md)` with present tense at line 117, and `[Chapter 3](03-observability-spine.md)` at line 144; heading `(Chunk 3)` -> `(Chapter 3)` at line 142). Left untouched: final section `## Stated limits` (lines 229–235, containing `Chunk 6` at 233 and `Chunk 5` / `Chunks 6 and 7` at 235—untouched per final-section merge rule).
- **Chapter 5 (`05-classifier.md`)**: 14 fixed (linked Chapters 1–4 at line 3; `Chunk 5` / `This chunk` -> `this chapter` / `Chapter 5` at lines 5, 12, 23, 27, 40, 51 while preserving branch and path strings; removed `future` at line 7; `Chunk 4's` -> `Chapter 4's` unlinked second mention at line 9; `planned for Chunk 11` -> `covered in [Chapter 11](11-coalescer.md)` at line 21; `will send` -> `sends` at line 38; linked `[Chapter 6](06-walking-skeleton.md)` and `[Chapter 7](07-pool.md)` at line 40; linked `[Chapter 11](11-coalescer.md)` with present tense at line 73 and unlinked second mention at line 74; linked `[Chapter 4](04-wire-sessions.md)` at line 87). Left untouched: final section `## Narrowed claims and stated limits` (lines 264–276, containing `Chunk 6` at 274–276 and `No reset or proxy binary yet` at 276—untouched per final-section merge rule).
- **Chapter 6 (`06-walking-skeleton.md`)**: 17 fixed (linked Chapters 1–5 at line 3; `Chunk 6` / `this chunk` -> `this chapter` / `Chapter 6` at lines 5, 7, 59, 220; replaced `What is not built yet` / `not built yet` with present-book framing at line 16, linked Chapters 7–13 across lines 18–24, and changed `later chunks` to `later chapters` at line 26; linked `[Chapter 13](13-fleet-and-drain.md)` at line 53, `[Chapter 5](05-classifier.md)` at lines 61 and 90, `[Chapter 7](07-pool.md)` at line 120, and `[Chapter 4](04-wire-sessions.md)` at line 178). Left untouched: `one-chunk credit` / `16 KiB chunks` (line 169: byte reads); final section `## Narrowed claim and stated limits` (lines 276–291, containing `Chunk 7's` at 286, `Chunk 5's` at 287, `Chunks 7–13` / `Chunk 7` at 291—untouched per final-section merge rule).
- **Chapter 6a (`06a-operator-tools.md`)**: 5 fixed (linked `[Chapter 6](06-walking-skeleton.md)` at line 3; `Chunk 6a` -> `This chapter` at line 5; linked Chapters 1–4 at lines 11 and 297; replaced `planned for Chapter 15` with `added in [Chapter 15](15-otlp-exporter.md)` at line 208). Left untouched: `1000 operations planned` in quoted `loadgen` CLI output (line 61); final section `## Stated limits` (lines 301–310, containing `yet` / `Chapter 9` at 303—untouched per final-section merge rule).
- **Chapter 7 (`07-pool.md`)**: 5 fixed (`Chunk 7` -> `This chapter` at lines 18 and 79; linked `[Chapter 6](06-walking-skeleton.md)` at lines 79 and 254; linked `[Chapter 8](08-admission-queues.md)` at line 188). Left untouched: final section `## Stated limits` (no hits).
- **Chapter 8 (`08-admission-queues.md`)**: 7 fixed (`Chunk 8` / `this chunk` -> `this chapter` at lines 5 and 108; replaced `What is not built yet. On this branch...` at line 13 with `Where the neighbouring stages live.` linking `[Chapter 7](07-pool.md)`, `[Chapter 6](06-walking-skeleton.md)`, `[Chapter 9](09-fairness.md)`, and `[Chapter 10](10-adaptive-limit.md)`; linked `[Chapter 6](06-walking-skeleton.md)` at line 95). Left untouched: final section `## Stated limits` (lines 194–203, containing `no fair sharing yet` / `Chapter 9` at 197—untouched per final-section merge rule).
- **Chapter 9 (`09-fairness.md`)**: 7 fixed (linked `[Chapter 8](08-admission-queues.md)` at lines 3 and 137; replaced `What stays ahead.` at line 15 with `Connection to later stages.` linking `[Chapter 10](10-adaptive-limit.md)`, `[Chapter 11](11-coalescer.md)`, `[Chapter 12](12-retry-policy.md)`, and `[Chapter 13](13-fleet-and-drain.md)`; linked `[Chapter 7](07-pool.md)` at line 98). Left untouched: second mention of Chapter 8 in intro (line 7); `will become` / `will be held back` describing algorithm behavior (lines 117, 128); final section `## Stated limits` (no hits).
- **Chapter 10 (`10-adaptive-limit.md`)**: 9 fixed (linked `[Chapter 8](08-admission-queues.md)` at lines 3 and 23, `[Chapter 9](09-fairness.md)` at lines 3, 33, and 95, `[Chapter 7](07-pool.md)` at line 31, `[Chapter 11](11-coalescer.md)` at lines 147 and 234, and `[Chapter 12](12-retry-policy.md)` at line 148; corrected `Chapter 11's safe shape; with sharing on` at line 234 to `[Chapter 5](05-classifier.md)'s safe shape; with [Chapter 11](11-coalescer.md)'s sharing on` because the safe shape is defined in Chapter 5). Left untouched: second mentions of Chapter 9 in intro (line 9) and `## How it works` (line 146); final section `## Stated limits` (lines 257–268, containing `Chapter 11` and `Chapter 12` at 265—untouched per final-section merge rule).
- **Chapter 11 (`11-coalescer.md`)**: 6 fixed (linked `[Chapter 9](09-fairness.md)` and `[Chapter 12](12-retry-policy.md)` at lines 10 and 59; linked `[Chapter 5](05-classifier.md)` at line 23 and `[Chapter 7](07-pool.md)` at line 48). Left untouched: final section `## Stated limits` (lines 323–337, containing runtime `not yet finished` at 326 and `the fleet chapter` at 331—untouched per final-section merge rule).
- **Chapter 12 (`12-retry-policy.md`)**: 6 fixed (linked `[Chapter 10](10-adaptive-limit.md)`, `[Chapter 11](11-coalescer.md)`, and `[Chapter 13](13-fleet-and-drain.md)` in the intro's `What lives in its own chapter` note at line 15; linked `[Chapter 5](05-classifier.md)` at line 36, `[Chapter 7](07-pool.md)` at line 62, and `[Chapter 9](09-fairness.md)` at line 66). Left untouched: final section `## Stated limits` (lines 325–337, containing `their own chapters` at 335—untouched per final-section merge rule).
- **Chapter 13 (`13-fleet-and-drain.md`)**: 3 fixed (linked `[Chapter 7](07-pool.md)` at line 40, `[Chapter 10](10-adaptive-limit.md)` at line 151, and `[Chapter 11](11-coalescer.md)` at line 211). Left untouched: final section `## Stated limits` (lines 339–350, containing `Chapter 7's` at 342—untouched per final-section merge rule).
- **Chapter 14 (`14-benchmarks-and-trade-offs.md`)**: 2 fixed (linked `[Chapter 11](11-coalescer.md)` at line 89 and `[Chapter 13](13-fleet-and-drain.md)` at line 127). Left untouched: second/third mentions of Chapter 11 in `## What the campaign found` (lines 89, 98); `earlier chapters` collective summary reference (line 5); `per reply chunk` (line 126: byte chunk); final section `## Stated limits` (lines 241–249, containing `not yet been re-run` at 245 and `Chapter 11's` at 246—untouched per final-section merge rule).
- **Chapter 15 (`15-otlp-exporter.md`)**: 1 fixed (linked `[Chapter 3](03-observability-spine.md)` at line 183; lines 3 and 18 already linked Chapter 3). Left untouched: final section `## Stated limits` (no hits).

### Commands run

- `grep -n '^# ' book/chapters/*.md` and `grep -n '^## ' book/chapters/*.md`
- `grep -n -i -E 'chapter [0-9]+|chapters [0-9]+|chunk [0-9]+|chunks [0-9]+|later chapter|next chapter|earlier chapter|previous chapter|future chapter|will (be|add|come|land|arrive)|not yet|planned|when it lands|comes later|\]\([^)]*chapters?/|\]\([0-9]{2}[a-z]?-' book/chapters/*.md` (per batch)
- `git ls-files internal/obs/` (to verify `internal/obs/*src` package layout for Chapter 3 line 46)
- Python verification checks over `book/manifest.json` (order and heading titles), all relative links in `book/chapters/*.md` against `git ls-files`, final-section immutability in `git diff -U0 c7e529e HEAD`, and remaining unlinked chapter mentions / `chunk` / future wording before final sections
- `scripts/site.sh` (local site build check)
- `git diff --stat 14b8cb2^ HEAD` and `git status --short`

## Run C — Final README and site front page

### What was written

- **`README.md`** (commit `baa1b97`): Rewritten in Clarity rewrite mode for the finished project. Replaced the "Build in progress" header, the 17-entry chronological chunk log, and the "preface publishes in Chunk 16" note with a finished-project structure: opening and complete status (all sixteen plan chunks built; preface, topic map, and sixteen chapters complete), quick start (prerequisites, binary build/run, local dev stack and operator tools), capability overview (`What it does`), verification model and commands (`How it is tested`), the committed 264-run benchmark table (`Measured numbers`), deliberate boundaries and unmeasured arms (`Limits`), and reading guide (`Where to read more`, linking the preface, topic map, all sixteen chapters, generated docs, extension seams, C4 diagrams, plan, influences, and spec). Kept every existing command verbatim, kept every benchmark number and caveat intact, updated `scripts/fuzz-plant.sh`'s description from 1 planted bug to all 9 planted ordering bugs verified in `scripts/fuzz-plant.sh` lines 88–96, and replaced the making-of phrasing `adversarial test suites` with `fault-checking test suites`.
- **`docs/index.md`** (commit `acec421`): Rewritten in Clarity rewrite mode as the site front page for the finished software. Replaced the Chunk 6-era "Build in progress" list and six-chapter list with final status, a `Where to start` table (preface, topic map, book contents, reference pages, C4 diagrams, plan, influences), a `Reference pages` section linking all eight code-generated contract/registry pages plus `extension-seams.md` and `project-source.md`, present-tense versions of the two settled architecture verdicts, software-only `Key design decisions`, and `Evidence and background` including the committed benchmark campaign.

### Evidence sources and narrowed/omitted claims

- **Making-of cut in `docs/index.md`:** Removed Ruling 1 from the old `What Nick decided` table ("Who reviews Opus's code | Gemini Neon, on this project only; the global rule that only Fable reviews Opus is unchanged elsewhere") and process-approval rows (Rulings 7–8) per Nick's 2026-11-26 making-of cut ruling; retained all software scope decisions (shared reads, no batching, tenant identity, client TLS and `SCRAM-SHA-256`, *Release It!* silent-connection-death handling) and the link to `PLAN.md#18-nicks-rulings-the-decision-record`.
- **No promises of future work:** Replaced "Sharing one kernel across both projects is left as a follow-up outside v1" and "per-tenant roles are a later seam" with "outside v1" to state present behaviour plainly.
- **Unmeasured benchmark arms kept explicit:** Database-leg TLS and the three-instance benchmark arm remain explicitly marked `not measured` in `README.md` (carrying three-instance guarantees from Chapter 13's tier S/R suites).
- **Fuzz-plant count:** Updated `README.md`'s description of `scripts/fuzz-plant.sh` from only `FuzzEngineOps`'s `queued-vanish` bug to all 9 planted ordering bugs after reading `scripts/fuzz-plant.sh` lines 1–99.
- **Cross-page agreement check:** Grepped shared numbers and verified software descriptions across `README.md`, `docs/index.md`, `book/index.md`, and `book/chapters/00-preface.md`. All four agree on Postgres 17, Go 1.26, DuckDB `1.5.x`, Python 3, 16 chapters (1–15 plus 6a) and 16 plan chunks after foundation, 24 error-contract rows, 15 visible session-level SQL reject features, 4 `DISCARD ALL` residues, 1 third-party dependency (`github.com/jackc/pgx/v5`), 64-bit simulator seed, and the 264-run benchmark campaign (263 valid, 1 invalid) on one 4-vCPU VM.

### Commands run

- `go version`, `go build ./...`, `go build -o /tmp/mini-gateway ./cmd/mini-gateway`, `/tmp/mini-gateway -verifier -password example-pw`, `/tmp/mini-gateway -config internal/config/testdata/example.json -check` (confirmed expected missing `server.crt`/`server.key` error matching the README note)
- `go run ./cmd/mini-gateway -h`, `go run ./cmd/loadgen -h`, `go run ./cmd/loadgen -plan 10 -seed 7 -profile errors`, `go run ./cmd/mgctl -h`, `go run ./cmd/mgsim -h`, `go run ./cmd/mgsim list` (confirmed 16 scenarios: 11 `echo-*` + 5 `direct-*`), `go run ./cmd/mgsim run echo-clean -seed 1`
- `go test -timeout 30s -count=1 -run TestConfig ./internal/config/...` and `go test -timeout 30s -race -count=1 -run 'Test.*' ./internal/config/...`
- `python3 /root/.agents/skills/clarity/scripts/strip_markdown.py` + `prose_stats.py` on `README.md` and `docs/index.md`
- Python verification scripts checking all relative links against `git ls-files`, shell command preservation in `README.md`, watched making-of terms, and shared-number agreement across `README.md`, `docs/index.md`, `book/index.md`, and `book/chapters/00-preface.md`
- `scripts/site.sh /tmp/opencode/mg-site-check2` (built 35 pages with exit 0)
- `git diff --stat baa1b97^ HEAD` and `git status --short`

## Fix run — Closing independent check findings 1, 3, 4, 5, 6, 7, and 8

Finding 2 (Chapter 8's deterministic admission head-to-head table row) was left untouched per the brief.

### Findings closed and supporting evidence

- **Finding 1 (Chapters 3, 4, 5 — `scripts/csv-assert.sh` commands; commit `a531e91`):** Replaced root-mode `scripts/csv-assert.sh <root>` invocations (which fail in the finished repository because later chapters' scenarios are absent from `<root>`) with explicit per-scenario `<run-dir> <sql-file>...` calls per `scripts/csv-assert.sh:5`, matching Chapters 11 and 12. Ran each chapter's flush test (`TestScenarioFlush`, `TestScenarioWireFlush`, `TestScenarioClassifierFlush`) and the corrected `scripts/csv-assert.sh` calls (all exit 0), and pasted their exact verbatim output into `book/chapters/03-observability-spine.md` (all 4 direct baseline scenarios with SQL files, 5 SQL files), `book/chapters/04-wire-sessions.md` (`wire-startup-tls`, 3 SQL files; all 24 flushed runs / 92 checks also verified passing via `scripts/report.sh`), and `book/chapters/05-classifier.md` (`classifier-reject-list` and `classifier-reject-only`, 3 SQL files).
- **Finding 3 (Chapter 11 — fleet coalescer bound; commit `5d15de9`):** Updated `book/chapters/11-coalescer.md:336` from "at most `N` reads per burst" to "for a burst inside one flight's lifetime, one read per hot key weakens to at most `N` reads with `relaxed` joins or `2N` reads with `strict` joins (measured in [Chapter 13](13-fleet-and-drain.md))", matching `docs/fleet-guarantees.md:11`. Cross-checked `README.md:104`, `book/chapters/00-preface.md:16`, and `book/chapters/13-fleet-and-drain.md:197,343` (all already state `N` / `2N`).
- **Finding 4 (Chapter 13 — merged-row count; commit `1ab9054`):** Updated `book/chapters/13-fleet-and-drain.md:204` from `1,200` to `1,224` merged rows, matching `docs/fleet-guarantees.md:18`. Cross-checked `README.md`, `docs/index.md`, `book/index.md`, and `book/chapters/*.md` (no other stale `1,200` merged-row references).
- **Finding 5 (README — `make load` exit status; commit `8e46c72`):** Updated `README.md:35` from "Exits `3` with a `SHORTFALL` line" to "When achieved rate falls below target, `loadgen` prints a `SHORTFALL` line and exits `3`, so `make` exits `2`", matching `Makefile:82`, `deploy/dev/load.sh:7,16`, and `cmd/loadgen/main.go:78`. Cross-checked `book/chapters/06a-operator-tools.md:95` (already attributes exit `3` to `loadgen`).
- **Finding 6 (Chapter 6 — TLS-off `-check` fingerprint; commit `da150e5`):** Rebuilt `./cmd/mini-gateway`, copied `internal/config/testdata/example.json` changing only `client_tls.mode` to `"off"`, ran `-check`, and verified `fingerprint a30e7ea3a498b267` (exit 0). Updated `book/chapters/06-walking-skeleton.md:209`. Cross-checked all book pages, `README.md`, and `docs/index.md` for the old fingerprint `4a827a9f43a1174e` (no other occurrences).
- **Finding 7 (Chapter 14 — campaign setup load; commit `5e39060`):** Verified `main/campaign.json` inside `agent_work/chunks/c14-bench/campaign/main.tar.gz` (`"load_at_setup": "2.59 2.76 2.65"`). Updated `book/chapters/14-benchmarks-and-trade-offs.md:73` from "host load 2.2 at setup" to "one-minute host load 2.59 at setup". Cross-checked all book pages, `README.md`, and `docs/index.md` (no other occurrences).
- **Finding 8 (Chapters 3 and 8 — unrecorded timing figures; commits `0713e05` and `65669df`):**
  - **Chapter 3 (`book/chapters/03-observability-spine.md:255-266`):** Reran the `500×` microbenchmarks with `-benchmem` on this shared 4-vCPU VM, replaced the unrecorded `500×` timing and allocation columns with the measured values, removed the making-of column labels (`Builder` / `Prose`), and stated explicitly in the text that the `500×` column is one run on a shared 4-vCPU virtual machine alongside the `2000×` reference range from `agent_work/chunks/c03-obs-spine/NOTES.md:226-235`.
  - **Chapter 8 (`book/chapters/08-admission-queues.md:190`):** Reran `TestTierRAdmissionOverloadWithPgSleep` (`MG_TIER_R=1`) and `scripts/csv-assert.sh` (`admission-conservation.sql`, 0 failures over 3 runs) on this shared 4-vCPU VM, replaced the throughput and max served-wait figures with the newly measured run (`54/s` and `74.45 ms` max served-wait bucket for `timeout`, `55/s` and `327.16 ms` max served-wait bucket for `control-law`, against `60/s` overflow-only baseline), and stated explicitly that it is one run on a shared 4-vCPU virtual machine. (Note: the historical `77.6ms`/`335.5ms` figures existed in `agent_work/chunks/c08-admission/REVIEW-2.md:82` before chunk 7's pool core landed; rerunning gives a fresh retained record on the finished binary.)

### Retained raw outputs for Finding 8

#### Chapter 3 microbenchmarks (`500×`, `-benchmem`)

```text
$ go test -timeout 2m -run '^$' -bench 'Record|Publish' -benchtime 500x -benchmem ./internal/obs/
goos: linux
goarch: amd64
pkg: github.com/nickstrad/mini-gateway/internal/obs
cpu: DO-Regular
BenchmarkRecordCounter-4     	     500	         6.472 ns/op	       0 B/op	       0 allocs/op
BenchmarkRecordHistogram-4   	     500	        20.77 ns/op	       0 B/op	       0 allocs/op
BenchmarkRecordDetail/detail=false-4         	     500	         5.790 ns/op	         0 held-bytes	       0 B/op	       0 allocs/op
BenchmarkRecordDetail/detail=true-4          	     500	       100.9 ns/op	     26416 held-bytes	       0 B/op	       0 allocs/op
BenchmarkPublish/tenants=1/detail=false-4    	     500	    188235 ns/op	   20416 B/op	      15 allocs/op
BenchmarkPublish/tenants=1/detail=true-4     	     500	    150367 ns/op	   21280 B/op	      23 allocs/op
BenchmarkPublish/tenants=32/detail=false-4   	     500	    583834 ns/op	   51136 B/op	      19 allocs/op
BenchmarkPublish/tenants=32/detail=true-4    	     500	   3638165 ns/op	  180082 B/op	     188 allocs/op
BenchmarkPublish/tenants=1000/detail=false-4 	     500	  12440501 ns/op	 1337280 B/op	      26 allocs/op
BenchmarkPublish/tenants=1000/detail=true-4  	     500	  76472436 ns/op	 4542195 B/op	    5041 allocs/op
PASS
ok  	github.com/nickstrad/mini-gateway/internal/obs	47.205s

$ go test -timeout 1m -run '^$' -bench FlushFixture -benchtime 500x -benchmem ./internal/obs/csvflush/
goos: linux
goarch: amd64
pkg: github.com/nickstrad/mini-gateway/internal/obs/csvflush
cpu: DO-Regular
BenchmarkFlushFixture/sync-4         	     500	   1363789 ns/op	   71517 B/op	     122 allocs/op
BenchmarkFlushFixture/async-4        	     500	    232429 ns/op	   23143 B/op	      30 allocs/op
PASS
ok  	github.com/nickstrad/mini-gateway/internal/obs/csvflush	1.601s
```

#### Chapter 8 tier R real-Postgres overload test

```text
$ MG_TIER_R=1 RUN_DIR=/tmp/opencode/c08-tierr-check go test -timeout 2m -count=1 -v -run '^TestTierRAdmissionOverloadWithPgSleep$' ./test/e2e
=== RUN   TestTierRAdmissionOverloadWithPgSleep
=== RUN   TestTierRAdmissionOverloadWithPgSleep/timeout
    c08_tierr_test.go:92: timeout: 329 ok, 5671 shed in 6.142824297s (54/s; the run that sheds only on overflow served 60/s), max served wait bucket 74.448896ms
=== RUN   TestTierRAdmissionOverloadWithPgSleep/control-law
    c08_tierr_test.go:92: control-law: 346 ok, 5654 shed in 6.300233065s (55/s; the run that sheds only on overflow served 60/s), max served wait bucket 327.155712ms
--- PASS: TestTierRAdmissionOverloadWithPgSleep (39.88s)
    --- PASS: TestTierRAdmissionOverloadWithPgSleep/timeout (7.76s)
    --- PASS: TestTierRAdmissionOverloadWithPgSleep/control-law (8.08s)
PASS
ok  	github.com/nickstrad/mini-gateway/test/e2e	51.571s

$ scripts/csv-assert.sh /tmp/opencode/c08-tierr-check/tierr-admission-overload test/analysis/tierr-admission-overload/admission-conservation.sql
NOTE: v1.5.5 (Variegata) d8cdaa33fd; 3 run directories under /tmp/opencode/c08-tierr-check/tierr-admission-overload; 1 SQL files
ok: test/analysis/tierr-admission-overload/admission-conservation.sql over 3 runs
csv-assert: 1 SQL files run, 0 failures; v1.5.5 (Variegata) d8cdaa33fd
```

### Commands run

- `grep -n -E '1,?200|4a827a9f43a1174e|load.*2\.2|2\.2.*load|N reads|77\.6|335\.5' README.md docs/index.md book/index.md book/chapters/*.md` and cross-file greps for `SHORTFALL`, `at most .*N`, `2N`, and `csv-assert`
- `tar -xOf agent_work/chunks/c14-bench/campaign/main.tar.gz main/campaign.json`
- `go build -o /tmp/opencode/mini-gateway ./cmd/mini-gateway` and `/tmp/opencode/mini-gateway -config /tmp/opencode/mg-example-off.json -check`
- `RUN_DIR=... go test -timeout 2m -count=1 -run '^TestScenarioFlush$' ./internal/obs/simrun -seed=1`, `TestScenarioWireFlush`, `TestScenarioClassifierFlush`, and explicit per-scenario `scripts/csv-assert.sh` commands for Chapters 3, 4, and 5 (plus `scripts/report.sh` over all 24 Chapter 4 runs)
- `go test -timeout 2m -run '^$' -bench 'Record|Publish' -benchtime 500x -benchmem ./internal/obs/` and `go test -timeout 1m -run '^$' -bench FlushFixture -benchtime 500x -benchmem ./internal/obs/csvflush/`
- `MG_TIER_R=1 RUN_DIR=/tmp/opencode/c08-tierr-check go test -timeout 2m -count=1 -v -run '^TestTierRAdmissionOverloadWithPgSleep$' ./test/e2e` and `scripts/csv-assert.sh .../tierr-admission-overload test/analysis/tierr-admission-overload/admission-conservation.sql`
- `scripts/site.sh /tmp/opencode/mg-site-fix` (built 35 pages, exit 0)
- `git diff --stat 8e46c72^ HEAD` and `git status --short`

## Chapter 14 provenance run — `b3/full-control-law`

### What changed

- `book/chapters/14-benchmarks-and-trade-offs.md`: added two sentences at the end of `### Headline 3: noisy neighbour and shed attribution (b3)` (not in `## Stated limits`, which is the chapter's final section and was left untouched per the merge-cleanliness rule) recording that the committed `b3/full-control-law` runs predate a correction to when the `control-law` rule inspects the queue head, that the quiet tenant's queue never entered the dropping state in those runs (`0` sheds; `300` of `300` requests succeeded in each of the `12` runs), and that the measured `2.899×` ratio against `fifo` is not affected and the campaign was not re-run.
- `README.md` and `book/chapters/00-preface.md`: checked with `grep` for `control-law`, `b3`, `2.899`, and `noisy`. The preface has no matches; `README.md` line 48 describes the two selectable queue rules and line 93 summarizes `b3`'s unaffected headline numbers while line 86 points to Chapter 14 for caveats. Neither file was changed.

### Evidence and provenance

- Fault mechanism and impact: `work/cr04-head-to-head:agent_work/chunks/cr04-head-to-head/NOTES.md` and `REVIEW-1.md` (answer 2, `Chunk 14 live benchmarks`).
- `2.899×` ratio, `12` valid runs, `300` of `300` quiet requests answered (`spread 0`), and `0` quiet sheds (`1,000,000 ppm` flooder shed share, `spread 0`): verified against `book/chapters/14-benchmarks-and-trade-offs.md` lines 104–108 and `agent_work/chunks/c14-bench/evidence/EVIDENCE.csv` lines 97 and 105–107 (`h3.control-law.quiet_p99_ratio`, `h3.full-control-law.flooder_shed_share_ppm`, `h3.full-control-law.quiet_intended`, `h3.full-control-law.quiet_ok`).
- No claims were narrowed or left out for lack of evidence.

### Commands run

- `git show work/cr04-head-to-head:agent_work/chunks/cr04-head-to-head/NOTES.md | sed -n 1,70p` and `tail -n 30`
- `git show work/cr04-head-to-head:agent_work/chunks/cr04-head-to-head/REVIEW-1.md | grep -n 'Chunk 14 live benchmarks' -A 12`
- `grep -n -i 'control-law\|b3\|2\.899\|noisy' README.md book/chapters/00-preface.md`
- `grep -n 'h3\|b3' agent_work/chunks/c14-bench/evidence/EVIDENCE.csv`
- `PATH=/usr/local/go/bin:$PATH scripts/site.sh /tmp/opencode/mg-site-ch14` (built 35 pages, exit 0)
- `git diff --stat HEAD~1 HEAD` and `git status --short`

- **Follow-up narrowing (`book/chapters/14-benchmarks-and-trade-offs.md`, line 110):** narrowed the claim that the recorded `2.899×` `b3/full-control-law` ratio is "not affected" by the later queue-head inspection correction to state that the rule never dropped on the quiet tenant's queue (`0` sheds, `300` of `300` ok across `12` runs), post-correction quiet-tenant latency was not measured because flooder drop timing on shared DB connections changes slightly, `2.899×` measures the earlier behaviour (campaign not re-run), and a shift below the `2×` margin is not expected given the `10.3%` A/A noise floor (checked against ch. 14 lines 104–108, 145 and finding N1 in `/root/runs/zgateway-p2-c16-CHECK-2.md`).
- **Verification:** `grep -n 'N1' -A 5 /root/runs/zgateway-p2-c16-CHECK-2.md`, `PATH=/usr/local/go/bin:$PATH scripts/site.sh /tmp/opencode/mg-site-ch14b` (built 35 pages, exit 0), `git diff --stat HEAD^ HEAD`, and `git status --short`.

## Run D — Chapter 12 real-Postgres retry-storm transcript

### What changed

- **`book/chapters/12-retry-policy.md`** (`### Tier R against live Postgres 17`, lines 303–321; `## Stated limits` at lines 325–337 untouched):
  - Added one sentence before the transcript stating what must be running for the command (a reachable Docker daemon with the `postgres:17` image; the `test/e2e` harness starts a throwaway container, compiles `mini-gateway`, and removes the container on exit).
  - Replaced the stale `TestTierRRetryStorm` transcript (`c12_tierr_test.go:184`, `off:` / `on:` prefixes) with a live run from the current code (`MG_TIER_R=1 RUN_DIR=/tmp/mg-c12-tierr go test -timeout 3m -count=1 -v -run '^TestTierRRetryStorm$' ./test/e2e`, showing `c12_tierr_test.go:238`, `off-1:` / `on-1:`, `30` kills / `3799` ops / `3794` ok / `map[08007:5]` / `1030 of 1030 ok`, `25` kills / `4506` ops / `4500` ok / `map[08007:6]` / `1006 of 1006 ok`, `17.04s` test / `22.882s` package).
  - Updated all surrounding numbers derived from the transcript and its CSVs (`1,030/1,030` under `off`, `1,006/1,006` under `on`; `5` offered / `0` retried under `off`, `6` offered / `0` retried under `on`, `forwards == attempts`: `3,799` and `4,506`).
  - Added three sentences explaining the storm-repeat guard (`tierRRetryStorms = 5`, per-storm row and log tags `off-1`/`on-1`, all checks run on every storm, logging and repeating with a fresh gateway and storm when a storm interrupts no statement in flight, failing with `the storm tested nothing` if all five miss, and why: in 1 of 43 recorded storms none landed on an active query), linking `test/e2e/c12_stormguard_test.go`.
- **Book-wide check:** grepped `book/`, `README.md`, and `docs/index.md` for `c12_tierr_test.go:1`, `tested nothing`, and `off: [0-9]* kills`; no other stale lines existed outside Chapter 12.

### Evidence sources and narrowed/omitted claims

- Live transcript, timings, kill/operation/recovery counts: run directly via `MG_TIER_R=1 RUN_DIR=/tmp/mg-c12-tierr go test -timeout 3m -count=1 -v -run '^TestTierRRetryStorm$' ./test/e2e` against Docker Postgres 17.
- CSV `offered`/`retries`/`attempts`/`forwards` counts (`3799`/`5`/`0`/`3799` for `off-1`, `4506`/`6`/`0`/`4506` for `on-1`) and SQL assertions (`budget.sql`, `conservation.sql` over 2 runs, 0 failures): verified directly with `scripts/csv-assert.sh` and DuckDB over `/tmp/mg-c12-tierr/tierr-retry-storm/gw-tier-r/*/metrics.csv`.
- Storm-repeat guard behaviour, `tierRRetryStorms = 5`, and `1 of 43 recorded storms` miss rate: verified in `test/e2e/c12_tierr_test.go` lines 158–245 and `agent_work/chunks/issue1-storm-guard/NOTES.md` lines 18–37 and 110–112.
- No claims were narrowed or left out for lack of evidence.

### Commands run

- `PATH=/usr/local/go/bin:$PATH MG_TIER_R=1 RUN_DIR=/tmp/mg-c12-tierr go test -timeout 3m -count=1 -v -run '^TestTierRRetryStorm$' ./test/e2e`
- `scripts/csv-assert.sh /tmp/mg-c12-tierr test/analysis/tierr-retry-storm/*.sql` and DuckDB query over `/tmp/mg-c12-tierr/tierr-retry-storm/gw-tier-r/*/metrics.csv`
- `grep -rn "c12_tierr_test.go:1\|tested nothing\|off: [0-9]* kills" book README.md docs/index.md`
- `PATH=/usr/local/go/bin:$PATH scripts/site.sh /tmp/opencode/mg-site-prose-d` (built 35 pages, exit 0)
- `git diff --stat HEAD^ HEAD` and `git status --short`

## Run E — Plan anchor corrections

### What changed

How heading ids are generated: `scripts/site.sh` invokes `.github/scripts/build_site.py`, which renders Markdown with Python-Markdown's `toc` extension (`toc.slugify`). Non-word characters such as `→` are removed and adjacent spaces collapse to a single `-`.

Three links from chapters into `PLAN.md` had anchors matching no `id` in the built `plan.html`:

- **`book/chapters/06-walking-skeleton.md` (line 57):**
  - Old target: `../../PLAN.md#101-the-request-path`
  - New target: `../../PLAN.md#101-patterns-adopted-adapted-rejected`
  - Section number kept (`10.1`): `PLAN.md` lines 611–616 (`### 10.1 Patterns: adopted, adapted, rejected`, `Fail fast` row) define the fixed fail-fast pipeline (`parse and classify → reject list → draining → breaker → rate gate → coalescer join → queue → lease`); `docs/extension-seams.md` line 16 cites `PLAN.md 10.1` for the same pipeline.
  - Built-page verification: `grep -o 'id="101-patterns-adopted-adapted-rejected"' /tmp/mg-site-anchors/plan.html` → `id="101-patterns-adopted-adapted-rejected"`.
- **`book/chapters/15-otlp-exporter.md` (line 35):**
  - Old target: `../../PLAN.md#79-the-production-chain-otlp--opentelemetry-collector--prometheus`
  - New target: `../../PLAN.md#79-the-production-chain-otlp-opentelemetry-collector-prometheus`
  - Section number kept (`7.9`): `PLAN.md` line 481 (`### 7.9 The production chain: OTLP → OpenTelemetry Collector → Prometheus`); Python-Markdown collapses the spaces around `→` to single hyphens.
  - Built-page verification: `grep -o 'id="79-the-production-chain-otlp-opentelemetry-collector-prometheus"' /tmp/mg-site-anchors/plan.html` → `id="79-the-production-chain-otlp-opentelemetry-collector-prometheus"`.
- **`book/chapters/15-otlp-exporter.md` (line 352, inside `## Stated limits` — link target only):**
  - Old target: `../../PLAN.md#74-cardinality-and-the-prometheus-route`
  - New target: `../../PLAN.md#74-label-policy`
  - Section number kept (`7.4`): `PLAN.md` lines 383–385 (`### 7.4 Label policy`) are the sole section defining `obs.prom_tenant_max` and `obs.export_buckets`.
  - Built-page verification: `grep -o 'id="74-label-policy"' /tmp/mg-site-anchors/plan.html` → `id="74-label-policy"`.

All other `PLAN.md#…` links across `book/`, `README.md`, and `docs/index.md` were checked against the built `plan.html`: 31 links covering 15 distinct anchors, 0 broken after the three edits.

### Evidence sources and narrowed/omitted claims

- Heading text, fail-fast pipeline definition, and `obs.prom_tenant_max`/`obs.export_buckets` definitions: `PLAN.md` lines 383–385, 481, and 611–616; cross-checked against `docs/extension-seams.md` lines 15–17.
- Anchor generation rule: `.github/scripts/build_site.py` line 304 (`markdown.Markdown(extensions=["tables", "fenced_code", "sane_lists", "toc"], ...)`) and local site build into `/tmp/mg-site-anchors`.
- No prose wording was changed and no claims were narrowed or left out.

### Commands run

- `grep -n '^#' PLAN.md`, `grep -in -E 'fail[- ]fast|pipeline|request path' PLAN.md`, and `grep -n -E 'prom_tenant_max|export_buckets' PLAN.md`
- `grep -rno 'PLAN\.md#[^)]*' book README.md docs/index.md | sort -u -t: -k3`
- `PATH=/usr/local/go/bin:$PATH scripts/site.sh /tmp/mg-site-anchors` (built 35 pages, exit 0)
- `grep -o 'id="101-patterns-adopted-adapted-rejected"' /tmp/mg-site-anchors/plan.html`, `grep -o 'id="74-label-policy"' /tmp/mg-site-anchors/plan.html`, `grep -o 'id="79-the-production-chain-otlp-opentelemetry-collector-prometheus"' /tmp/mg-site-anchors/plan.html`
- Python check verifying all 31 `PLAN.md#…` links across `book/`, `README.md`, and `docs/index.md` against `id="…"` in `/tmp/mg-site-anchors/plan.html` (0 broken)
- `git diff --stat HEAD^ HEAD` and `git status --short`
