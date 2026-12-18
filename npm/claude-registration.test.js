"use strict";

const assert = require("assert");
const fs = require("fs");
const os = require("os");
const path = require("path");
const { spawnSync } = require("child_process");

const launcher = path.resolve(process.argv[2] || path.join(__dirname, "projmux.js"));
const root = fs.mkdtempSync(path.join(os.tmpdir(), "pmx-npm-hook-"));
try {
  const prefix = path.join(root, "initial prefix");
  const modules = path.join(prefix, "lib", "node_modules");
  const shim = path.join(modules, "projmux", "npm", "projmux.js");
  const platform = path.join(modules, "@projmux", `${process.platform}-${process.arch}`, "bin", "projmux");
  fs.mkdirSync(path.dirname(shim), { recursive: true });
  fs.mkdirSync(path.dirname(platform), { recursive: true });
  fs.mkdirSync(path.join(prefix, "bin"));
  fs.copyFileSync(launcher, shim);
  fs.chmodSync(shim, 0o755);
  fs.symlinkSync("../lib/node_modules/projmux/npm/projmux.js", path.join(prefix, "bin", "projmux"));
  fs.writeFileSync(platform, `#!/usr/bin/env node
const fs = require("fs");
fs.writeFileSync(process.env.REPORT, JSON.stringify({
  parent: process.ppid,
  argv: process.argv.slice(2),
  input: fs.readFileSync(0, "utf8"),
  installer: process.env.PROJMUX_INSTALLER || "",
}));
if (process.env.CONTROL_EXIT) {
  process.stdout.write("fixture stdout\u005cn");
  process.stderr.write("fixture stderr\u005cn");
  process.exitCode = Number(process.env.CONTROL_EXIT);
}
`, { mode: 0o755 });

  const input = '{"hook_event_name":"SessionStart","source":"startup"}\n';
  const report = path.join(root, "report.json");
  const hook = "exec projmux internal claude-endpoint-register >/dev/null 2>&1";
  const managed = {
    PMX_INTERNAL_ACTIVATION_PANE_UID: "fixture-pane",
    PMX_INTERNAL_ACTIVATION_GENERATION: "fixture-generation",
    PMX_INTERNAL_CLAUDE_REGISTRY_PATH: path.join(root, "fixture-registry.json"),
    CLAUDE_CODE_MESSAGING_SOCKET: path.join(root, "fake.sock"),
    CLAUDE_CODE_MESSAGING_TOKEN: "fixture-only-token",
  };
  function invoke(binDir, command, env, status = 0) {
    fs.rmSync(report, { force: true });
    const result = spawnSync("/bin/sh", ["-c", command], {
      input,
      encoding: "utf8",
      timeout: 5000,
      env: {
        HOME: root,
        PATH: binDir + path.delimiter + path.dirname(process.execPath) + ":/usr/bin:/bin",
        REPORT: report,
        ...env,
      },
    });
    assert.ifError(result.error);
    assert.strictEqual(result.status, status, result.stderr);
    assert.strictEqual(result.stdout, status ? "fixture stdout\n" : "");
    assert.strictEqual(result.stderr, status ? "fixture stderr\n" : "");
    return JSON.parse(fs.readFileSync(report, "utf8"));
  }

  function registration(binDir, command, installer) {
    const observed = invoke(binDir, command, managed);
    assert.strictEqual(observed.parent, process.pid, "registration must keep the provider as direct parent");
    assert.deepStrictEqual(observed.argv, ["internal", "claude-endpoint-register"]);
    assert.strictEqual(observed.input, input);
    assert.strictEqual(observed.installer, installer);
  }
  registration(path.dirname(platform), hook, "");
  registration(path.join(prefix, "bin"), hook, "npm");

  const moved = path.join(root, "moved 'prefix");
  fs.renameSync(prefix, moved);
  const bin = path.join(moved, "bin");
  registration(bin, hook, "npm");

  const registrationCommand = "exec projmux internal claude-endpoint-register";
  for (const [command, extraEnv, argv] of [
    ["exec projmux --version", managed, ["--version"]],
    [registrationCommand, {}],
    [registrationCommand, { ...managed, PMX_INTERNAL_CLAUDE_REGISTRY_PATH: "" }],
    [registrationCommand + " extra", managed, ["internal", "claude-endpoint-register", "extra"]],
    [registrationCommand, { ...managed, PMX_INTERNAL_CLAUDE_PROCESS_BINDING: "{}" }],
    [registrationCommand, { ...managed, PMX_INTERNAL_CLAUDE_PROCESS_HOST: "fixture-host" }],
  ]) {
    const observed = invoke(bin, command, { ...extraEnv, CONTROL_EXIT: "23" }, 23);
    assert.notStrictEqual(observed.parent, process.pid, `must still use the Node launcher: ${command}`);
    assert.deepStrictEqual(observed.argv, argv || ["internal", "claude-endpoint-register"]);
    assert.strictEqual(observed.input, input);
    assert.strictEqual(observed.installer, "npm");
  }
  assert.ok(!fs.existsSync(path.join(moved, path.relative(prefix, path.dirname(shim)), ".install-residue-reported")));
} finally {
  fs.rmSync(root, { recursive: true, force: true });
}
