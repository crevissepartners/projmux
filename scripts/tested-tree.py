#!/usr/bin/env python3
"""Tell whether a pull request's CI already passed exactly this git tree.

The last job of ci.yml, `Test`, leaves an artifact named after the tree it
tested. This prints `tested=true` when such an artifact belongs to a pull
request run of ci.yml, from this repository, that finished successfully.
Whatever cannot be confirmed prints `tested=false`, so the caller tests again.
"""

from __future__ import annotations

import argparse
import json
import subprocess
import sys


def api(path: str) -> dict:
    completed = subprocess.run(
        ["gh", "api", path], check=True, stdout=subprocess.PIPE, text=True, timeout=60
    )
    return json.loads(completed.stdout)


def passing_run(repo: str, tree: str) -> str | None:
    listing = api(f"repos/{repo}/actions/artifacts?name=tested-tree-{tree}&per_page=100")
    for artifact in listing["artifacts"]:
        if artifact["name"] != f"tested-tree-{tree}":
            continue
        run = api(f"repos/{repo}/actions/runs/{artifact['workflow_run']['id']}")
        if (
            run["path"].split("@")[0] == ".github/workflows/ci.yml"
            and run["event"] == "pull_request"
            and run["status"] == "completed"
            and run["conclusion"] == "success"
            and (run["head_repository"] or {}).get("full_name") == repo
        ):
            return run["html_url"]
    return None


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo", required=True)
    parser.add_argument("--tree", required=True)
    args = parser.parse_args()
    try:
        url = passing_run(args.repo, args.tree)
    except Exception as exc:  # any doubt at all means the tests run
        print(f"tested tree: lookup failed, testing again: {exc!r}", file=sys.stderr)
        url = None
    if url:
        print(f"tested tree: {args.tree} passed in {url}", file=sys.stderr)
    else:
        print(f"tested tree: no passing pull request run for {args.tree}", file=sys.stderr)
    print(f"tested={'true' if url else 'false'}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
