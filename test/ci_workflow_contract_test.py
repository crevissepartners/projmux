from __future__ import annotations

import copy
import importlib.util
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch


ROOT = Path(__file__).resolve().parents[1]


def workflow_job(workflow: str, job: str) -> str:
    lines = workflow.splitlines()
    marker = f"  {job}:"
    try:
        start = lines.index(marker) + 1
    except ValueError as exc:
        raise AssertionError(f"workflow job is missing: {job}") from exc
    end = next(
        (
            index
            for index in range(start, len(lines))
            if lines[index].startswith("  ")
            and not lines[index].startswith("   ")
        ),
        len(lines),
    )
    return "\n".join(lines[start:end])


def workflow_step(job: str, name: str) -> str:
    lines = job.splitlines()
    marker = f"      - name: {name}"
    if lines.count(marker) != 1:
        raise AssertionError(f"workflow step must occur exactly once: {name}")
    start = lines.index(marker) + 1
    end = next(
        (
            index
            for index in range(start, len(lines))
            if lines[index].startswith("      - ")
        ),
        len(lines),
    )
    return "\n".join(lines[start:end])


def step_script(step: str) -> str:
    lines = step.splitlines()
    run_at = next(
        index for index, line in enumerate(lines) if line.startswith("        run: ")
    )
    command = lines[run_at].removeprefix("        run: ")
    if command != "|":
        return command
    body: list[str] = []
    for line in lines[run_at + 1 :]:
        if line.strip() and not line.startswith("          "):
            break
        body.append(line[10:])
    return "\n".join(body)


UNIT_TEST_COMMAND = 'TMPDIR="$tmpdir" PROJMUX_REAL_TMUX_STRICT=1 make test'
UNIT_TEST_MKDIR = 'mkdir -p "$tmpdir"'
UNIT_TEST_ECHO = 'echo "TMPDIR=$tmpdir (${#tmpdir} bytes)"'
UNIT_TEST_TMPDIR_MIN_BYTES = 100
TMUX_INSTALL = "sudo apt-get install --yes tmux"


def unit_test_tmpdir(script: str) -> str:
    """Return the TMPDIR the unit test step script sets, or fail on any drift."""
    lines = script.strip("\n").split("\n")
    if len(lines) != 4:
        raise AssertionError(f"unit test step must be exactly four lines, got {lines!r}")
    match = re.fullmatch(r"tmpdir=(/[^\s\"'$`]+)", lines[0])
    if match is None:
        raise AssertionError(f"unit test step must set an absolute tmpdir, got {lines[0]!r}")
    tmpdir = match.group(1)
    if len(tmpdir.encode()) < UNIT_TEST_TMPDIR_MIN_BYTES:
        raise AssertionError(
            f"unit test TMPDIR must be at least {UNIT_TEST_TMPDIR_MIN_BYTES} bytes,"
            f" got {len(tmpdir.encode())}: {tmpdir!r}"
        )
    expected = [UNIT_TEST_MKDIR, UNIT_TEST_ECHO, UNIT_TEST_COMMAND]
    if lines[1:] != expected:
        raise AssertionError(
            f"unit test step must run exactly {expected!r} after tmpdir=, got {lines[1:]!r}"
        )
    return tmpdir


def assert_job_runs_real_tmux_strict(job: str) -> None:
    """Fail unless a unit test job installs tmux and runs strict unit tests.

    The real-tmux Go tests skip without tmux. The job installs tmux before the
    tests and runs them with PROJMUX_REAL_TMUX_STRICT=1, so a missing tmux
    fails the job instead of counting skipped tests as a pass.

    The tests also run under a created TMPDIR of at least 100 bytes, printed
    with its length. A unix socket path has a platform bound (Linux 108B,
    macOS 104B), and the runner's short default TMPDIR would hide a socket test
    under t.TempDir() that breaks on a longer TMPDIR such as macOS's; at 100
    bytes a socket under t.TempDir() has almost no room left under either.

    The CI Unit Tests job and the Release Unit Tests job both hold this part.
    """
    if re.search(r"(?m)^\s+(?:if|continue-on-error|env):", job):
        raise AssertionError("unit job must not use if:, continue-on-error:, or env:")
    for needle in ("uses: actions/setup-go@", "go-version-file: go.mod"):
        if needle not in job:
            raise AssertionError(f"unit job is missing: {needle}")

    test = workflow_step(job, "Run unit tests")
    unit_test_tmpdir(step_script(test))

    install = workflow_step(job, "Install tmux")
    install_script = step_script(install)
    if TMUX_INSTALL not in install_script.splitlines():
        raise AssertionError(f"Install tmux step must run: {TMUX_INSTALL}")
    if "tmux -V" not in install_script:
        raise AssertionError("Install tmux step must print tmux -V")
    if re.search(r"(?m)^\s+(?:if|continue-on-error):", install):
        raise AssertionError("Install tmux step must not be conditional")

    order = ["go-version-file: go.mod", "      - name: Install tmux", UNIT_TEST_COMMAND]
    positions = [job.index(needle) for needle in order]
    if positions != sorted(positions):
        raise AssertionError(f"unit job steps must run in order: {order}")


def real_tmux_strict_mutations(job: str) -> dict[str, str]:
    """Return drifted copies of a job that assert_job_runs_real_tmux_strict rejects."""
    install_marker = "      - name: Install tmux\n"
    install_block = install_marker + workflow_step(job, "Install tmux") + "\n"
    test_marker = "      - name: Run unit tests\n"
    test_block = test_marker + workflow_step(job, "Run unit tests") + "\n"
    if job.count(install_block) != 1 or job.count(test_block) != 1:
        raise AssertionError("Install tmux and Run unit tests must each occur once")
    tmpdir = unit_test_tmpdir(step_script(workflow_step(job, "Run unit tests")))
    without_install = job.replace(install_block, "")
    return {
        "install step removed": without_install,
        "apt-get install line removed": job.replace(f"          {TMUX_INSTALL}\n", ""),
        "strict prefix stripped": job.replace(
            UNIT_TEST_COMMAND, 'TMPDIR="$tmpdir" make test'
        ),
        "strict moved into env": job.replace(
            test_block,
            test_block.replace(
                "        run: |\n",
                "        env:\n"
                "          PROJMUX_REAL_TMUX_STRICT: \"1\"\n"
                "        run: |\n",
            ).replace(UNIT_TEST_COMMAND, 'TMPDIR="$tmpdir" make test'),
        ),
        "install after test": without_install.replace(
            test_block, test_block + install_block
        ),
        "long TMPDIR dropped": job.replace(
            UNIT_TEST_COMMAND, "PROJMUX_REAL_TMUX_STRICT=1 make test"
        ),
        "short TMPDIR": job.replace(f"tmpdir={tmpdir}\n", "tmpdir=/tmp/projmux-unit\n"),
        # A literal 99 bytes, not the constant, so lowering the floor itself
        # fails here.
        "TMPDIR one byte under the floor": job.replace(
            f"tmpdir={tmpdir}\n", f"tmpdir={tmpdir[:99]}\n"
        ),
        "TMPDIR not created": job.replace(f"          {UNIT_TEST_MKDIR}\n", ""),
        "TMPDIR length not printed": job.replace(f"          {UNIT_TEST_ECHO}\n", ""),
    }


SHARD_TEST_COMMAND = ('TMPDIR="$tmpdir" PROJMUX_REAL_TMUX_STRICT=1 make test-unit-shard '
                      'UNIT_SHARD=${{ matrix.shard }} UNIT_EVIDENCE_DIR=.bin/unit-evidence/${{ matrix.shard }}')


def assert_shard_runs_real_tmux_strict(job: str) -> None:
    # Evidence uploads are conditional; the test/install steps must never be.
    marker = "      - name: Preserve unit inventory and results"
    body = job.split(marker)[0]
    if SHARD_TEST_COMMAND not in body:
        raise AssertionError("unit shard must invoke the canonical shard target")
    assert_job_runs_real_tmux_strict(body.replace(SHARD_TEST_COMMAND, UNIT_TEST_COMMAND))


def assert_unit_children(workflow: str) -> None:
    for child in ("unit-app", "unit-rest"):
        assert_shard_runs_real_tmux_strict(workflow_job(workflow, child))
    contracts = workflow_job(workflow, "unit-contracts")
    unit_test_tmpdir(step_script(workflow_step(contracts, "Run non-Go test contracts")).replace("make test-contracts", "make test"))
    if re.search(r"(?m)^\s+(?:if|continue-on-error|env):", contracts):
        raise AssertionError("contract/static gates must be unconditional")
    for name, command in (("Check pinned deadcode baseline", "make deadcode"),
                          ("Vet", "make vet")):
        if step_script(workflow_step(contracts, name)) != command:
            raise AssertionError(f"missing contract/static gate: {command}")



GITHUB_COM_ONLY = "github.server_url == 'https://github.com'"
UPLOAD_STEP_STATUS = {
    "Preserve unit inventory and results": "always()",
    "Preserve inventory comparison": "success()",
    "Upload scanner evidence": "always()",
    "Upload contract evidence": "always()",
    "Preserve failing attempt evidence": "failure()",
    "Preserve passing attempt evidence": "success()",
    # Only a pull request run counts; without a status function it needs success.
    "Record the tested tree": "github.event_name == 'pull_request'",
}


def workflow_jobs(workflow: str) -> dict[str, str]:
    lines = workflow.splitlines()
    try:
        start = lines.index("jobs:") + 1
    except ValueError as exc:
        raise AssertionError("workflow has no jobs: section") from exc
    job_ids = []
    for line in lines[start:]:
        if line and not line.startswith(" "):
            break
        match = re.fullmatch(r"  ([A-Za-z0-9_-]+):", line)
        if match:
            job_ids.append(match.group(1))
    return {job_id: workflow_job(workflow, job_id) for job_id in job_ids}


def job_steps(job: str) -> list[str]:
    lines = job.splitlines()
    try:
        start = lines.index("    steps:") + 1
    except ValueError:
        return []
    steps: list[list[str]] = []
    for line in lines[start:]:
        if line.startswith("    ") and not line.startswith("     "):
            break
        if line.startswith("      - "):
            steps.append([])
        if steps:
            steps[-1].append(line)
    return ["\n".join(step) for step in steps]


def step_field(step: str, key: str) -> str | None:
    values = [
        line.split(":", 1)[1].strip()
        for line in step.splitlines()
        if line.startswith((f"      - {key}: ", f"        {key}: "))
    ]
    if len(values) > 1:
        raise AssertionError(f"workflow step repeats {key}: {values}")
    return values[0] if values else None


def artifact_upload_steps(workflow: str) -> list[tuple[str, str, str]]:
    return [
        (job_id, step_field(step, "name") or "", step)
        for job_id, job in workflow_jobs(workflow).items()
        for step in job_steps(job)
        if (step_field(step, "uses") or "").startswith("actions/upload-artifact@")
    ]


def assert_artifact_uploads_run_only_on_github_com(workflow: str) -> int:
    uploads = artifact_upload_steps(workflow)
    if not uploads:
        raise AssertionError("workflow has no actions/upload-artifact steps")
    for job_id, name, step in uploads:
        where = f"job {job_id!r} step {name!r}"
        if name not in UPLOAD_STEP_STATUS:
            raise AssertionError(
                f"{where}: unknown upload step; pin its status function in "
                "UPLOAD_STEP_STATUS"
            )
        condition = step_field(step, "if")
        if condition is None:
            raise AssertionError(f"{where}: upload step has no if:")
        parts = [part.strip() for part in condition.split("&&")]
        expected = [UPLOAD_STEP_STATUS[name], GITHUB_COM_ONLY]
        if parts != expected:
            raise AssertionError(
                f"{where}: if must be {' && '.join(expected)!r}, got {condition!r}"
            )
    return len(uploads)


DARWIN_TEST_COMPILE_STEP = "Compile every test package without running it"
DARWIN_TEST_COMPILE_COMMAND = "go test -exec /usr/bin/true -count=1 -run '^$' ./..."


