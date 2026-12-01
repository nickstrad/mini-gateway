# Chunk 16 — Book finish (orchestrator brief)

PLAN.md "Chunk 16 — Book finish" and section 15. Assembly and polish only: the sixteen
chapters (1–15 and 6a) are live; this chunk makes them one book. No product code, no test
code, no change to `docs/c4/`, the generated contract pages, PLAN.md or the site builder.

Worktree `/root/Software/mini-gateway-work/c16`, branch `work/c16-book-finish`.

## Work, by seat

- **Neon (prose seat, Clarity skill in every run; three small runs, in order):**
  - Run A — `book/chapters/00-preface.md` (the preface, with the topic map as a section of
    it), its `book/manifest.json` entry set to `live` with its final title, and
    `book/index.md` brought to its final state.
  - Run B — chapter order and cross-references: every reference from one chapter to
    another names the right chapter and links to it; stale "a later chapter will" wording
    about parts that are now written is replaced by the reference.
  - Run C — the final `README.md` and the site front page `docs/index.md`.
- **Astra (independent check, after the Neon runs):** every command in the README and the
  book runs; every stated number matches the evidence files. Report only; it edits nothing.
- **Neon (one fix run):** closes what Astra's check found — a wrong command or number is
  corrected from the evidence; a claim with no evidence is narrowed or removed.
- **Fable (orchestrator):** the final C4 pass (as built), the final gate run, the link
  check of every site URL, the landing.

## Rules for every prose run

1. The prose describes the software, never how it was made (no agents, seats, reviews,
   attacks, repair rounds). Open decisions listed in STATE.md are not settled here: the
   book states each as the software's present behaviour.
2. Nothing stronger than the evidence: a number or command in new text is one the writer
   ran or read in a chapter, in `agent_work/chunks/*/NOTES.md` or in an evidence file.
3. Existing chapters are changed as little as the task needs. Nothing is appended after a
   chapter's last section and no chapter's final section is edited: a separate branch adds
   a section "The C4 diagrams this chapter adds" at the end of chapters 1–14 and must merge
   cleanly afterwards.
4. Paths a prose run may change: `book/`, `README.md`, `docs/index.md`, `docs/knowledge/*.md`
   and `agent_work/chunks/c16-book-finish/PROSE-NOTES.md` (rule file
   `tools/lint-rules/prose-paths.txt`; the final gate refuses anything else).

## Landing

All site pages return 200; unsupported claims closed; STATE.md says done.
