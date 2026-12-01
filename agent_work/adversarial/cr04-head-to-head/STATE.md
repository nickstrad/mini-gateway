# CR-4 adversarial harness state

Goal/spec: complete `/root/briefs/zgateway-p2-cr04-adversarial.md` against builder
`0a459d781aa8fe4fb0932749838a094ef2b6220c`.

Status: complete; 16 held, 0 broken. See RESULTS.md and validation.json.

Done: independent core and engine attacks; eight overlay canaries; default,
race and vet checks. This folder's git history identifies the delivery commit.
No tags, product changes or pending repairs.

In progress: none. Next: coordinator review/landing outside this seat's remit.
Open decisions/blockers: none.

Resume: branch `work/cr04-adv`, worktree `/root/Software/mini-gateway-work/cr04-adv`.
No detached jobs. Re-run the four commands in RESULTS.md if further verification
is needed. `mutations.py` is the reusable overlay canary runner; it records
mutation-results.txt and deletes its temporary overlays on exit. Only this
folder may be edited under this brief; do not update root STATE.md or INDEX.md.