# Original Darwin commands: selectors, package order and flags are a coverage contract.
DARWIN_COMMANDS = {
    "darwin-build": {
        "Compile and test native key adapter": (
            'go test ./internal/platformkeys\ngo build ./cmd/projmux'
        ),
        "Exercise owned process lifetime and Claude streams": (
            'go test -race -v -count=1 -timeout=300s ./internal/integrations/processhost'
        ),
        "Compile every test package without running it": (
            "go test -exec /usr/bin/true -count=1 -run '^$' ./..."
        ),
        "Exercise detached process CLI lifetime boundaries": (
            r'''go build -tags=projmux_process_cli_regression -o "$RUNNER_TEMP/projmux-regression" ./cmd/projmux
go test -c -o "$RUNNER_TEMP/app.test" ./internal/app
export PMX_TEST_CLI="$PWD/projmux" PMX_TEST_CLAUDE_REGRESSION_CLI="$RUNNER_TEMP/projmux-regression"
cd internal/app
detached() { "$RUNNER_TEMP/app.test" -test.v -test.count=1 -test.timeout=180s "$@"; }
idle_log="$RUNNER_TEMP/idle-sleep.log"
detached -test.run '^TestDetachedProcessIdleSleep' >"$idle_log" 2>&1 &
idle=$!
status=0
detached -test.run '^TestDetached(Process|Create|OwnerLog|Identity|Stop)' -test.skip '^TestDetachedProcessIdleSleep' || status=$?
wait "$idle" || status=$?
cat "$idle_log"
[ "$(grep -c '^--- PASS: TestDetachedProcessIdleSleep' "$idle_log")" -eq 2 ] || status=1
exit "$status"'''
        ),
    },
    "darwin-process": {
        "Exercise process Claude binding and endpoint receipts": (
            'go test -race -v -count=1 -timeout=300s -run '
            '"^TestClaudeProcess|^TestProcessClaudeRoute" ./internal/app '
            './internal/core/metadata'
        ),
        "Verify process Codex binding and receipt fixtures": (
            'go test -race -v -count=1 -timeout=120s -run '
            '"^TestCodexProcess|^TestProcessCodexRoute" ./internal/app '
            './internal/core/metadata'
        ),
        "Verify process attention store and consumer fixtures": (
            "go test -race -v -count=1 -timeout=120s -run '^TestProcessAttention' "
            './internal/app'
        ),
        "Verify typed process inventory, convergence, and admission": (
            'go test -race -v -count=1 -timeout=120s -run '
            "'^TestProcessInventory|^TestProcessAdmission|^TestProcessPane|^TestProcessInvocation|^TestProcessConvergence|^TestProcessSupported' "
            './internal/core/resourcegraph ./internal/core/controller '
            './internal/core/registryview ./internal/core/selector ./internal/core/metadata '
            './internal/app ./internal/integrations/processhost'
        ),
    },
}


def assert_darwin_children(workflow: str) -> None:
    for child, commands in DARWIN_COMMANDS.items():
        job = workflow_job(workflow, child)
        for required in ("    runs-on: macos-15", "    timeout-minutes: 30",
                         "uses: actions/checkout@v6", "uses: actions/setup-go@v6",
                         "go-version-file: go.mod", "tmux -V"):
            if required not in job:
                raise AssertionError(f"{child} missing {required}")
        if re.search(r"(?m)^    (?:if|needs|env|strategy):", job):
            raise AssertionError(f"{child} must run independently without overrides")
        if "continue-on-error:" in job or re.search(r"(?m)^        if:", job):
            raise AssertionError(f"{child} must not skip or soften failures")
        for name, command in commands.items():
            step = workflow_step(job, name)
            if step_script(step).strip() != command:
                raise AssertionError(f"{child}: original command changed: {name}")
        for name in (
            "Compile and test native key adapter", DARWIN_TEST_COMPILE_STEP,
            "Exercise detached process CLI lifetime boundaries",
        ):
            if name in commands:
                step = workflow_step(job, name)
                if '          CGO_ENABLED: "1"' not in step.splitlines():
                    raise AssertionError(f"{child}: CGO must be enabled for {name}")
        # Cache reuse and the detached CLI's own binary require this order.
        expected_steps = ["Checkout", "Set up Go", "Install tmux", *commands]
        actual_steps = [step_field(step, "name") for step in job_steps(job)]
        if actual_steps != expected_steps:
            raise AssertionError(f"{child}: steps must run exactly in order: {expected_steps}")
    aggregate = workflow_job(workflow, "darwin-native")
    if "    name: Darwin Native Key Adapter" not in aggregate.splitlines():
        raise AssertionError("stable Darwin name changed")
    if "    if: always()" not in aggregate.splitlines() or "continue-on-error:" in aggregate:
        raise AssertionError("Darwin aggregate must always fail closed")
    if set(re.findall(r"^      - ([\w-]+)$", aggregate, re.M)) != set(DARWIN_COMMANDS):
        raise AssertionError("Darwin aggregate must need exactly every child")
    gate = workflow_step(aggregate, "Require every Darwin child to succeed")
    if "          REQUIRED_RESULTS: ${{ toJSON(needs) }}" not in gate.splitlines():
        raise AssertionError("Darwin aggregate must use actual needs results")
    expected = ["python3", "scripts/required-gate.py", "--results-json",
                '"$REQUIRED_RESULTS"']
    for child in DARWIN_COMMANDS:
        expected += ["--required", child]
    if step_script(gate).replace("\\\n", " ").split() != expected:
        raise AssertionError("Darwin aggregate must require exactly every child")
    if step_field(gate, "if") is not None or "continue-on-error:" in gate:
        raise AssertionError("Darwin aggregate gate must not skip or soften failures")
    assert_darwin_native_compiles_every_test_package(workflow)


def assert_darwin_processhost_race_budget(workflow: str) -> None:
    """Keep the complete race suite bounded with room above its 121s observation."""
    darwin = workflow_job(workflow, "darwin-build")
    if not re.search(r"(?m)^    timeout-minutes: 30$", darwin):
        raise AssertionError("Darwin native job must have an explicit 30-minute bound")
    step = workflow_step(darwin, "Exercise owned process lifetime and Claude streams")
    if "continue-on-error:" in step or step_field(step, "if") is not None:
        raise AssertionError("Darwin processhost race suite must always gate the job")
    command = step_script(step).strip()
    match = re.fullmatch(
        r"go test -race -v -count=1 -timeout=([0-9]+)s "
        r"\./internal/integrations/processhost",
        command,
    )
    if match is None or int(match.group(1)) != 300:
        raise AssertionError(
            "Darwin processhost must run the complete race suite once "
            "with an explicit timeout of exactly 300s"
        )


def assert_darwin_native_compiles_every_test_package(workflow: str) -> None:
    """Fail unless the native macOS job builds every test binary behind `Test`."""
    darwin = workflow_job(workflow, "darwin-build")
    if "    runs-on: macos-15\n" not in darwin + "\n":
        raise AssertionError("darwin-native must run on macos-15")
    if "continue-on-error:" in darwin or re.search(r"(?m)^    if:", darwin):
        raise AssertionError("darwin-native must not be skippable or soft-failing")
    step = workflow_step(darwin, DARWIN_TEST_COMPILE_STEP)
    if "continue-on-error:" in step or step_field(step, "if") is not None:
        raise AssertionError("darwin test compilation step must always gate the job")
    # cgo on is what compiles the darwin && cgo test files a Linux
    # cross-compile skips.
    if '          CGO_ENABLED: "1"' not in step.splitlines():
        raise AssertionError('darwin test compilation step must set CGO_ENABLED: "1"')
    script = step_script(step).strip()
    if script != DARWIN_TEST_COMPILE_COMMAND:
        raise AssertionError(
            f"darwin test compilation must run {DARWIN_TEST_COMPILE_COMMAND!r}, "
            f"got {script!r}"
        )
    aggregate = workflow_job(workflow, "test")
    if "      - darwin-native\n" not in aggregate:
        raise AssertionError("aggregate Test must need darwin-native")
    if "--required darwin-native " not in aggregate:
        raise AssertionError("aggregate Test must require darwin-native to succeed")


class UnitShardContractTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        spec = importlib.util.spec_from_file_location("unit_shards", ROOT / "scripts/unit-shards.py")
        cls.shards = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(cls.shards)

    def evidence(self) -> list[dict]:
        module = self.shards
        packages = sorted([module.APP, "example/other", "example/no-tests"])
        names = [f"TestCase{n}" for n in range(30)] + ["ExampleExample", "FuzzSeeds"]
        baseline = {module.APP: sorted(names), "example/other": ["TestOther"], "example/no-tests": []}
        result = []
        for shard in module.SHARDS:
            inventory = {p: ns for p, ns in baseline.items() if (p == module.APP) == (shard != "rest")}
            selected = {p: [n for n in ns if module.selected(shard, p, n)] for p, ns in inventory.items()}
            result.append(dict(shard=shard, head="a" * 40, run_id="local", run_attempt=1, packages=packages,
                               inventory=inventory, selected=selected, executed=copy.deepcopy(selected),
                               completed=sorted(inventory), status=0))
        return result

    def verify(self, evidence: list[dict], attempt: int = 1) -> dict:
        with tempfile.TemporaryDirectory() as temporary, patch.dict(
            os.environ, {"GITHUB_RUN_ID": "local", "GITHUB_RUN_ATTEMPT": str(attempt)}
        ):
            directory = Path(temporary)
            for index, manifest in enumerate(evidence):
                child = directory / str(index)
                child.mkdir()
                (child / "manifest.json").write_text(json.dumps(manifest))
            self.shards.verify(directory, "a" * 40)
            return json.loads((directory / "comparison.json").read_text())

    def test_partition_covers_tests_examples_fuzz_and_empty_packages_once(self) -> None:
        summary = self.verify(self.evidence())
        self.assertEqual(summary["packages"], 3)
        self.assertEqual(summary["kinds"], dict(Test=31, Example=1, Fuzz=1))

    def test_comparison_rejects_missing_duplicate_failed_stale_and_incomplete_execution(self) -> None:
        original = self.evidence()
        mutations = {"missing": original[:-1], "duplicate": original + [original[0]]}
        for field, value in (("head", "b" * 40), ("run_id", "other-run"), ("run_attempt", 2), ("status", 1), ("completed", []),
                             ("packages", []), ("executed", {}), ("selected", {}), ("inventory", {})):
            evidence = copy.deepcopy(original)
            evidence[0][field] = value
            mutations[field] = evidence
        for name, evidence in mutations.items():
            with self.subTest(mutation=name), self.assertRaises(ValueError):
                self.verify(evidence)

    def test_compact_selector_preserves_prefix_neighbours_and_procfs_argv_budget(self) -> None:
        module = self.shards
        neighbours = [("TestFoo", "TestFooLonger"), ("Example", "ExampleExtended"),
                      ("FuzzFoo", "FuzzFooLonger")]
        for short, long in neighbours:
            self.assertLess(len(short), module.PREFIX_WIDTH)
            self.assertTrue(long.startswith(short))
            self.assertNotEqual([s for s in module.SHARDS if module.selected(s, module.APP, short)],
                                [s for s in module.SHARDS if module.selected(s, module.APP, long)])
        names = sorted(["TestA", "TestAB", "TestABCDEFGHIJ", "TestABCDEFGHIJMore",
                        "ExampleA", "FuzzA"] + [name for pair in neighbours for name in pair] + [f"TestFamily{n:04d}Case" for n in range(6000)])
        for shard in module.SHARDS[:-1]:
            chosen = [name for name in names if module.selected(shard, module.APP, name)]
            pattern = module.app_pattern(chosen)
            self.assertEqual([name for name in names if re.match(pattern, name)], chosen)
            self.assertLessEqual(len(pattern.encode()), 4096)
        with patch.object(module, "MAX_SELECTOR_BYTES", 1), self.assertRaises(ValueError):
            module.app_pattern(names)
        unicode_names = ["TestÆæøÅåß"]
        unicode_pattern = module.app_pattern(unicode_names)
        self.assertGreater(len(unicode_pattern.encode()), len(unicode_pattern))
        with patch.object(module, "MAX_SELECTOR_BYTES", len(unicode_pattern)), self.assertRaises(ValueError):
            module.app_pattern(unicode_names)

    def test_partial_rerun_reuses_successful_same_head_shards_and_keeps_attempts(self) -> None:
        evidence = self.evidence()
        evidence[0]["run_attempt"] = 2
        summary = self.verify(evidence, attempt=2)
        self.assertEqual(summary["run_attempt"], 2)
        self.assertEqual([m["run_attempt"] for m in summary["shards"]], [2, 1, 1, 1])
        workflow = (ROOT / ".github/workflows/ci.yml").read_text()
        for child in ("unit-app", "unit-rest"):
            upload = workflow_step(workflow_job(workflow, child), "Preserve unit inventory and results")
            self.assertIn("          overwrite: true", upload)
            self.assertNotIn("github.run_attempt", upload)
        comparison = workflow_step(workflow_job(workflow, "unit"), "Preserve inventory comparison")
        self.assertIn("name: unit-inventory-comparison-${{ github.run_attempt }}", comparison)
        self.assertNotIn("overwrite: true", comparison)

    def test_runner_records_unfiltered_listing_and_fuzz_seed_execution(self) -> None:
        # Protocol fixture: validate the real runner without compiling product code.
        evidence = self.evidence()
        baseline = {}
        for manifest in evidence:
            baseline.update(manifest["inventory"])
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            fixture = root / "fixture.json"
            fixture.write_text(json.dumps(baseline))
            fake_go = root / "go"
            fake_go.write_text("#!" + sys.executable + "\n" + r'''import json, os, re, sys
from pathlib import Path
args = sys.argv[1:]
with open(os.environ["SHARD_CALLS"], "a") as calls:
    calls.write(json.dumps(args) + "\n")
baseline = json.loads(Path(os.environ["SHARD_FIXTURE"]).read_text())
if args[0] == "list":
    print("\n".join(sorted(baseline)))
    raise SystemExit(0)
packages = [arg for arg in args if arg in baseline]
pattern = args[args.index("-run") + 1] if "-run" in args else "."
for package in packages:
    for name in baseline[package]:
        if "-list" in args:
            print(json.dumps(dict(Action="output", Package=package, Output=name + "\n")))
        elif re.search(pattern, name):
            print(json.dumps(dict(Action="run", Package=package, Test=name)))
            if name.startswith("Fuzz"):
                print(json.dumps(dict(Action="run", Package=package, Test=name + "/seed#0")))
    print(json.dumps(dict(Action="pass", Package=package)))
''')
            fake_go.chmod(0o700)
            env = {**os.environ, "GO": str(fake_go), "SHARD_FIXTURE": str(fixture),
                   "SHARD_CALLS": str(root / "calls")}
            for shard in self.shards.SHARDS:
                result = subprocess.run([sys.executable, str(ROOT / "scripts/unit-shards.py"), shard,
                                         "--evidence", str(root / shard)], cwd=ROOT, env=env,
                                        text=True, capture_output=True)
                self.assertEqual(result.returncode, 0, result.stderr)
            self.shards.verify(root, subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip())
            for shard in self.shards.SHARDS[:-1]:
                manifest = json.loads((root / shard / "manifest.json").read_text())
                self.assertEqual(manifest["selector_bytes"], len(manifest["selector"].encode()))
                self.assertLessEqual(manifest["go_argv_bytes"], 8192)
                self.assertGreater(manifest["go_argv_bytes"], manifest["selector_bytes"])
            calls = [json.loads(line) for line in (root / "calls").read_text().splitlines()]
            runs = [args for args in calls if args[0] == "test" and "-list" not in args]
            self.assertEqual(len(runs), 4)
            self.assertTrue(all("-count=1" in args and "-fuzz" not in args for args in runs))
            self.assertEqual(sum("-run" in args for args in runs), 3)
            self.assertTrue(all(len(args[args.index("-run") + 1].encode()) <= 4096 for args in runs if "-run" in args))

    def test_unit_children_and_inventory_comparison_fail_closed(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text()
        assert_unit_children(workflow)
        app = workflow_job(workflow, "unit-app")
        rest = workflow_job(workflow, "unit-rest")
        self.assertIn("shard: [app-0, app-1, app-2]", app)
        self.assertIn("shard: [rest]", rest)
        for child in (app, rest):
            self.assertIn("fail-fast: false", child)
        aggregate = workflow_job(workflow, "unit")
        self.assertIn("    if: always()", aggregate)
        self.assertNotIn("continue-on-error:", aggregate)
        self.assertEqual(step_script(workflow_step(aggregate, "Compare unpartitioned and executed inventories")),
                         'python3 scripts/unit-shards.py verify --evidence .bin/unit-evidence --head "$(git rev-parse HEAD)"')
        command = step_script(workflow_step(aggregate, "Require every unit child to succeed"))
        children = re.findall(r"^      - ([\w-]+)$", aggregate, re.MULTILINE)
        self.assertEqual(set(children), {"unit-app", "unit-rest", "unit-contracts"})
        self.assertEqual(set(children), set(re.findall(r"--required ([\w-]+)", command)))
        for child in children:
            for outcome in ("success", "failure", "cancelled", "skipped", "missing"):
                results = {name: {"result": "success"} for name in children}
                if outcome == "missing":
                    del results[child]
                else:
                    results[child]["result"] = outcome
                completed = subprocess.run(["bash", "-e", "-o", "pipefail", "-c", command],
                                           cwd=ROOT, env={**os.environ, "REQUIRED_RESULTS": json.dumps(results)},
                                           capture_output=True, text=True)
                self.assertEqual(completed.returncode, 0 if outcome == "success" else 1,
                                 (child, outcome, completed.stderr))

    def test_make_test_and_ci_share_the_entire_contract_dependency_list(self) -> None:
        makefile = (ROOT / "Makefile").read_text()
        self.assertIn("test: test-contracts\n\t$(GO) test ./...\n", makefile)
        contracts = re.search(r"(?m)^test-contracts: (.+)$", makefile).group(1).split()
        self.assertEqual(len(contracts), len(set(contracts)))
        self.assertEqual(set(contracts), {
            "test-sdk-boundary", "deadcode-contract", "release-contract", "ci-contract",
            "security-pin-contract", "smoke-assert-contract", "build-vcs-contract",
            "docker-workspace-contract", "fmt-contract", "e2e-admission-contract",
            "e2e-evidence-contract", "e2e-pipe-contract", "e2e-terminal-line-contract",
            "e2e-traceback-guard-contract", "test-e2e-reliability", "test-e2e-residual-policy", "test-e2e-shards"})


class ProcessCLIBudgetRunnerContractTest(unittest.TestCase):
    @staticmethod
    def load_runner():
        spec = importlib.util.spec_from_file_location(
            "process_cli_budget", ROOT / "scripts/test-process-host-cli.py")
        runner = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(runner)
        return runner

    @classmethod
    def setUpClass(cls) -> None:
        cls.runner = cls.load_runner()

    def setUp(self):
        # No real signal handler or OS process is changed by these fake contracts.
        for name in ("signal", "getsignal"):
            replacement = patch.object(self.runner.signal, name)
            replacement.start()
            self.addCleanup(replacement.stop)

    def exercise(self, mutation=None, seconds=10, only=None):
        import contextlib
        import io

        runner = self.runner
        expected = [f"TestFixture{index}" for index in range(7)]
        calls, clock = [], [0.0]
        output = io.StringIO()
        with tempfile.TemporaryDirectory(dir=ROOT) as temporary:
            summary = Path(temporary) / "summary.md"

            def invoke(command, **kwargs):
                if command[1] == "build" or "-c" in command:
                    calls.append(("compile" if "-c" in command else "build", command))
                    self.assertNotIn("GOMAXPROCS", kwargs["env"])
                    Path(command[command.index("-o") + 1]).write_bytes(b"fake binary")
                    return subprocess.CompletedProcess(command, 0)
                names = command[command.index("-run") + 1][2:-2].split("|")
                calls.append(("test", names))
                self.assertEqual(kwargs["timeout"], 480)
                self.assertIn("-timeout=420s", command)
                self.assertIn("-cpu=1", command)
                self.assertIn("-count=1", command)
                self.assertEqual(kwargs["env"]["GOMAXPROCS"], "1")
                clock[0] += seconds
                events = [{"Action": action, "Test": name}
                          for name in names for action in ("run", "pass")]
                events.append({"Action": "pass"})
                status = 0
                if mutation and len([c for c in calls if c[0] == "test"]) == 1:
                    events, status = mutation(events, command)
                return subprocess.CompletedProcess(command, status,
                    stdout="\n".join(json.dumps(e) for e in events), stderr="")

            error = None
            with patch.object(runner, "selected_tests", return_value=expected), patch.object(
                runner, "isolated_env", return_value={"GOMAXPROCS": "1"}), patch.object(
                runner.subprocess, "run", side_effect=invoke), patch.object(
                runner, "run_batch", side_effect=invoke), patch.object(
                runner.time, "monotonic", side_effect=lambda: clock[0]), patch.dict(
                os.environ, {"GITHUB_STEP_SUMMARY": str(summary)}), contextlib.redirect_stdout(output):
                try:
                    runner.main(only)
                except (ValueError, subprocess.TimeoutExpired, runner.BatchCleanupError, KeyboardInterrupt) as exc:
                    error = exc
            return calls, output.getvalue(), summary.read_text() if summary.exists() else "", error

    def test_dynamic_inventory_runs_in_six_sequential_disjoint_budgets(self):
        calls, output, summary, error = self.exercise()
        self.assertIsNone(error)
        self.assertEqual([c[0] for c in calls], ["build", "build", "compile"] + ["test"] * 6)
        self.assertEqual([c[1] for c in calls if c[0] == "test"],
                         [["TestFixture0", "TestFixture6"], ["TestFixture1"], ["TestFixture2"],
                          ["TestFixture3"], ["TestFixture4"], ["TestFixture5"]])
        report = json.loads(output.split("process CLI summary: ")[1])
        self.assertEqual(report["selected"], 7)
        self.assertEqual(report["passed"], 7)
        for field in ("skip", "fail", "missing", "duplicate", "unexpected", "missing_run"):
            self.assertEqual(report[field], [])
        self.assertEqual(len(report["batches"]), 6)
        for batch in report["batches"]:
            self.assertEqual(batch["limit_seconds"], 420)
            self.assertEqual(batch["test_command_seconds"], 10)
            self.assertEqual(batch["headroom_seconds"], 410)
        self.assertIn("Process Host CLI", summary)
        self.assertIn("headroom", summary)

    def test_one_batch_runs_and_requires_only_its_own_tests(self):
        ran = []
        for only in range(1, self.runner.BATCHES + 1):
            calls, output, summary, error = self.exercise(only=only)
            self.assertIsNone(error)
            self.assertEqual([c[0] for c in calls], ["build", "build", "compile", "test"])
            report = json.loads(output.split("process CLI summary: ")[1])
            self.assertEqual([b["batch"] for b in report["batches"]], [only])
            self.assertEqual(report["selected"], len(calls[-1][1]))
            self.assertIn("PASS", summary)
            ran += calls[-1][1]
        self.assertEqual(sorted(ran), [f"TestFixture{index}" for index in range(7)])

    def test_one_batch_still_rejects_missing_evidence_and_unknown_numbers(self):
        _, _, summary, error = self.exercise(lambda es, cmd: (es[1:], 0), only=2)
        self.assertIsInstance(error, ValueError)
        self.assertIn("FAIL", summary)
        for only in (0, self.runner.BATCHES + 1):
            calls, _, _, error = self.exercise(only=only)
            self.assertIsInstance(error, ValueError)
            self.assertEqual(calls, [])

    def test_rejects_bad_evidence_but_executes_other_batch_once(self):
        mutations = {
            "duplicate pass": lambda es, cmd: (es + [es[1]], 0),
            "duplicate run": lambda es, cmd: (es + [es[0]], 0),
            "missing pass": lambda es, cmd: ([e for e in es if e != es[1]], 0),
            "missing run": lambda es, cmd: ([e for e in es if e != es[0]], 0),
            "skip subtest": lambda es, cmd: (es + [{"Action": "skip", "Test": "TestFixture0/sub"}], 0),
            "fail": lambda es, cmd: (es + [{"Action": "fail", "Test": "TestFixture0"}], 0),
            "exit": lambda es, cmd: (es, 1),
            "unexpected": lambda es, cmd: (es + [{"Action": "pass", "Test": "TestOutside"}], 0),
            "wrong batch": lambda es, cmd: (es + [{"Action": "run", "Test": "TestFixture1"}], 0),
            "missing package": lambda es, cmd: (es[:-1], 0),
        }
        for name, mutation in mutations.items():
            with self.subTest(name=name):
                calls, output, summary, error = self.exercise(mutation)
                self.assertIsInstance(error, ValueError)
                self.assertEqual(len([c for c in calls if c[0] == "test"]), 6)
                self.assertIn("FAIL", summary)

    def test_outer_timeout_preserves_partial_evidence_and_runs_other_batch(self):
        sentinel = "private-provider-output"
        def expire(events, command):
            partial = json.dumps({"Action": "run", "Test": "TestFixture0/" + sentinel,
                                  "Output": sentinel}) + "\n{"
            raise subprocess.TimeoutExpired(command, 480, output=partial.encode(), stderr=sentinel)
        calls, output, summary, error = self.exercise(expire, seconds=480)
        self.assertIsInstance(error, subprocess.TimeoutExpired)
        self.assertEqual(len([c for c in calls if c[0] == "test"]), 6)
        self.assertNotIn(sentinel, output + summary)
        evidence = json.loads(output.split("process CLI timeout evidence: ")[1])
        self.assertEqual(evidence["batch"], 1)
        self.assertEqual(evidence["events"], [{"test": "TestFixture0", "action": "run"}])
        self.assertIn("FAIL", summary)
        self.assertIn("480", summary)

    def test_warning_at_over_75_percent_does_not_change_test_status(self):
        for seconds, warning in ((315, False), (316, True)):
            with self.subTest(seconds=seconds):
                _, output, summary, error = self.exercise(seconds=seconds)
                self.assertIsNone(error)
                self.assertEqual("::warning::" in output, warning)
                self.assertEqual("WARNING" in summary, warning)
                self.assertIn("75%", summary)


    def test_cleanup_uncertain_prevents_the_next_batch(self):
        def unresolved(events, command):
            raise self.runner.BatchCleanupError("owned group unresolved")
        calls, output, summary, error = self.exercise(unresolved)
        self.assertIsInstance(error, self.runner.BatchCleanupError)
        self.assertEqual(len([c for c in calls if c[0] == "test"]), 1)
        self.assertIn("FAIL", summary)
        self.assertIn("TestFixture1", summary)

    def test_owned_group_timeout_cleanup_waits_before_returning(self):
        import contextlib
        import io
        from unittest.mock import Mock

        runner = self.runner
        command = ["go", "test", "-json", "-timeout=420s"]
        expired = subprocess.TimeoutExpired(command, 480, output=b"partial")
        process = Mock(pid=424242, returncode=None)
        order = []
        def communicate(*, timeout):
            order.append(("communicate", timeout))
            if len(order) == 1:
                raise expired
            process.returncode = -15
            return "", ""
        process.communicate.side_effect = communicate
        alive = [True]
        def killpg(group, sig):
            self.assertEqual(group, 424242)
            order.append(("signal", sig))
            alive[0] = False
        with patch.object(runner.subprocess, "Popen", return_value=process) as popen, patch.object(
            runner.os, "getpgrp", return_value=999), patch.object(
            runner.os, "killpg", side_effect=killpg), patch.object(
            runner, "group_exists", side_effect=lambda group: alive[0]), contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaises(subprocess.TimeoutExpired) as caught:
                runner.run_batch(command, timeout=480, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.assertIs(caught.exception, expired)
        self.assertTrue(popen.call_args.kwargs["start_new_session"])
        self.assertEqual([row[0] for row in order], ["communicate", "signal", "communicate"])
        self.assertEqual(order[1][1], runner.signal.SIGTERM)
        self.assertLessEqual(order[2][1], 5)
        self.assertIsNotNone(process.returncode)

    def test_owned_child_oserror_is_fail_closed(self):
        from unittest.mock import Mock
        runner = self.runner
        process = Mock(pid=424242, returncode=None)
        process.communicate.side_effect = PermissionError("fake owned-child communication failure")
        with patch.object(runner.subprocess, "Popen", return_value=process), patch.object(
            runner.os, "getpgrp", return_value=999), patch.object(
            runner, "group_exists", return_value=False), patch.object(
            runner.os, "killpg"), patch.object(runner.time, "sleep"), patch.object(
            runner.time, "monotonic", side_effect=iter(range(100))):
            with self.assertRaises(PermissionError):
                runner.run_batch(["fake"], timeout=480)
        def permission_failure(events, command):
            raise PermissionError("fake cleanup unavailable")
        calls, _, summary, error = self.exercise(permission_failure)
        self.assertIsInstance(error, runner.BatchCleanupError)
        self.assertEqual(len([c for c in calls if c[0] == "test"]), 1)
        self.assertIn("FAIL", summary)

    def test_group_still_alive_after_kill_fails_closed(self):
        import contextlib
        import io
        from unittest.mock import Mock

        runner = self.runner
        process = Mock(pid=424242, returncode=None)
        process.communicate.side_effect = subprocess.TimeoutExpired("fake", 480)
        signals = []
        ticks = iter(range(100))
        with patch.object(runner.subprocess, "Popen", return_value=process), patch.object(
            runner.os, "getpgrp", return_value=999), patch.object(
            runner.os, "killpg", side_effect=lambda group, sig: signals.append(sig)), patch.object(
            runner, "group_exists", return_value=True), patch.object(
            runner.time, "monotonic", side_effect=lambda: next(ticks)), patch.object(
            runner.time, "sleep"), contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaises(runner.BatchCleanupError):
                runner.run_batch(["fake"], timeout=480)
        self.assertEqual(signals, [runner.signal.SIGTERM, runner.signal.SIGKILL])


    def cancellation_case(self, original, *, repeated=False, clear=True, cleanup_first=False):
        import contextlib
        import io
        from unittest.mock import Mock
        runner = self.runner
        process = Mock(pid=424242, returncode=None)
        calls, handlers, alive = [], [], [True]
        old_handler = object()
        current_handler = [old_handler]
        cleanup_interrupt = KeyboardInterrupt("during cleanup")
        def set_handler(signum, handler):
            handlers.append(handler)
            previous = current_handler[0]
            current_handler[0] = handler
            return previous
        def communicate(*, timeout):
            calls.append("wait")
            if len(calls) == 1:
                if not cleanup_first:
                    raise original
                process.returncode = 0
                return "", ""
            if repeated and calls.count("wait") == 2:
                raise cleanup_interrupt
            process.returncode = -15
            return "", ""
        def killpg(group, sig):
            self.assertEqual(group, 424242)
            calls.append(sig.name)
            if cleanup_first:
                current_handler[0](runner.signal.SIGINT, None)
            if clear:
                alive[0] = False
        process.communicate.side_effect = communicate
        ticks = iter(index / 10 for index in range(1000))
        caught, output = None, io.StringIO()
        with patch.object(runner.subprocess, "Popen", return_value=process), patch.object(
            runner.os, "getpgrp", return_value=999), patch.object(
            runner.os, "killpg", side_effect=killpg), patch.object(
            runner, "group_exists", side_effect=lambda group: alive[0]), patch.object(
            runner.signal, "getsignal", return_value=old_handler), patch.object(
            runner.signal, "signal", side_effect=set_handler), patch.object(
            runner.time, "monotonic", side_effect=lambda: next(ticks)), patch.object(
            runner.time, "sleep"), contextlib.redirect_stdout(output):
            try:
                runner.run_batch(["fake"], timeout=480)
            except BaseException as exc:
                caught = exc
        return caught, calls, handlers, old_handler, output.getvalue(), process

    def test_cancel_preserves_exception_and_retires_owned_child(self):
        for original in (KeyboardInterrupt("first"), ValueError("first")):
            with self.subTest(kind=type(original).__name__):
                caught, calls, handlers, previous, output, process = self.cancellation_case(original)
                self.assertIs(caught, original)
                self.assertEqual(calls, ["wait", "SIGTERM", "wait"])
                self.assertEqual(handlers[-1], previous)
                self.assertIsNotNone(caught.__traceback__)
                self.assertEqual(process.returncode, -15)
                self.assertIn('"group_clear": true', output)

    def test_cancel_during_cleanup_preserves_first_and_deadline(self):
        original = KeyboardInterrupt("original")
        caught, calls, handlers, previous, output, process = self.cancellation_case(original, repeated=True)
        self.assertIs(caught, original)
        self.assertGreaterEqual(calls.count("wait"), 3)
        self.assertEqual(handlers[-1], previous)
        self.assertIsNotNone(process.returncode)
        self.assertIn('"group_clear": true', output)

    def test_first_sigint_during_cleanup_is_not_success(self):
        caught, calls, handlers, previous, output, process = self.cancellation_case(None, cleanup_first=True)
        self.assertIsInstance(caught, KeyboardInterrupt)
        self.assertEqual(handlers[-1], previous)
        self.assertIn('"group_clear": true', output)

    def test_cancel_with_uncertain_cleanup_preserves_cause_and_stops_main(self):
        original = KeyboardInterrupt("original")
        caught, calls, handlers, previous, output, process = self.cancellation_case(original, clear=False)
        self.assertIs(caught, original)
        self.assertIsInstance(caught.__cause__, self.runner.BatchCleanupError)
        self.assertIn('"group_clear": false', output)
        self.assertEqual(handlers[-1], previous)
        def cancel(events, command):
            raise original
        calls, _, _, error = self.exercise(cancel)
        self.assertIs(error, original)
        self.assertEqual(len([c for c in calls if c[0] == "test"]), 1)

    def test_original_value_error_with_uncertain_cleanup_stops_main(self):
        original = ValueError("fake command error")
        def uncertain(events, command):
            raise original from self.runner.BatchCleanupError("fake cleanup uncertain")
        calls, _, summary, error = self.exercise(uncertain)
        self.assertIsInstance(error, self.runner.BatchCleanupError)
        self.assertEqual(len([c for c in calls if c[0] == "test"]), 1)
        self.assertIn("FAIL", summary)


class CIWorkflowContractTest(unittest.TestCase):
    def test_process_cli_jobs_run_every_batch_and_gate_test(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        job = workflow_job(workflow, "process-host-cli-batch")
        self.assertIn("    name: Process Host CLI / batch ${{ matrix.batch }}\n", job)
        self.assertIn("    runs-on: ubuntu-latest", job)
        # Two 180s builds, the 240s precompilation, one batch's 480s bound,
        # and 360s for setup and cleanup.
        self.assertIn(f"    timeout-minutes: {(2 * 180 + 240 + 480 + 360) // 60}\n", job)
        # A batch missing here would leave its tests unrun with every check green.
        batches = ProcessCLIBudgetRunnerContractTest.load_runner().BATCHES
        self.assertIn(f"      fail-fast: false\n      matrix:\n        batch: {list(range(1, batches + 1))}\n\n", job)
        self.assertIn("go-version-file: go.mod", job)
        self.assertNotIn("continue-on-error:", job)
        self.assertNotRegex(job, r"(?m)^\s+if:")
        command = step_script(workflow_step(job, "Exercise process fixtures through the built CLI"))
        self.assertEqual(command, "make test-process-host-cli PROCESS_CLI_BATCH=${{ matrix.batch }}")
        gate = workflow_job(workflow, "process-host-cli")
        self.assertIn("    name: Process Host CLI Tests\n    if: always()\n"
                      "    needs:\n      - process-host-cli-batch\n    runs-on:", gate)
        self.assertNotIn("continue-on-error:", gate)
        self.assertEqual(
            step_script(workflow_step(gate, "Require every process CLI batch to succeed")).replace("\\\n", " ").split(),
            ["python3", "scripts/required-gate.py", "--results-json", '"$REQUIRED_RESULTS"',
             "--required", "process-host-cli-batch"])
        aggregate = workflow_job(workflow, "test")
        self.assertIn("      - process-host-cli\n", aggregate)
        self.assertIn("--required process-host-cli ", aggregate)

    def test_idle_helper_job_runs_the_make_target_and_gates_test(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        job = workflow_job(workflow, "idle-helper")
        self.assertNotIn("continue-on-error:", job)
        self.assertNotRegex(job, r"(?m)^\s+if:")
        command = step_script(workflow_step(job, "Check the program and run the process fixtures through it"))
        self.assertEqual(command, "make test-idle-helper")
        aggregate = workflow_job(workflow, "test")
        self.assertIn("      - idle-helper\n", aggregate)
        self.assertIn("--required idle-helper ", aggregate)

    def test_required_unit_job_runs_pinned_deadcode_without_bypass(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        assert_unit_children(workflow)

        # The repository tool directive and module version pin the scanner;
        # a runner must not install a floating tool or substitute a waiver.
        module = (ROOT / "go.mod").read_text(encoding="utf-8")
        self.assertIn("tool golang.org/x/tools/cmd/deadcode\n", module)
        self.assertRegex(
            module, r"(?m)^\s*golang\.org/x/tools v\d+\.\d+\.\d+(?:\s|$)"
        )
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        self.assertIn("if ! $(GO) tool deadcode ./...", makefile)
        self.assertIn("\nvet:\n\t$(GO) vet ./...\n", makefile)

        for job, name in {
            "fmt": "Format",
            "unit": "Unit Tests",
            "npm-pack": "NPM Packages",
            "integration": "Integration Tests",
            "e2e-tests": "E2E Tests",
            "test": "Test",
        }.items():
            self.assertIn(f"    name: {name}\n", workflow_job(workflow, job))
        aggregate = workflow_job(workflow, "test")
        self.assertIn("    if: always()", aggregate)
        self.assertNotIn("continue-on-error:", aggregate)
        self.assertIn("      - unit\n", aggregate)
        self.assertIn("--required unit ", aggregate)

    def test_unit_job_contract_rejects_a_missing_tmux_install_or_strict_env(
        self,
    ) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        unit = workflow_job(workflow, "unit-app")
        assert_shard_runs_real_tmux_strict(unit)
        unit = unit.split("      - name: Preserve unit inventory and results")[0].replace(SHARD_TEST_COMMAND, UNIT_TEST_COMMAND)

        mutations = real_tmux_strict_mutations(unit)
        for name, mutated in mutations.items():
            with self.subTest(mutation=name):
                self.assertNotEqual(mutated, unit)
                with self.assertRaises(AssertionError):
                    assert_job_runs_real_tmux_strict(mutated)

    def test_unit_test_step_runs_make_test_under_a_created_long_tmpdir(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        script = step_script(
            workflow_step(workflow_job(workflow, "unit-app"), "Run unit tests")
        )
        script = script.replace(SHARD_TEST_COMMAND, UNIT_TEST_COMMAND)
        literal = unit_test_tmpdir(script)
        self.assertGreaterEqual(len(literal.encode()), UNIT_TEST_TMPDIR_MIN_BYTES)

        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            calls = root / "make-calls"
            bin_dir = root / "bin"
            bin_dir.mkdir()
            make = bin_dir / "make"
            make.write_text(
                '#!/bin/sh\n'
                '{ printf "args=%s\\n" "$*"\n'
                '  printf "tmpdir=%s\\n" "$TMPDIR"\n'
                '  printf "strict=%s\\n" "$PROJMUX_REAL_TMUX_STRICT"\n'
                '  if [ -d "$TMPDIR" ]; then echo exists=yes; else echo exists=no; fi\n'
                '} > "$UNIT_TEST_CALLS"\n',
                encoding="utf-8",
            )
            make.chmod(0o700)
            # Run the real script against a long path of its own so the test
            # leaves nothing under /tmp; the directory must not exist yet.
            long_dir = str(root / "long")
            long_dir += "-" + "x" * max(0, UNIT_TEST_TMPDIR_MIN_BYTES - len(long_dir))
            self.assertGreaterEqual(len(long_dir.encode()), UNIT_TEST_TMPDIR_MIN_BYTES)
            self.assertFalse(os.path.exists(long_dir))
            self.assertEqual(script.count(f"tmpdir={literal}\n"), 1)
            local_script = script.replace(f"tmpdir={literal}\n", f"tmpdir={long_dir}\n")

            result = subprocess.run(
                ["bash", "-e", "-o", "pipefail", "-c", local_script],
                cwd=ROOT,
                check=False,
                capture_output=True,
                text=True,
                env={
                    **{k: v for k, v in os.environ.items() if k != "TMPDIR"},
                    "PATH": str(bin_dir) + os.pathsep + os.environ["PATH"],
                    "UNIT_TEST_CALLS": str(calls),
                },
            )
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn(
                f"TMPDIR={long_dir} ({len(long_dir.encode())} bytes)", result.stdout
            )
            self.assertEqual(
                calls.read_text(encoding="utf-8"),
                f"args=test\ntmpdir={long_dir}\nstrict=1\nexists=yes\n",
            )

    def test_deadcode_failure_fails_unit_and_test_aggregate(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        unit_script = step_script(
            workflow_step(workflow_job(workflow, "unit-contracts"), "Check pinned deadcode baseline")
        )
        aggregate = workflow_job(workflow, "test")
        aggregate_script = step_script(
            workflow_step(aggregate, "Require every child to succeed")
        )
        children = re.findall(r"^      - ([\w-]+)$", aggregate, re.MULTILINE)
        self.assertIn("unit", children)
        self.assertEqual(
            set(children), set(re.findall(r"--required ([\w-]+)", aggregate_script))
        )

        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            calls = root / "make-calls"
            make = root / "make"
            make.write_text(
                '#!/bin/sh\nprintf "%s\\n" "$*" >> "$DEADCODE_TEST_CALLS"\n'
                'exit "$DEADCODE_TEST_STATUS"\n',
                encoding="utf-8",
            )
            make.chmod(0o700)
            for status in (0, 42):
                with self.subTest(deadcode_exit=status):
                    calls.write_text("", encoding="utf-8")
                    unit_result = subprocess.run(
                        ["bash", "-e", "-o", "pipefail", "-c", unit_script],
                        cwd=ROOT,
                        check=False,
                        capture_output=True,
                        text=True,
                        env={
                            **os.environ,
                            "PATH": str(root) + os.pathsep + os.environ["PATH"],
                            "DEADCODE_TEST_CALLS": str(calls),
                            "DEADCODE_TEST_STATUS": str(status),
                        },
                    )
                    self.assertEqual(calls.read_text(encoding="utf-8"), "deadcode\n")
                    self.assertEqual(unit_result.returncode, status, unit_result.stderr)
                    outcomes = (
                        ("success",) if status == 0 else ("failure", "skipped", "cancelled")
                    )
                    for outcome in outcomes:
                        results = {
                            child: {"result": outcome if child == "unit" else "success"}
                            for child in children
                        }
                        completed = subprocess.run(
                            ["bash", "-e", "-o", "pipefail", "-c", aggregate_script],
                            cwd=ROOT,
                            check=False,
                            capture_output=True,
                            text=True,
                            env={**os.environ, "REQUIRED_RESULTS": json.dumps(results)},
                        )
                        self.assertEqual(
                            completed.returncode,
                            0 if outcome == "success" else 1,
                            completed.stderr,
                        )
                        if outcome != "success":
                            self.assertIn(f"unit={outcome}", completed.stderr)

    def test_security_contract_gate_runs_behind_the_stable_aggregate(self) -> None:
        # The contract gate pins the reviewed security baselines. Until this job
        # existed no CI job referenced `make security-contract`, so the gate
        # failed silently for four days while PRs merged past it.
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        contract = workflow_job(workflow, "security-contract")
        self.assertIn("    name: Security / Contract gate\n", contract)
        self.assertNotIn("continue-on-error:", contract)
        self.assertNotRegex(contract, r"(?m)^    if:")
        self.assertEqual(
            step_script(workflow_step(contract, "Run the security contract gate")).strip(),
            "make security-contract",
        )
        # The gate reinstalls the pinned scanners into a throwaway directory, so
        # it needs the same restore cache and toolchain the scanner jobs use.
        self.assertIn("uses: actions/setup-go@", contract)
        self.assertIn("go-version-file: go.mod", contract)
        self.assertIn(
            "hashFiles('.security/security-tools.versions')", contract
        )
        self.assertIn("hashFiles('.security/shellcheck.sha256')", contract)
        self.assertEqual(
            step_script(workflow_step(contract, "Verify pinned security tools")).strip(),
            "make security-tools",
        )
        # Only one job may write the shared tool cache; this one restores only.
        self.assertNotIn("uses: actions/cache/save@", contract)

        aggregate = workflow_job(workflow, "test")
        self.assertIn("      - security-contract\n", aggregate)
        self.assertIn("--required security-contract ", aggregate)

        # Required display names are owned by the `main-protect` ruleset. The
        # new job is an addition, never a rename or a split of those five.
        for job, name in {
            "fmt": "Format",
            "unit": "Unit Tests",
            "npm-pack": "NPM Packages",
            "integration": "Integration Tests",
            "e2e-tests": "E2E Tests",
        }.items():
            self.assertIn(f"    name: {name}\n", workflow_job(workflow, job))
            self.assertNotEqual(job, "security-contract")

    def test_security_jobs_take_shellcheck_only_from_the_pinned_download(self) -> None:
        # `make security-tools` installs ShellCheck from a digest-verified
        # release asset and scripts/security.sh refuses any other version, so
        # the cache key must follow the pin and no job may add a second source.
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        keys = []
        for job in ("security-go", "security-static", "security-policy", "security-contract"):
            restore = workflow_step(
                workflow_job(workflow, job), "Restore pinned security tools"
            )
            key = re.search(r"(?m)^          key: (.+)$", restore)
            self.assertIsNotNone(key, job)
            self.assertIn("hashFiles('.security/shellcheck.sha256')", key.group(1), job)
            keys.append(key.group(1))
        self.assertEqual(len(set(keys)), 1, keys)

        for job_id, job in workflow_jobs(workflow).items():
            self.assertNotIn("      - name: Install shellcheck\n", job + "\n", job_id)
            self.assertNotRegex(
                job, r"(?im)^.*\bapt(?:-get)?\b[^\n]*\binstall\b[^\n]*\bshellcheck\b", job_id
            )

    def test_security_contract_failure_makes_the_stable_aggregate_red(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        aggregate = workflow_job(workflow, "test")
        aggregate_script = step_script(
            workflow_step(aggregate, "Require every child to succeed")
        )
        children = re.findall(r"^      - ([\w-]+)$", aggregate, re.MULTILINE)
        self.assertIn("security-contract", children)
        for outcome in ("failure", "skipped", "cancelled"):
            with self.subTest(security_contract=outcome):
                results = {
                    child: {
                        "result": outcome if child == "security-contract" else "success"
                    }
                    for child in children
                }
                completed = subprocess.run(
                    ["bash", "-e", "-o", "pipefail", "-c", aggregate_script],
                    cwd=ROOT,
                    check=False,
                    capture_output=True,
                    text=True,
                    env={**os.environ, "REQUIRED_RESULTS": json.dumps(results)},
                )
                self.assertEqual(completed.returncode, 1, completed.stderr)
                self.assertIn(f"security-contract={outcome}", completed.stderr)

    def test_installed_codex_schedule_is_a_separate_fail_closed_matrix(self) -> None:
        ci_workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        workflow = (ROOT / ".github/workflows/installed-codex.yml").read_text(
            encoding="utf-8"
        )
        installed = workflow_job(workflow, "installed-codex")
        aggregate = workflow_job(workflow, "installed-codex-qualification")
        e2e_required = workflow_job(ci_workflow, "e2e-tests")
        required_test = workflow_job(ci_workflow, "test")

        self.assertIn('    - cron: "17 3 * * *"', workflow)
        self.assertIn("  workflow_dispatch:", workflow)
        self.assertIn("  cancel-in-progress: false", workflow)
        self.assertNotIn("  installed-codex:", ci_workflow)
        self.assertIn('          - "0.152.0"', installed)
        for primitive in ("daemon-lifecycle", "thread-list", "pre-turn-attach"):
            self.assertEqual(installed.count(f"          - {primitive}"), 1)
        self.assertIn(
            "      - name: Install the declared real Codex CLI\n"
            "        id: install-codex\n"
            "        continue-on-error: true",
            installed,
        )
        self.assertIn(
            'npm install --prefix "$npm_prefix" --ignore-scripts --no-audit '
            '--no-fund "@openai/codex@${CODEX_VERSION}"',
            installed,
        )
        self.assertIn("scripts/stage-installed-codex-release.sh", installed)
        self.assertIn('echo "$release_root/bin" >> "$GITHUB_PATH"', installed)
        self.assertIn(
            'test "$(command -v codex)" = "$release_root/bin/codex"', installed
        )
        self.assertIn("scripts/test-installed-codex-qualification.sh", installed)
        self.assertIn(
            "      - name: Run canonical installed canary\n        if: always()",
            installed,
        )
        self.assertIn(
            "          PROJMUX_CODEX_INSTALL_OUTCOME: ${{ steps.install-codex.outcome }}",
            installed,
        )
        self.assertIn(
            "          PROJMUX_CODEX_EXPECTED_VERSION: ${{ matrix.codex-version }}",
            installed,
        )
        self.assertIn(
            "          PROJMUX_CODEX_EVIDENCE_RUN: "
            "github-actions:${{ github.run_id }}:${{ github.run_attempt }}",
            installed,
        )
        self.assertIn("          OPENAI_API_KEY: \"\"", installed)
        self.assertIn("          CODEX_API_KEY: \"\"", installed)
        self.assertIn("          CODEX_TOKEN: \"\"", installed)
        self.assertIn("      - name: Upload typed primitive result", installed)
        self.assertIn("        if: always()", installed)
        self.assertIn("          if-no-files-found: error", installed)
        self.assertIn("          retention-days: 14", installed)

        self.assertIn("    name: Installed Codex Qualification", aggregate)
        self.assertIn("    if: always()", aggregate)
        self.assertIn("      - installed-codex", aggregate)
        self.assertIn("            aggregate \\", aggregate)
        self.assertIn("            artifacts/installed-codex/qualification.json", aggregate)
        self.assertIn("            --required installed-codex", aggregate)
        self.assertIn("      - name: Upload typed qualification bundle", aggregate)

        # The volatile real-binary lane reports its own non-required status. It
        # can neither replace fake C01 nor flow into either stable aggregate.
        for stable_aggregate in (e2e_required, required_test):
            self.assertNotIn("installed-codex", stable_aggregate)

    def test_update_flow_runs_on_update_path_prs_and_schedule_outside_required_gates(
        self,
    ) -> None:
        ci_workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        workflow = (ROOT / ".github/workflows/update-flow.yml").read_text(
            encoding="utf-8"
        )

        # Triggers: update-path pull requests, a daily schedule, and dispatch.
        # There is no push trigger; the lane never runs on main pushes.
        self.assertIn("  pull_request:\n    paths:\n", workflow)
        lines = workflow.splitlines()
        start = lines.index("    paths:") + 1
        paths: list[str] = []
        for line in lines[start:]:
            if not line.startswith("      - "):
                break
            paths.append(line.removeprefix("      - "))
        self.assertEqual(
            paths,
            [
                '".github/workflows/update-flow.yml"',
                '"test/e2e/update-flow.sh"',
                '"scripts/test-e2e-update-docker.sh"',
                '"scripts/test-docker-run.sh"',
                '"test/docker/Dockerfile.node"',
                '"internal/app/updatecmd/**"',
                '"internal/app/update_channel.go"',
                '"internal/app/tmux.go"',
                '"internal/app/runtime_mutation_route.go"',
            ],
        )
        self.assertIn('    - cron: "41 4 * * *"', workflow)
        self.assertIn("  workflow_dispatch:", workflow)
        self.assertNotRegex(workflow, r"(?m)^  push:")
        self.assertIn("permissions:\n  contents: read\n", workflow)

        job = workflow_job(workflow, "update-flow")
        self.assertIn("    timeout-minutes: 30\n", job)
        self.assertIn("    runs-on: ubuntu-latest\n", job)
        self.assertEqual(
            step_script(workflow_step(job, "Run the npm update-flow e2e")),
            "make test-e2e-update",
        )

        # The registry-dependent lane stays outside the required checks and
        # the aggregate `Test`, whose required display names stay intact.
        self.assertNotIn("update-flow", ci_workflow)
        self.assertNotIn("test-e2e-update", ci_workflow)
        for stable_aggregate in (
            workflow_job(ci_workflow, "e2e-tests"),
            workflow_job(ci_workflow, "test"),
        ):
            self.assertNotIn("update-flow", stable_aggregate)
            self.assertNotIn("test-e2e-update", stable_aggregate)
        for name in (
            "Format",
            "Unit Tests",
            "NPM Packages",
            "Integration Tests",
            "E2E Tests",
        ):
            self.assertIn(f"    name: {name}\n", ci_workflow)

        base_env = {
            key: value
            for key, value in os.environ.items()
            if key not in {"CI", "GITHUB_ACTIONS", "PROJMUX_UPDATE_FLOW_STRICT"}
        }
        with tempfile.TemporaryDirectory() as temporary:
            temporary_path = Path(temporary)

            # A skip passes locally and fails under --strict.
            stubs = temporary_path / "bin"
            stubs.mkdir()
            for name, body in {
                "node": 'echo "v20.0.0"\n',
                "npm": 'if [ "$1" = "--version" ]; then echo "10.0.0"; exit 0; fi\n'
                "exit 1\n",
                "go": "exit 0\n",
            }.items():
                stub = stubs / name
                stub.write_text("#!/bin/sh\n" + body, encoding="utf-8")
                stub.chmod(0o700)
            suite_env = {
                **base_env,
                "PATH": f"{stubs}:/usr/bin:/bin",
                "HOME": str(temporary_path / "home"),
            }
            suite = str(ROOT / "test/e2e/update-flow.sh")
            for args, code, message in (
                ([], 0, "update-flow e2e SKIP: npm registry unreachable"),
                (
                    ["--strict"],
                    1,
                    "update-flow e2e: SKIP is a failure under --strict: "
                    "npm registry unreachable",
                ),
                (["--bogus"], 2, "usage: test/e2e/update-flow.sh [--strict]"),
            ):
                with self.subTest(suite_args=args):
                    completed = subprocess.run(
                        ["bash", suite, *args],
                        check=False,
                        capture_output=True,
                        text=True,
                        env=suite_env,
                    )
                    self.assertEqual(completed.returncode, code, completed.stderr)
                    self.assertIn(message, completed.stderr)

            # The host wrapper maps CI=true (or the explicit opt-in) to --strict.
            wrapper_root = temporary_path / "root"
            (wrapper_root / "scripts").mkdir(parents=True)
            wrapper = wrapper_root / "scripts/test-e2e-update-docker.sh"
            shutil.copy2(ROOT / "scripts/test-e2e-update-docker.sh", wrapper)
            runner = wrapper_root / "scripts/test-docker-run.sh"
            runner.write_text(
                '#!/usr/bin/env bash\nprintf "%s\\n" "$@"\n', encoding="utf-8"
            )
            runner.chmod(0o700)
            for extra, expected in (
                ({}, ["test/e2e/update-flow.sh"]),
                ({"CI": "true"}, ["test/e2e/update-flow.sh", "--strict"]),
                (
                    {"PROJMUX_UPDATE_FLOW_STRICT": "1"},
                    ["test/e2e/update-flow.sh", "--strict"],
                ),
            ):
                with self.subTest(wrapper_env=extra):
                    completed = subprocess.run(
                        ["bash", str(wrapper)],
                        check=False,
                        capture_output=True,
                        text=True,
                        env={**base_env, **extra},
                    )
                    self.assertEqual(completed.returncode, 0, completed.stderr)
                    self.assertEqual(completed.stdout.splitlines(), expected)

    def test_native_platform_payload_stages_as_canonical_release(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            temporary_path = Path(temporary)
            prefix = temporary_path / "npm"
            meta = prefix / "node_modules/@openai/codex"
            platform = prefix / "node_modules/@openai/codex-linux-x64"
            source_release = platform / "vendor/x86_64-unknown-linux-musl"
            native = source_release / "bin/codex"
            native.parent.mkdir(parents=True)
            meta.mkdir(parents=True)
            native.write_text(
                "#!/bin/sh\nprintf 'codex-cli 0.152.0\\n'\n", encoding="utf-8"
            )
            native.chmod(0o700)
            (meta / "package.json").write_text(
                json.dumps({"name": "@openai/codex", "version": "0.152.0"}),
                encoding="utf-8",
            )
            (platform / "package.json").write_text(
                json.dumps(
                    {"name": "@openai/codex", "version": "0.152.0-linux-x64"}
                ),
                encoding="utf-8",
            )
            manifest = {
                "layoutVersion": 1,
                "version": "0.152.0",
                "target": "x86_64-unknown-linux-musl",
                "variant": "codex",
                "entrypoint": "bin/codex",
                "resourcesDir": "codex-resources",
                "pathDir": "codex-path",
            }
            (source_release / "codex-package.json").write_text(
                json.dumps(manifest), encoding="utf-8"
            )
            release = temporary_path / "release/0.152.0-x86_64-unknown-linux-musl"
            stage = ROOT / "scripts/stage-installed-codex-release.sh"
            completed = subprocess.run(
                ["bash", str(stage), str(prefix), str(release), "0.152.0"],
                cwd=ROOT,
                check=False,
                capture_output=True,
                text=True,
            )
            self.assertEqual(completed.returncode, 0, completed.stderr)
            staged = release / "bin/codex"
            self.assertEqual(staged.resolve(), staged)
            self.assertEqual(staged.parent.parent, release)
            self.assertEqual((release / "codex").resolve(), staged)
            self.assertEqual(
                json.loads((release / "codex-package.json").read_text())["version"],
                "0.152.0",
            )
            version = subprocess.run(
                [str(staged), "--version"],
                check=True,
                capture_output=True,
                text=True,
            ).stdout.strip()
            self.assertEqual(version, "codex-cli 0.152.0")

            # npm normally hoists the optional platform alias beside the meta
            # package. Retain nested compatibility for installers that do not,
            # but never choose silently when both valid locations exist.
            nested = meta / "node_modules/@openai/codex-linux-x64"
            nested.parent.mkdir(parents=True)
            shutil.move(platform, nested)
            nested_release = temporary_path / "nested-release"
            nested_result = subprocess.run(
                ["bash", str(stage), str(prefix), str(nested_release), "0.152.0"],
                cwd=ROOT,
                check=False,
                capture_output=True,
                text=True,
            )
            self.assertEqual(nested_result.returncode, 0, nested_result.stderr)
            self.assertEqual(
                (nested_release / "codex").resolve(), nested_release / "bin/codex"
            )

            shutil.copytree(nested, platform)
            ambiguous_release = temporary_path / "ambiguous-release"
            ambiguous = subprocess.run(
                [
                    "bash",
                    str(stage),
                    str(prefix),
                    str(ambiguous_release),
                    "0.152.0",
                ],
                cwd=ROOT,
                check=False,
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(ambiguous.returncode, 0)
            self.assertIn("platform package resolution is ambiguous", ambiguous.stderr)
            self.assertFalse(ambiguous_release.exists())

            shutil.rmtree(platform)
            bad_release = temporary_path / "bad-release"
            manifest["version"] = "0.151.0"
            nested_source_release = nested / "vendor/x86_64-unknown-linux-musl"
            (nested_source_release / "codex-package.json").write_text(
                json.dumps(manifest), encoding="utf-8"
            )
            rejected = subprocess.run(
                ["bash", str(stage), str(prefix), str(bad_release), "0.152.0"],
                cwd=ROOT,
                check=False,
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(rejected.returncode, 0)
            self.assertFalse(bad_release.exists())

            shutil.rmtree(nested)
            missing_release = temporary_path / "missing-release"
            missing = subprocess.run(
                ["bash", str(stage), str(prefix), str(missing_release), "0.152.0"],
                cwd=ROOT,
                check=False,
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(missing.returncode, 0)
            self.assertIn("platform package was not found", missing.stderr)
            self.assertFalse(missing_release.exists())

    def test_race_children_preserve_coverage_behind_the_stable_aggregate(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        core = workflow_job(workflow, "race-core")
        broker = workflow_job(workflow, "race-broker")
        appserver = workflow_job(workflow, "race-appserver")
        aggregate = workflow_job(workflow, "race")
        required_test = workflow_job(workflow, "test")

        for package in (
            "./internal/integrations/metadata/...",
            "./internal/core/notify/...",
            "./internal/core/recentwindows/...",
        ):
            self.assertIn(package, core)
        self.assertIn(
            "go test -race -count=2 ./internal/integrations/agents/codexbroker/...",
            broker,
        )
        self.assertIn(
            "go test -race -count=2 ./internal/integrations/agents/codexappserver/...",
            appserver,
        )

        self.assertIn("    name: Race Tests", aggregate)
        self.assertIn("    if: always()", aggregate)
        for child in ("race-core", "race-broker", "race-appserver"):
            self.assertIn(f"      - {child}", aggregate)
            self.assertIn(f"--required {child}", aggregate)
        self.assertIn("      - race", required_test)
        self.assertIn("--required race", required_test)
        self.assertNotIn("      - race-broker", required_test)
        self.assertNotIn("      - race-appserver", required_test)

    def test_broker_and_appserver_failure_make_race_tests_red(self) -> None:
        children = ("race-core", "race-broker", "race-appserver")
        gate = ROOT / "scripts/required-gate.py"
        for failed in ("race-broker", "race-appserver"):
            with self.subTest(failed=failed):
                results = {
                    child: {"result": "failure" if child == failed else "success"}
                    for child in children
                }
                command = [
                    sys.executable,
                    str(gate),
                    "--results-json",
                    json.dumps(results),
                ]
                for child in children:
                    command.extend(("--required", child))
                completed = subprocess.run(
                    command,
                    cwd=ROOT,
                    check=False,
                    capture_output=True,
                    text=True,
                )
                self.assertEqual(completed.returncode, 1)
                self.assertIn(
                    f"required gate: unsuccessful children: {failed}=failure",
                    completed.stderr,
                )

    def test_artifact_uploads_run_only_on_github_com(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        # The four Security evidence uploads plus four e2e uploads, three unit evidence uploads and the tested tree.
        self.assertEqual(assert_artifact_uploads_run_only_on_github_com(workflow), 12)

    def test_artifact_upload_contract_rejects_a_missing_condition(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        for job_id, name, step in artifact_upload_steps(workflow):
            # Identical if: lines repeat across steps, so mutate this block only;
            # its artifact name makes the whole block unique in the workflow.
            self.assertEqual(workflow.count(step), 1, f"{job_id} {name}")
            condition = step_field(step, "if")
            status = UPLOAD_STEP_STATUS[name]
            for dropped, remaining in (
                ("server", status),
                ("status", GITHUB_COM_ONLY),
            ):
                with self.subTest(job=job_id, step=name, dropped=dropped):
                    old_line = f"        if: {condition}"
                    self.assertEqual(step.count(old_line), 1)
                    mutated_step = step.replace(old_line, f"        if: {remaining}")
                    mutated = workflow.replace(step, mutated_step)
                    self.assertEqual(
                        len(mutated.splitlines()), len(workflow.splitlines())
                    )
                    with self.assertRaises(AssertionError):
                        assert_artifact_uploads_run_only_on_github_com(mutated)

    def test_main_push_skips_only_a_tree_a_pull_request_run_passed(self) -> None:
        ci = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        main = (ROOT / ".github/workflows/main-ci.yml").read_text(encoding="utf-8")
        triggers = ci[ci.index("\non:\n") : ci.index("\nconcurrency:\n")]
        self.assertEqual(
            triggers.strip(),
            'on:\n  workflow_call:\n  pull_request:\n  schedule:\n    - cron: "17 3 * * *"',
        )
        self.assertIn("\non:\n  push:\n    branches:\n      - main\n\n", main)
        # Newer pushes cancel older ones before the lookup, never after it, and
        # the group differs from the one ci.yml derives from the caller's name.
        self.assertIn(
            "\nconcurrency:\n  group: push-to-main\n  cancel-in-progress: true\n", main
        )
        # The lookup may fail in any way; the suite then still runs.
        self.assertIn("    continue-on-error: true\n", workflow_job(main, "tested-tree"))
        self.assertIn(
            "    if: ${{ !cancelled() && needs.tested-tree.outputs.tested != 'true' }}\n"
            "    uses: ./.github/workflows/ci.yml",
            workflow_job(main, "ci"),
        )
        # The tree is recorded only after the gate has accepted every child.
        test = workflow_job(ci, "test")
        self.assertLess(
            test.index("- name: Require every child to succeed"),
            test.index("- name: Record the tested tree"),
        )
        self.assertIn(
            "name: tested-tree-${{ steps.tested-tree.outputs.tree }}",
            workflow_step(test, "Record the tested tree"),
        )

    def test_tested_tree_lookup_confirms_the_run_or_says_false(self) -> None:
        tree = "a" * 40
        passed = {
            "path": ".github/workflows/ci.yml",
            "event": "pull_request",
            "status": "completed",
            "conclusion": "success",
            "head_repository": {"full_name": "o/r"},
            "html_url": "https://example.invalid/run/7",
        }
        found = {"artifacts": [{"name": f"tested-tree-{tree}", "workflow_run": {"id": 7}}]}
        cases = {
            "passed": (found, passed, "true"),
            "no artifact": ({"artifacts": []}, passed, "false"),
            "another tree": (
                {"artifacts": [{"name": "tested-tree-b", "workflow_run": {"id": 7}}]},
                passed,
                "false",
            ),
            "failed": (found, {**passed, "conclusion": "failure"}, "false"),
            "rerunning": (found, {**passed, "status": "in_progress", "conclusion": None}, "false"),
            "not a pull request": (found, {**passed, "event": "schedule"}, "false"),
            "another workflow": (found, {**passed, "path": ".github/workflows/x.yml"}, "false"),
            "fork": (found, {**passed, "head_repository": {"full_name": "f/r"}}, "false"),
            "deleted fork": (found, {**passed, "head_repository": None}, "false"),
            "listing refused": (None, passed, "false"),
            "run refused": (found, None, "false"),
            "unexpected answer": ({}, passed, "false"),
        }
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            gh = root / "gh"
            gh.write_text(
                "#!/bin/sh\n"
                'case "$2" in\n'
                f'"repos/o/r/actions/artifacts?name=tested-tree-{tree}&per_page=100") f=list ;;\n'
                "repos/o/r/actions/runs/7) f=run ;;\n"
                "*) exit 9 ;;\n"
                "esac\n"
                f'cat "{root}/$f"\n',
                encoding="utf-8",
            )
            gh.chmod(0o700)
            for name, (listing, run, expected) in cases.items():
                with self.subTest(case=name):
                    for file, answer in (("list", listing), ("run", run)):
                        (root / file).unlink(missing_ok=True)
                        if answer is not None:
                            (root / file).write_text(json.dumps(answer), encoding="utf-8")
                    completed = subprocess.run(
                        [sys.executable, str(ROOT / "scripts/tested-tree.py"),
                         "--repo", "o/r", "--tree", tree],
                        check=False, capture_output=True, text=True,
                        env={**os.environ, "PATH": str(root) + os.pathsep + os.environ["PATH"]},
                    )
                    self.assertEqual(completed.returncode, 0, completed.stderr)
                    self.assertEqual(completed.stdout, f"tested={expected}\n")

    def test_darwin_children_preserve_every_command(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        assert_darwin_children(workflow)
        for child, commands in DARWIN_COMMANDS.items():
            job = workflow_job(workflow, child)
            mutations = [job.replace("macos-15", "ubuntu-latest"),
                         job.replace("    timeout-minutes: 30", "    timeout-minutes: 60"),
                         "    if: false\n" + job,
                         "    continue-on-error: true\n" + job]
            for name, command in commands.items():
                step = workflow_step(job, name)
                mutations += [job.replace(command, "true"),
                              job.replace(step, "        if: false\n" + step),
                              job.replace(step, "        continue-on-error: true\n" + step)]
            mutations += [job.replace('CGO_ENABLED: "1"', 'CGO_ENABLED: "0"')]
            first_name = next(iter(commands))
            first_block = f"      - name: {first_name}\n" + workflow_step(job, first_name)
            mutations += [job.replace(first_block, "") + "\n" + first_block]
            for mutation in mutations:
                if mutation == job:
                    continue
                with self.subTest(child=child, mutation=mutation):
                    with self.assertRaises(AssertionError):
                        assert_darwin_children(workflow.replace(job, mutation))
        for child in DARWIN_COMMANDS:
            with self.subTest(missing_job=child):
                with self.assertRaises(AssertionError):
                    assert_darwin_children(workflow.replace(f"  {child}:\n", f"  absent-{child}:\n"))
        aggregate = workflow_job(workflow, "darwin-native")
        mutations = [aggregate.replace("if: always()", "if: success()"),
                     aggregate.replace("    name: Darwin Native Key Adapter", "    name: Darwin")]
        for child in DARWIN_COMMANDS:
            mutations += [aggregate.replace(f"      - {child}\n", ""),
                          aggregate.replace(f"--required {child}", "--required absent")]
        for mutation in mutations:
            with self.subTest(aggregate=mutation):
                with self.assertRaises(AssertionError):
                    assert_darwin_children(workflow.replace(aggregate, mutation))

    def test_darwin_aggregate_rejects_every_incomplete_child(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        aggregate = workflow_job(workflow, "darwin-native")
        script = step_script(workflow_step(aggregate, "Require every Darwin child to succeed"))
        success = {child: {"result": "success"} for child in DARWIN_COMMANDS}
        cases = [("all success", success, 0)]
        for child in DARWIN_COMMANDS:
            for status in ("failure", "cancelled", "skipped", None):
                results = {**success, child: {"result": status}}
                cases.append((f"{child}={status}", results, 1))
            cases.append((f"missing {child}", {k: v for k, v in success.items() if k != child}, 1))
        for name, results, expected in cases:
            with self.subTest(outcome=name):
                completed = subprocess.run(
                    ["bash", "-e", "-o", "pipefail", "-c", script], cwd=ROOT,
                    capture_output=True, text=True, check=False,
                    env={**os.environ, "REQUIRED_RESULTS": json.dumps(results)},
                )
                self.assertEqual(completed.returncode, expected, completed.stderr)

    def test_darwin_processhost_race_budget_preserves_full_coverage(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        assert_darwin_processhost_race_budget(workflow)
        step = workflow_step(
            workflow_job(workflow, "darwin-build"),
            "Exercise owned process lifetime and Claude streams",
        )
        for mutation in [
            workflow.replace(workflow_job(workflow, "darwin-build"),
                             workflow_job(workflow, "darwin-build").replace("    timeout-minutes: 30\n", "", 1)),
            workflow.replace(workflow_job(workflow, "darwin-build"),
                             workflow_job(workflow, "darwin-build").replace("    timeout-minutes: 30\n", "    timeout-minutes: 60\n", 1)),
        ]:
            with self.assertRaises(AssertionError):
                assert_darwin_processhost_race_budget(mutation)
        marker = "      - name: Exercise owned process lifetime and Claude streams\n"
        block = marker + step + "\n"
        command = step_script(step).strip()
        mutations = {
            "saturated budget": block.replace("-timeout=300s", "-timeout=120s"),
            "below minimum": block.replace("-timeout=300s", "-timeout=299s"),
            "implicit budget": block.replace("-timeout=300s ", ""),
            "race omitted": block.replace("-race ", ""),
            "filtered tests": block.replace(command, command + " -run '^TestStop'"),
            "cached tests": block.replace("-count=1", "-count=0"),
            "soft failure": block.replace(
                marker, marker + "        continue-on-error: true\n"
            ),
            "skipped suite": block.replace(marker, marker + "        if: false\n"),
        }
        for name, mutation in mutations.items():
            with self.subTest(mutation=name):
                self.assertNotEqual(mutation, block)
                with self.assertRaises(AssertionError):
                    assert_darwin_processhost_race_budget(
                        workflow.replace(block, mutation)
                    )

    def test_darwin_native_compiles_every_test_package_behind_the_aggregate(
        self,
    ) -> None:
        # Linux jobs never build darwin test files, so a Linux-only test helper
        # used from an untagged test broke darwin compilation unnoticed.
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        assert_darwin_native_compiles_every_test_package(workflow)

        # The job stays an aggregate child, not a required check of its own.
        self.assertIn(
            "    name: Darwin Native Key Adapter\n", workflow_job(workflow, "darwin-native")
        )
        for job, name in {
            "fmt": "Format",
            "unit": "Unit Tests",
            "npm-pack": "NPM Packages",
            "integration": "Integration Tests",
            "e2e-tests": "E2E Tests",
        }.items():
            self.assertIn(f"    name: {name}\n", workflow_job(workflow, job))

    def test_darwin_native_contract_rejects_a_missing_test_compile_step(self) -> None:
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        darwin = workflow_job(workflow, "darwin-build")
        step = workflow_step(darwin, DARWIN_TEST_COMPILE_STEP)
        marker = f"      - name: {DARWIN_TEST_COMPILE_STEP}\n"
        block = marker + step + "\n"
        self.assertEqual(workflow.count(block), 1)
        command = f"        run: {DARWIN_TEST_COMPILE_COMMAND}"
        cgo = '          CGO_ENABLED: "1"'
        mutations = {
            "step removed": workflow.replace(block, ""),
            "step renamed": workflow.replace(
                marker, "      - name: Compile darwin tests\n"
            ),
            "package only": workflow.replace(
                command, "        run: go test -exec /usr/bin/true ./internal/platformkeys"
            ),
            "tests executed": workflow.replace(
                command, "        run: go test -count=1 ./..."
            ),
            "cgo off": workflow.replace(
                block, block.replace(cgo, '          CGO_ENABLED: "0"')
            ),
            "soft failure": workflow.replace(
                block, block.replace(marker, marker + "        continue-on-error: true\n")
            ),
            "dropped from aggregate needs": workflow.replace(
                "      - darwin-native\n", ""
            ),
            "dropped from aggregate gate": workflow.replace(
                "--required darwin-native ", ""
            ),
        }
        for name, mutated in mutations.items():
            with self.subTest(mutation=name):
                self.assertNotEqual(mutated, workflow)
                with self.assertRaises(AssertionError):
                    assert_darwin_native_compiles_every_test_package(mutated)


DOCKER_INVOCATION_END = "--projmux-fake-docker-invocation-end--"
SUITE_RUNNER_STRIPPED_ENV = (
    "PROJMUX_TEST_DOCKER_NETWORK",
    "GOMAXPROCS",
    "GOFLAGS",
    "PROJMUX_TEST_PREBUILT_BIN",
    "PROJMUX_TEST_PREBUILT_SHA256",
    "XDG_CACHE_HOME",
    "PROJMUX_TEST_GOCACHE",
    "PROJMUX_TEST_GOMODCACHE",
    "PROJMUX_TEST_SKIP_PREFETCH",
    "PROJMUX_TEST_BASH_TRACE",
    "PROJMUX_TEST_IMAGE",
    "PROJMUX_E2E_ARTIFACTS",
    "GOCACHE",
)
GOCACHE_ASSIGNMENT = re.compile(r"(?<![\w${])GOCACHE=")


def docker_run_options(argv: list[str]) -> dict[str, object]:
    if not argv or argv[0] != "run":
        raise AssertionError(f"not a docker run invocation: {argv}")
    valued = {
        "--network": "network",
        "--user": "user",
        "-e": "env",
        "--mount": "mount",
        "-v": "volume",
        "-w": "workdir",
    }
    parsed: dict[str, list[str]] = {name: [] for name in valued.values()}
    index = 1
    while index < len(argv) and argv[index].startswith("-"):
        option = argv[index]
        if option == "--rm":
            index += 1
            continue
        if option not in valued or index + 1 >= len(argv):
            raise AssertionError(f"unexpected docker run option {option!r} in {argv}")
        parsed[valued[option]].append(argv[index + 1])
        index += 2
    env: dict[str, list[str]] = {}
    for pair in parsed["env"]:
        name, _, value = pair.partition("=")
        env.setdefault(name, []).append(value)
    volumes = []
    for spec in parsed["volume"]:
        host, container, mode = spec.rsplit(":", 2)
        volumes.append((host, container, mode))
    return {
        "network": parsed["network"],
        "env": env,
        "volumes": volumes,
        "mounts": parsed["mount"],
        "command": argv[index:],
    }


def shell_word(text: str) -> str:
    if text.startswith('"'):
        end = 1
        while end < len(text) and text[end] != '"':
            end += 2 if text[end] == "\\" else 1
        return text[1:end]
    if text.startswith("'"):
        return text[1 : text.find("'", 1)]
    return re.split(r"[\s;&|]", text, maxsplit=1)[0]


def inherits_gocache(value: str) -> bool:
    if not value.startswith("${GOCACHE:-") or not value.endswith("}"):
        return False
    depth = 0
    for index, char in enumerate(value):
        if char == "{":
            depth += 1
        elif char == "}":
            depth -= 1
            if depth == 0:
                return index == len(value) - 1
    return False


def gocache_overwrites(text: str) -> list[tuple[int, str]]:
    lines = text.splitlines()

    def assignments(name: str) -> list[tuple[int, str]]:
        pattern = re.compile(rf"(?<![\w${{]){re.escape(name)}=")
        found = []
        for number, line in enumerate(lines, start=1):
            if line.lstrip().startswith("#"):
                continue
            for match in pattern.finditer(line):
                found.append((number, shell_word(line[match.end() :])))
        return found

    offending = []
    for number, value in assignments("GOCACHE"):
        if inherits_gocache(value):
            continue
        indirect = re.fullmatch(r"\$(\w+)|\$\{(\w+)\}", value)
        if indirect:
            sources = assignments(indirect.group(1) or indirect.group(2))
            if sources and all(inherits_gocache(source) for _, source in sources):
                continue
        offending.append((number, lines[number - 1].strip()))
    return offending


class SuiteContainerBuildCacheContractTest(unittest.TestCase):
    suite = "test/integration/build-cache-contract-suite.sh"

    def run_suite_runner(
        self, temporary: Path, overrides: dict[str, str]
    ) -> list[list[str]]:
        fake_bin = temporary / "bin"
        fake_bin.mkdir()
        calls = temporary / "docker-calls"
        docker = fake_bin / "docker"
        # A host daemon sees the checkout: answer the workspace probe (a run
        # with a --mount bind) by hashing the requested files in that source.
        docker.write_text(
            '#!/bin/sh\nprintf "%s\\n" "$@" >> "$FAKE_DOCKER_CALLS"\n'
            f'printf "%s\\n" "{DOCKER_INVOCATION_END}" >> "$FAKE_DOCKER_CALLS"\n'
            "prev= source= target= workdir=\n"
            'for arg do\n'
            '  case "$prev" in\n'
            '    --mount) case "$arg" in type=bind,*)\n'
            '      source="${arg#*source=}"; source="${source%%,*}"\n'
            '      target="${arg#*target=}"; target="${target%%,*}";; esac;;\n'
            '    -w) workdir="$arg";;\n'
            "  esac\n"
            '  prev="$arg"\n'
            "done\n"
            '[ -n "$source" ] || exit 0\n'
            'while [ "$1" != sha256sum ]; do shift; done\n'
            "shift\n"
            'cd "$source${workdir#"$target"}" && exec sha256sum "$@"\n',
            encoding="utf-8",
        )
        docker.chmod(0o700)
        home = temporary / "home"
        home.mkdir()
        env = {
            key: value
            for key, value in os.environ.items()
            if key not in SUITE_RUNNER_STRIPPED_ENV
        }
        env.update(
            {
                "PATH": str(fake_bin) + os.pathsep + os.environ["PATH"],
                "HOME": str(home),
                "FAKE_DOCKER_CALLS": str(calls),
                "PROJMUX_TEST_SKIP_IMAGE_BUILD": "1",
                "PROJMUX_E2E_ARTIFACTS": str(temporary / "evidence"),
            }
        )
        env.update(overrides)
        completed = subprocess.run(
            ["bash", str(ROOT / "scripts/test-docker-run.sh"), self.suite],
            cwd=ROOT,
            check=False,
            capture_output=True,
            text=True,
            env=env,
        )
        self.assertEqual(completed.returncode, 0, completed.stderr)
        invocations: list[list[str]] = [[]]
        for line in calls.read_text(encoding="utf-8").splitlines():
            if line == DOCKER_INVOCATION_END:
                invocations.append([])
            else:
                invocations[-1].append(line)
        self.assertEqual(invocations.pop(), [])
        # Exactly one workspace probe, which finds the checkout, so nothing is
        # staged. The remaining invocations are the ones each test models.
        probes = [
            argv
            for argv in invocations
            if argv[0] == "run" and docker_run_options(argv)["mounts"]
        ]
        self.assertEqual(len(probes), 1, invocations)
        self.assertEqual(
            docker_run_options(probes[0])["mounts"],
            [f"type=bind,source={ROOT},target=/projmux-probe,readonly"],
        )
        self.assertEqual([argv for argv in invocations if argv[0] == "volume"], [])
        return [argv for argv in invocations if argv is not probes[0]]

    def suite_invocation(self, invocations: list[list[str]]) -> dict[str, object]:
        suites = [argv for argv in invocations if argv and argv[-1] == self.suite]
        self.assertEqual(len(suites), 1, invocations)
        parsed = docker_run_options(suites[0])
        self.assertEqual(parsed["command"][-2:], ["bash", self.suite])
        return parsed

    def prepared_caches(self, temporary: Path) -> dict[str, str]:
        modcache = temporary / "gomodcache"
        modcache.mkdir()
        shutil.copyfile(ROOT / "go.sum", modcache / ".projmux-go-sum")
        return {
            "PROJMUX_TEST_GOMODCACHE": str(modcache),
            "PROJMUX_TEST_GOCACHE": str(temporary / "gocache"),
        }

    def test_suite_run_mounts_the_runner_build_cache_at_gocache(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            temporary = Path(directory).resolve()
            caches = self.prepared_caches(temporary)
            invocations = self.run_suite_runner(temporary, caches)
            self.assertEqual(
                len(invocations), 1, "a stamped module cache must not prefetch"
            )
            suite = self.suite_invocation(invocations)
            self.assertEqual(suite["env"].get("GOCACHE"), ["/gocache"])
            build_mounts = [
                volume for volume in suite["volumes"] if volume[1] == "/gocache"
            ]
            self.assertEqual(
                build_mounts, [(caches["PROJMUX_TEST_GOCACHE"], "/gocache", "rw")]
            )
            self.assertTrue(Path(caches["PROJMUX_TEST_GOCACHE"]).is_dir())
            for argv in invocations:
                for argument in argv:
                    self.assertNotIn("/tmp/projmux-gocache", argument)

    def test_suite_run_defaults_the_build_cache_to_the_prefetch_location(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            temporary = Path(directory).resolve()
            invocations = self.run_suite_runner(temporary, {})
            default = str(temporary / "home/.cache/projmux/test-gocache")
            suite = self.suite_invocation(invocations)
            self.assertEqual(suite["env"].get("GOCACHE"), ["/gocache"])
            self.assertEqual(
                [volume for volume in suite["volumes"] if volume[1] == "/gocache"],
                [(default, "/gocache", "rw")],
            )
            prefetch = [
                argv for argv in invocations if argv[-3:] == ["go", "mod", "download"]
            ]
            self.assertEqual(len(prefetch), 1, invocations)
            self.assertEqual(
                [
                    volume
                    for volume in docker_run_options(prefetch[0])["volumes"]
                    if volume[1] == "/gocache"
                ],
                [(default, "/gocache", "rw")],
            )

    def test_suite_run_keeps_network_workspace_and_home_isolation(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            temporary = Path(directory).resolve()
            caches = self.prepared_caches(temporary)
            suite = self.suite_invocation(self.run_suite_runner(temporary, caches))
            self.assertEqual(suite["network"], ["none"])
            volumes = suite["volumes"]
            self.assertIn((str(ROOT), "/workspace", "ro"), volumes)
            self.assertEqual(
                [volume for volume in volumes if volume[1] == "/workspace"],
                [(str(ROOT), "/workspace", "ro")],
            )
            isolated = {
                "HOME": "/tmp/projmux-home",
                "XDG_CACHE_HOME": "/tmp/projmux-cache",
                "XDG_CONFIG_HOME": "/tmp/projmux-config",
                "XDG_RUNTIME_DIR": "/tmp/projmux-runtime",
                "XDG_STATE_HOME": "/tmp/projmux-state",
            }
            for name, value in isolated.items():
                self.assertEqual(suite["env"].get(name), [value], name)
            self.assertEqual(
                {container for _, container, mode in volumes if mode == "rw"},
                {"/evidence", "/gocache"},
            )
            self.assertIn((str(temporary / "evidence"), "/evidence", "rw"), volumes)
            self.assertEqual(
                [volume for volume in volumes if volume[1] == "/gomodcache"],
                [(caches["PROJMUX_TEST_GOMODCACHE"], "/gomodcache", "ro")],
            )
            build_cache = Path("/gocache")
            for protected in (*isolated.values(), "/workspace"):
                protected_path = Path(protected)
                self.assertNotEqual(build_cache, protected_path)
                self.assertNotIn(protected_path, build_cache.parents)
                self.assertNotIn(build_cache, protected_path.parents)

    def test_smoke_env_honors_an_inherited_build_cache(self) -> None:
        script = (
            'set -euo pipefail\nsource "$1"\nsmoke_setup_env\n'
            'printf "%s\\n%s\\n" "$GOCACHE" "$PROJMUX_SMOKE_WORKDIR"\n'
        )
        with tempfile.TemporaryDirectory() as directory:
            temporary = Path(directory).resolve()
            inherited = temporary / "inherited-gocache"
            env = {
                key: value
                for key, value in os.environ.items()
                if key not in ("GOCACHE", "PROJMUX_E2E_ARTIFACTS", "PROJMUX_E2E_SUITE")
            }
            env["TMPDIR"] = str(temporary)
            cases = (("inherited", {"GOCACHE": str(inherited)}), ("unset", {}))
            smoke = str(ROOT / "test/lib/smoke.sh")
            for label, overrides in cases:
                with self.subTest(gocache=label):
                    completed = subprocess.run(
                        ["bash", "-c", script, "smoke-env", smoke],
                        cwd=ROOT,
                        check=False,
                        capture_output=True,
                        text=True,
                        env={**env, **overrides},
                    )
                    self.assertEqual(completed.returncode, 0, completed.stderr)
                    gocache, workdir = completed.stdout.splitlines()
                    self.assertEqual(Path(workdir).parent, temporary)
                    if overrides:
                        self.assertEqual(gocache, str(inherited))
                        self.assertTrue(inherited.is_dir())
                        self.assertFalse((Path(workdir) / "go-cache").exists())
                    else:
                        self.assertEqual(gocache, f"{workdir}/go-cache")
                        self.assertTrue(Path(gocache).is_dir())

    def test_no_suite_script_overwrites_an_inherited_build_cache(self) -> None:
        self.assertEqual(
            gocache_overwrites('export GOCACHE="$X/go-cache"\n'),
            [(1, 'export GOCACHE="$X/go-cache"')],
        )
        self.assertEqual(
            gocache_overwrites('cache="$X"\nGOCACHE="$cache" make build\n'),
            [(2, 'GOCACHE="$cache" make build')],
        )
        self.assertEqual(
            gocache_overwrites('export GOCACHE="${GOCACHE:-${X}/go-cache}"\n'), []
        )
        self.assertEqual(
            gocache_overwrites(
                'cache="${GOCACHE:-$X/go-cache}"\nGOCACHE="$cache" make build\n'
            ),
            [],
        )

        smoke = ROOT / "test/lib/smoke.sh"
        scripts = [smoke, *sorted((ROOT / "test/integration").glob("*.sh"))]
        self.assertTrue(
            GOCACHE_ASSIGNMENT.search(smoke.read_text(encoding="utf-8")),
            "the scan must see the smoke lib build cache assignment",
        )
        offending = [
            f"{script.relative_to(ROOT)}:{number}: {line}"
            for script in scripts
            for number, line in gocache_overwrites(script.read_text(encoding="utf-8"))
        ]
        self.assertEqual(
            offending, [], "GOCACHE assignments must keep an inherited cache"
        )


if __name__ == "__main__":
    unittest.main()
