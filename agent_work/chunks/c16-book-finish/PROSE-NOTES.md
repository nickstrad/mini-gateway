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
