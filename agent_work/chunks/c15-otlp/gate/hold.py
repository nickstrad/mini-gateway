#!/usr/bin/env python3
# Usage: hold.py <result.json> <images.lock> <tip>
#        hold.py --canaries <result.json> <images.lock> <tip>
# Checks that the recorded chain result is a passing, untampered run of the code at <tip>.
# Exit 0 held, 1 not held (each problem printed). With --canaries, every tampering class
# is planted in a copy and must be refused; exit 1 if one passes.
import copy
import json
import re
import subprocess
import sys

SCHEMA = "mini-gateway/obs-chain-result"
VERSION = 1
CHAIN_PATHS = [
    "internal/obs/otlp",
    "internal/obs/promtext",
    "internal/obs/self.go",
    "internal/obs/merge.go",
    "internal/obs/csvflush",
    "internal/shell",
    "internal/config",
    "cmd/mini-gateway",
    "deploy/obs-dev",
    "scripts/obs-chain.sh",
    "test/analysis/obs-chain",
    "test/e2e/realtier.go",
    "test/e2e/realenv.go",
    ":(glob)test/e2e/c15_*",
]
SHA = re.compile(r"^[0-9a-f]{40}$")


def git(*args):
    return subprocess.run(["git", *args], capture_output=True, text=True)


def lock_lines(path):
    return sorted(l.strip() for l in open(path) if l.strip() and not l.startswith("#"))


def digest_of(ref):
    name, _, digest = ref.partition("@")
    return name.rsplit(":", 1)[0] + "@" + digest if digest else ""


def problems(r, lock, tip):
    out = []
    if not isinstance(r, dict):
        return ["the result is not a JSON object"]
    if r.get("schema") != SCHEMA:
        out.append("schema is %r, not %r" % (r.get("schema"), SCHEMA))
    if r.get("version") != VERSION:
        out.append("version is %r, not %d" % (r.get("version"), VERSION))
    if r.get("status") != "pass":
        out.append("status is %r, not pass" % r.get("status"))
    if r.get("tree_clean") is not True:
        out.append("tree_clean is %r: the run was not of a committed tree" % r.get("tree_clean"))
    checks = r.get("checks")
    if not isinstance(checks, list) or not checks:
        out.append("no checks recorded")
    else:
        for i, c in enumerate(checks):
            if not isinstance(c, dict) or c.get("verdict") != "pass" or c.get("problems"):
                out.append("check %d (%s) did not pass" % (i, c.get("name") if isinstance(c, dict) else c))
    images = r.get("images") if isinstance(r.get("images"), dict) else {}
    if sorted(images.get("refs") or []) != lock:
        out.append("image refs %s differ from images.lock %s" % (images.get("refs"), lock))
    want = sorted(digest_of(l) for l in lock)
    if "" in want or sorted(images.get("digests") or []) != want:
        out.append("image digests %s differ from images.lock %s" % (images.get("digests"), want))
    commit = r.get("commit")
    if not isinstance(commit, str) or not SHA.match(commit):
        out.append("commit %r is not a full commit id" % (commit,))
        return out
    if git("merge-base", "--is-ancestor", commit, tip).returncode != 0:
        out.append("commit %s is not an ancestor of %s" % (commit, tip))
        return out
    d = git("diff", "--name-only", commit, tip, "--", *CHAIN_PATHS)
    if d.returncode != 0:
        out.append("cannot diff %s..%s: %s" % (commit, tip, d.stderr.strip()))
    elif d.stdout.strip():
        out.append("the chain's paths changed since %s; run scripts/obs-chain.sh again: %s"
                   % (commit, " ".join(d.stdout.split())))
    return out


def stale_commit(tip):
    for path in ("internal/obs/promtext", "internal/obs/otlp"):
        c = git("rev-list", "-1", tip, "--", path).stdout.strip()
        if c and git("rev-parse", "--verify", "-q", c + "^").returncode == 0:
            return git("rev-parse", c + "^").stdout.strip()
    return ""


def canaries(r, lock, tip):
    def with_(f):
        x = copy.deepcopy(r)
        f(x)
        return x

    planted = {
        "a failing check under status pass": with_(lambda x: x["checks"][0].update(verdict="fail")),
        "a check with problems": with_(lambda x: x["checks"][-1].update(problems=["planted"])),
        "no checks": with_(lambda x: x.update(checks=[])),
        "status fail": with_(lambda x: x.update(status="fail")),
        "a dirty tree": with_(lambda x: x.update(tree_clean=False)),
        "a symbolic commit": with_(lambda x: x.update(commit="HEAD")),
        "a short commit": with_(lambda x: x.update(commit=x["commit"][:12])),
        "a bogus digest": with_(lambda x: x["images"].update(digests=["bogus@sha256:0000"])),
        "a bogus ref": with_(lambda x: x["images"].update(refs=["bogus:1@sha256:0000"])),
        "another schema": with_(lambda x: x.update(schema="other")),
        "another version": with_(lambda x: x.update(version=2)),
        "a commit not on the branch": with_(lambda x: x.update(commit="0" * 40)),
    }
    stale = stale_commit(tip)
    if not stale:
        print("canary: no commit before a chain path change to plant")
        return 1
    planted["a result older than a chain path change (" + stale[:12] + ")"] = with_(lambda x: x.update(commit=stale))
    bad = 0
    known = set(problems(r, lock, tip))
    for name, x in planted.items():
        if not set(problems(x, lock, tip)) - known:
            print("canary: the hold passed %s" % name)
            bad = 1
    for p in ("internal/obs/promtext", "internal/obs/self.go", "internal/obs/merge.go", "internal/obs/csvflush",
              "test/e2e/realtier.go", "test/e2e/realenv.go"):
        if p not in CHAIN_PATHS:
            print("canary: %s is not a chain path" % p)
            bad = 1
    return bad


def main(argv):
    canary = argv[:1] == ["--canaries"]
    if canary:
        argv = argv[1:]
    if len(argv) != 3:
        print(__doc__ or "usage: hold.py [--canaries] <result.json> <images.lock> <tip>")
        return 2
    try:
        r = json.load(open(argv[0]))
    except (OSError, ValueError) as e:
        print("chain: %s does not parse: %s" % (argv[0], e))
        return 1
    lock = lock_lines(argv[1])
    if canary:
        return canaries(r, lock, argv[2])
    ps = problems(r, lock, argv[2])
    for p in ps:
        print("chain: " + p)
    if ps:
        return 1
    print(r["commit"])
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
