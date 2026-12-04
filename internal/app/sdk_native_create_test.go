package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	configpkg "github.com/crevissepartners/projmux/internal/config"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/agents/sessionhistory"
	storepkg "github.com/crevissepartners/projmux/internal/integrations/metadata"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The CLI and the public SDK each run against their own existing endpoint
// fixture, including real observer/broker children. No fixture dispatch init or
// provider auth is used.
func TestSDKNativeCodexCreateExplicitRootsAndFrozenEnvironment(t *testing.T) {
	requireRealTmux(t)
	binary := sdkCreateBinary(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 required for protocol fixture")
	}
	ambientPath := os.Getenv("PATH")
	for _, lane := range []string{"cli", "sdk-a"} {
		sdk := lane != "cli"
		t.Run(lane, func(t *testing.T) {
			// Provider and broker Unix sockets must fit even under a long CI TMPDIR.
			root, err := os.MkdirTemp("/tmp", "pmxb")
			if err != nil {
				t.Fatal(err)
			}
			retired, protocolWaited := false, false
			t.Cleanup(func() {
				if retired && protocolWaited {
					if err := os.RemoveAll(root); err != nil {
						t.Error(err)
					}
				} else {
					t.Logf("preserved unresolved native fixture root=%s; owner review required", root)
				}
			})
			t.Logf("native create fixture root=%s", root)
			home, state, config := filepath.Join(root, "home"), filepath.Join(root, "state", "projmux"), filepath.Join(root, "config", "projmux")
			providerRoot := filepath.Join(root, "codex")
			bin := filepath.Join(home, ".local", "bin")
			observerLog := filepath.Join(root, "observer-receipts.tsv")
			executable := filepath.Join(root, "projmux")
			relaunchObserverExecutable(t, executable, binary, observerLog)
			for _, dir := range []string{home, bin, providerRoot} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			script := filepath.Join(root, "shared.py")
			if err := os.WriteFile(script, []byte(codexHostMoveServerFixture), 0600); err != nil {
				t.Fatal(err)
			}
			wrapper := "#!/bin/sh\nprintf '%s|%s|%s|%s\\n' \"$*\" \"$HOME\" \"$CODEX_HOME\" \"$PATH\" >> " + fmt.Sprintf("%q", filepath.Join(root, "provider-environment.log")) + "\ncase \"$1 $2\" in\n'app-server proxy' | 'app-server daemon') exec " + fmt.Sprintf("%q -u %q", python, script) + " \"$@\";;\nesac\nexec /bin/sleep 120\n"
			if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(wrapper), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", home)
			t.Setenv("PATH", bin+":"+ambientPath)
			t.Setenv("CODEX_HOME", providerRoot)
			t.Setenv("SHELL", "/bin/sh")
			t.Setenv("XDG_STATE_HOME", filepath.Dir(state))
			t.Setenv("XDG_CONFIG_HOME", filepath.Dir(config))
			control := filepath.Join(providerRoot, "app-server-control", "app-server-control.sock")
			server := exec.Command(python, "-u", script, "serve", control)
			var stderr bytes.Buffer
			server.Stderr = &stderr
			if err := server.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = server.Process.Kill()
				waitErr := server.Wait()
				protocolWaited = true
				t.Logf("owned protocol server pid=%d Wait returned: %v", server.Process.Pid, waitErr)
				if t.Failed() {
					t.Log(stderr.String())
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			waitCodexCreate(t, ctx, func() bool { _, err := os.Stat(control); return err == nil })
			socket, run := sdkCreateSocket(t)
			options := projmux.Options{StateDir: state, ConfigDir: config, HomeDir: home, DefaultShell: "/bin/sh", SocketPath: socket, ProjmuxExecutable: executable}
			client, err := projmux.NewClient(options)
			if err != nil {
				t.Fatal(err)
			}
			project, err := client.CreateProject(ctx, core.CreateProjectRequest{Root: root, Name: "sample"})
			if err != nil {
				t.Fatal(err)
			}
			window, err := client.CreateWindow(ctx, core.CreateWindowRequest{Project: "sample", Name: "native"})
			if err != nil {
				t.Fatal(err)
			}
			parent := seedSDKResumeAgent(t, state, window.Window.Metadata.UID, "codex", root, metadata.PhaseOffline)
			if _, err := client.WriteInstructions(ctx, "reviewer", []byte("Read carefully.")); err != nil {
				t.Fatal(err)
			}
			if _, err := client.WriteProfile(ctx, "native", []byte("provider = \"codex\"\ninstructions = \"reviewer\"\nmodel = \"stub-model\"\neffort = \"low\"\n[permissions]\nsandbox = \"read-only\"\napproval = \"on-request\"\n")); err != nil {
				t.Fatal(err)
			}
			// Capture was before the environment changes. The caller's new provider
			// root must not affect proxy, manager probe, TUI or observer recovery.
			if sdk {
				other := t.TempDir()
				trap := filepath.Join(other, "codex")
				trace := filepath.Join(root, "ambient-codex-calls")
				if err := os.WriteFile(trap, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+fmt.Sprintf("%q", trace)+"\nexit 91\n"), 0700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("HOME", other)
				t.Setenv("CODEX_HOME", other)
				t.Setenv("PATH", other+":"+ambientPath)
				t.Cleanup(func() {
					if raw, err := os.ReadFile(trace); err == nil {
						t.Errorf("ambient Codex invoked: %s", raw)
					}
				})
			}
			var ownedUID string
			births := map[string]metadata.ProcessIdentity{}
			t.Cleanup(func() {
				if ownedUID != "" && !cleanupRelaunchBinding(t, client, state, ownedUID, window.Window.Metadata.UID, socket) {
					return
				}
				if ownedUID != "" && !observeRelaunchObserverReceipts(t, observerLog, binary, state, births, true) {
					return
				}
				cleanupSDKNativePeers(t, state)
				retired = true
			})
			req := core.CreateAgentRequest{Project: "uid:" + project.Project.Metadata.UID, Window: "uid:" + window.Window.Metadata.UID, Provider: "codex", Name: "native-worker", Profile: "native", Creator: "uid:" + parent, Payload: []string{"hello-native"}}
			var result core.CreateAgentResult
			if sdk {
				result, err = client.CreateAgent(ctx, req)
				if err != nil {
					t.Fatal(err)
				}
				if result.Agent.Status.SessionRef == nil || result.Agent.Status.SessionRef.Codex == nil || result.Agent.Status.SessionRef.Codex.ThreadID != "process-thread" || result.PaneID == "" || result.Receipt.Profile == nil {
					t.Fatalf("missing committed native result: %+v", result)
				}
				// Returned public resources must not alias the persisted native binding.
				result.Agent.Status.SessionRef.Codex.ThreadID = "changed"
			} else {
				c := sdkAgentCLI(t, state, config, socket, executable, home)
				c.codexNative = newCodexNativeThreadController(state)
				// Align CLI's explicit observer tuple with SDK's same-input tuple.
				c.resumes.(*aiCommand).nativeObserverPaths = &mutationruntime.NativeObserverPaths{Paths: configpkg.Paths{StateDir: state, ConfigDir: config}, RegistryPath: storepkg.PathFor(state), Executable: executable}
				var out, stderr bytes.Buffer
				err = c.Run([]string{"agent", "--host", "tmux", "--project", req.Project, "--window", req.Window, "--provider", "codex", "--name", "native-worker", "--profile", "native", "--creator", req.Creator, "-o", "receipt", "--", "hello-native"}, &out, &stderr)
				if err != nil {
					t.Fatalf("CLI: %v %s", err, stderr.String())
				}
			}
			reg := projectRegistry(t, state)
			var created metadata.Agent
			for _, a := range reg.Agents {
				if a.Metadata.Name == "native-worker" {
					created = a
				}
			}
			ownedUID = created.Metadata.UID
			if created.Status.SessionRef == nil || created.Status.SessionRef.Codex.ThreadID != "process-thread" || created.Metadata.Annotations[metadata.AnnotationCreatorAgent] != parent || created.Status.Activation.State != metadata.ActivationAcknowledged {
				t.Fatalf("native state/creator mismatch: %+v", created)
			}
			if !observeRelaunchObserverReceipts(t, observerLog, binary, state, births, false) {
				t.Fatal("initial observer birth capture uncertain")
			}
			confirmed := maps.Clone(created.Metadata.Annotations)
			if confirmed[mutationruntime.CodexManagedBaseDigest] == "" || confirmed[mutationruntime.CodexManagedBaseStatus] != "base-delivered" {
				t.Fatalf("initial base not confirmed: %v", confirmed)
			}
			var paneID string
			for _, p := range reg.Panes {
				if p.Metadata.UID == created.Status.PaneRef {
					paneID = p.Status.Activation.RuntimeID
				}
			}
			waitCodexCreate(t, ctx, func() bool {
				return run("show-options", "-pqv", "-t", paneID, aiPaneCodexAuthorityOption) == codexAuthorityControlPlane
			})
			rows, err := sessionhistory.List(state, created)
			if err != nil || len(rows.Sessions) != 1 {
				t.Fatalf("history: %+v %v", rows, err)
			}

			envlog, err := os.ReadFile(filepath.Join(root, "provider-environment.log"))
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("provider environment ledger: %s", envlog)
			for line := range strings.SplitSeq(strings.TrimSpace(string(envlog)), "\n") {
				fields := strings.SplitN(line, "|", 4)
				if len(fields) != 4 || fields[1] != home || fields[2] != providerRoot || !strings.HasPrefix(fields[3], bin+":") {
					t.Fatalf("provider child left frozen environment: %s", line)
				}
			}
			wire, err := os.ReadFile(filepath.Join(home, "shared-wire.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			start, turn := 0, 0
			for line := range bytes.SplitSeq(wire, []byte("\n")) {
				var frame struct {
					Method string         `json:"method"`
					Params map[string]any `json:"params"`
				}
				if json.Unmarshal(line, &frame) != nil {
					continue
				}
				switch frame.Method {
				case "thread/start":
					start++
					if !strings.Contains(fmt.Sprint(frame.Params["baseInstructions"]), "Read carefully.") || !strings.Contains(fmt.Sprint(frame.Params["baseInstructions"]), created.Metadata.UID) || frame.Params["model"] != "stub-model" || frame.Params["approvalPolicy"] != "on-request" || frame.Params["sandbox"] != "read-only" {
						t.Fatalf("native payload/profile: %+v", frame.Params)
					}
				case "turn/start":
					turn++
					if !strings.Contains(fmt.Sprint(frame.Params), "hello-native") || frame.Params["model"] != "stub-model" {
						t.Fatalf("initial turn: %+v", frame.Params)
					}
				}
			}
			if start != 1 || turn != 1 {
				t.Fatalf("thread/turn cardinality %d/%d", start, turn)
			}
			// A legacy seeded ref still refuses before native preparation.
			_, err = client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:" + parent})
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || refusal.Code != projmux.CodeResumeNativeCodexUnavailable {
				t.Fatalf("resume guard changed: %v", err)
			}
			updatedProfile, err := client.WriteProfile(ctx, "native", []byte("provider = \"codex\"\ninstructions = \"reviewer\"\nmodel = \"stub-model\"\neffort = \"low\"\n[permissions]\nsandbox = \"workspace-write\"\napproval = \"never\"\n"))
			if err != nil {
				t.Fatal(err)
			}
			revisedInstructions := "Revised managed instructions B."
			if _, err = client.WriteInstructions(ctx, "reviewer", []byte(revisedInstructions)); err != nil {
				t.Fatal(err)
			}

			resumeCall := func() (string, error) {
				if sdk {
					out, err := client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:" + created.Metadata.UID, Model: "resumed-model", Effort: "high"})
					return strings.Join(out.Notices, "\n"), err
				}
				c := sdkResumeCLI(t, state, config, socket, executable, home)
				c.rebind.create.codexNative = newCodexNativeThreadController(state)
				c.rebind.create.resumes.(*aiCommand).nativeObserverPaths = &mutationruntime.NativeObserverPaths{Paths: configpkg.Paths{StateDir: state, ConfigDir: config}, RegistryPath: storepkg.PathFor(state), Executable: executable}
				var output, stderr bytes.Buffer
				err := c.runResume([]string{"uid:" + created.Metadata.UID, "--model", "resumed-model", "--effort", "high"}, &output, &stderr)
				return stderr.String(), err
			}

			// Cold resume keeps the thread and Agent, with a new Pane/generation.
			// Both Offline and Failed traverse the same CLI/SDK native execution seam.
			for _, phase := range []metadata.AgentPhase{metadata.PhaseOffline, metadata.PhaseFailed} {
				beforeReg := projectRegistry(t, state)
				beforeAgent, _ := beforeReg.Agent(created.Metadata.UID)
				beforePane, _ := beforeReg.Pane(beforeAgent.Status.PaneRef)
				_, err = client.Delete(ctx, core.DeleteRequest{Kind: core.KindPane, Ref: "uid:" + beforePane.Metadata.UID, Confirm: true})
				if err != nil {
					t.Fatal(err)
				}
				if phase == metadata.PhaseFailed {
					_, err = storepkg.NewStore(storepkg.PathFor(state)).Update(func(reg *metadata.Registry) error {
						_, err := storepkg.DefaultMutator().TransitionAgent(reg, created.Metadata.UID, phase, "fixture failure")
						return err
					})
					if err != nil {
						t.Fatal(err)
					}
				}
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				snapshot := projectRegistryBytes(t, state)
				if _, err = client.ResumeAgent(cancelled, core.ResumeAgentRequest{Ref: "uid:" + created.Metadata.UID}); !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				if projectRegistryBytes(t, state) != snapshot {
					t.Fatal("cancelled resume mutated Registry")
				}
				if phase == metadata.PhaseOffline {
					profilePath := filepath.Join(config, "profiles", "native.toml")
					profileBytes, err := os.ReadFile(profilePath)
					if err != nil {
						t.Fatal(err)
					}
					for _, bad := range []string{"", "unknown_key = true"} {
						if bad == "" {
							err = os.Remove(profilePath)
						} else {
							err = os.WriteFile(profilePath, []byte(bad), 0600)
						}
						if err != nil {
							t.Fatal(err)
						}
						beforeWire, _ := os.ReadFile(filepath.Join(home, "shared-wire.jsonl"))
						_, err = resumeCall()
						if err == nil || !strings.Contains(err.Error(), "profile-resume-unavailable") {
							t.Fatalf("missing/invalid profile was resumed: %v", err)
						}
						if sdk {
							var refusal *projmux.Refusal
							if !errors.As(err, &refusal) || refusal.Code != projmux.CodeProfileResumeUnavailable {
								t.Fatal(err)
							}
						}
						afterWire, _ := os.ReadFile(filepath.Join(home, "shared-wire.jsonl"))
						if bytes.Count(afterWire, []byte(`"method": "thread/resume"`)) != bytes.Count(beforeWire, []byte(`"method": "thread/resume"`)) || projectRegistryBytes(t, state) != snapshot {
							t.Fatal("profile refusal mutated provider/Registry")
						}
					}
					if err = os.WriteFile(profilePath, profileBytes, 0600); err != nil {
						t.Fatal(err)
					}
					failPath := filepath.Join(home, "fail-shared-init")
					if err = os.WriteFile(failPath, []byte("fail once"), 0600); err != nil {
						t.Fatal(err)
					}
					panesBefore := run("list-panes", "-a", "-F", "#{pane_id}")
					beforeWire, _ := os.ReadFile(filepath.Join(home, "shared-wire.jsonl"))
					_, err = resumeCall()
					if err == nil {
						t.Fatal("native RPC refusal succeeded")
					}
					afterWire, _ := os.ReadFile(filepath.Join(home, "shared-wire.jsonl"))
					if bytes.Count(afterWire, []byte(`"method": "thread/resume"`))-bytes.Count(beforeWire, []byte(`"method": "thread/resume"`)) != 1 || projectRegistryBytes(t, state) != snapshot || run("list-panes", "-a", "-F", "#{pane_id}") != panesBefore {
						t.Fatal("native refusal retried or rollback lost Registry/runtime")
					}
					if err = os.Remove(failPath); err != nil {
						t.Fatal(err)
					}
				}

				var notices string
				if sdk {
					resumed, err := client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: "uid:" + created.Metadata.UID, Model: "resumed-model", Effort: "high"})
					if err != nil {
						t.Fatal(err)
					}
					if resumed.Agent.Metadata.UID != created.Metadata.UID || resumed.Agent.Status.SessionRef.Codex.ThreadID != "process-thread" || resumed.Receipt.Effects.Identity != core.IdentityReused {
						t.Fatalf("resume receipt: %+v", resumed)
					}
					notices = strings.Join(resumed.Notices, "\n")
				} else {
					c := sdkResumeCLI(t, state, config, socket, executable, home)
					c.rebind.create.codexNative = newCodexNativeThreadController(state)
					c.rebind.create.resumes.(*aiCommand).nativeObserverPaths = &mutationruntime.NativeObserverPaths{Paths: configpkg.Paths{StateDir: state, ConfigDir: config}, RegistryPath: storepkg.PathFor(state), Executable: executable}
					var output, stderr bytes.Buffer
					err = c.runResume([]string{"uid:" + created.Metadata.UID, "--model", "resumed-model", "--effort", "high"}, &output, &stderr)
					if err != nil {
						t.Fatalf("CLI native resume: %v %s", err, stderr.String())
					}
					if output.String() != "agent/native-worker resumed\n" {
						t.Fatal(output.String())
					}
					notices = stderr.String()
				}
				if !strings.Contains(notices, "codex-managed-base-not-refreshed:") || !strings.Contains(notices, "unconfirmed") {
					t.Fatal("shared managed base was not disclosed as unconfirmed", notices)
				}
				if !observeRelaunchObserverReceipts(t, observerLog, binary, state, births, false) {
					t.Fatal("resumed observer birth capture uncertain")
				}
				waitSDKResumeBirth(t, state, created.Metadata.UID)
				afterReg := projectRegistry(t, state)
				after, _ := afterReg.Agent(created.Metadata.UID)
				pane, _ := afterReg.Pane(after.Status.PaneRef)
				for _, key := range []string{mutationruntime.CodexManagedBaseDigest, mutationruntime.CodexManagedBaseMode, metadata.AnnotationAgentPersona, metadata.AnnotationAgentPersonaDigest, metadata.AnnotationAgentInstructionsSource, metadata.AnnotationAgentGuidanceDigest, metadata.AnnotationAgentProjectGuidanceDigest, metadata.AnnotationAgentProjectLinkRulesDigest} {
					if after.Metadata.Annotations[key] != confirmed[key] {
						t.Fatalf("shared resume promoted unconfirmed %s: %v", key, after.Metadata.Annotations)
					}
				}
				if status := after.Metadata.Annotations[mutationruntime.CodexManagedBaseStatus]; status != "base-unconfirmed" && status != "not-refreshed-loaded-thread" {
					t.Fatalf("missing unconfirmed managed status: %s", status)
				}
				if after.Metadata.Annotations[metadata.AnnotationAgentProfileDigest] != updatedProfile.Digest {
					t.Fatal("resume lost current profile digest")
				}
				if pane.Metadata.UID == beforePane.Metadata.UID || pane.Status.Activation.Generation == beforePane.Status.Activation.Generation || after.Status.SessionRef.Codex.ThreadID != "process-thread" || after.Metadata.Name != created.Metadata.Name || pane.Metadata.Name != beforePane.Metadata.Name {
					t.Fatalf("resume identity/names changed: %+v %+v", after, pane)
				}
				waitCodexCreate(t, ctx, func() bool {
					return run("show-options", "-pqv", "-t", pane.Status.Activation.RuntimeID, aiPaneCodexAuthorityOption) == codexAuthorityControlPlane
				})
			}
			wire, err = os.ReadFile(filepath.Join(home, "shared-wire.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			starts, turns, resumes, managedResumes, bootstrapResumes, settingsApplied := 0, 0, 0, 0, 0, false
			for line := range bytes.SplitSeq(wire, []byte("\n")) {
				var frame struct {
					Method string         `json:"method"`
					Params map[string]any `json:"params"`
				}
				if json.Unmarshal(line, &frame) != nil {
					continue
				}
				switch frame.Method {
				case "thread/start":
					starts++
				case "turn/start":
					turns++
				case "thread/settings/update":
					if frame.Params["model"] == "resumed-model" && frame.Params["effort"] == "high" && frame.Params["approvalPolicy"] == "never" {
						settingsApplied = true
					}
				case "thread/resume":
					resumes++
					if _, present := frame.Params["developerInstructions"]; present {
						t.Fatal("resume sent permanent developer instructions")
					}
					_, hasSandbox := frame.Params["sandbox"]
					_, hasApproval := frame.Params["approvalPolicy"]
					if hasSandbox || hasApproval {
						if frame.Params["sandbox"] != "workspace-write" || frame.Params["approvalPolicy"] != "never" {
							t.Fatalf("unexpected main resume policy tuple: %+v", frame.Params)
						}
						managedResumes++
						base, ok := frame.Params["baseInstructions"].(string)
						if !ok || !strings.Contains(base, revisedInstructions) || strings.Contains(base, "Read carefully.") {
							t.Fatalf("main resume did not replace base A with B: %+v", frame.Params)
						}
					} else {
						bootstrapResumes++
						if _, present := frame.Params["baseInstructions"]; present {
							t.Fatalf("ordinary bootstrap resume changed the managed base: %+v", frame.Params)
						}
					}
					if frame.Params["threadId"] != "process-thread" {
						t.Fatalf("different resumed thread: %+v", frame)
					}
				}
			}
			if starts != 1 || turns != 1 || resumes < 2 {
				t.Fatalf("resume created another conversation/turn: %d/%d/%d", starts, turns, resumes)
			}
			if managedResumes != 3 || bootstrapResumes == 0 {
				t.Fatalf("managed/bootstrap resume coverage missing: %d/%d", managedResumes, bootstrapResumes)
			}
			if !settingsApplied {
				t.Fatal("resume settings update missing from wire")
			}
			envlog, err = os.ReadFile(filepath.Join(root, "provider-environment.log"))
			if err != nil {
				t.Fatal(err)
			}
			for line := range strings.SplitSeq(strings.TrimSpace(string(envlog)), "\n") {
				fields := strings.SplitN(line, "|", 4)
				if len(fields) != 4 || fields[1] != home || fields[2] != providerRoot || !strings.HasPrefix(fields[3], bin+":") {
					t.Fatalf("resume child left frozen environment: %s", line)
				}
			}

		})
	}
}

// Authenticate each owned peer through a private fixture socket, then recheck
// socket and process birth before stopping it. Retire readers before removing
// fake providers, so recovery cannot seek an executable beyond the fixture.
// A process that owns no socket is stopped last by the exact state argv.
func cleanupSDKNativePeers(t *testing.T, state string) {
	t.Helper()
	defer stopFixtureProcesses(t, "", state)
	for _, dir := range []string{"agent-control", "broker"} {
		sockets, _ := filepath.Glob(filepath.Join(state, dir, "*.sock"))
		for _, address := range sockets {
			socketIdentity, err := localipc.InspectOwnedSocket(address)
			if err != nil {
				continue
			}
			conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: address, Net: "unix"})
			if err != nil {
				continue
			}
			process, _, err := localipc.PeerProcess(conn)
			_ = conn.Close()
			if err != nil || process.OwnerUID != uint32(os.Getuid()) {
				continue
			}
			current, _, err := localipc.Process(process.PID)
			observed, socketErr := localipc.InspectOwnedSocket(address)
			if err == nil && current == process && socketErr == nil && observed == socketIdentity {
				if err := syscall.Kill(process.PID, syscall.SIGTERM); err == nil {
					waitCodexFixturePeerExit(t, process)
				}
			}
		}
	}
}

// fixtureSleeper is a child-less python3 sleeper. Its one Wait runs in a
// goroutine that stores the result in err and then closes done, so every
// observer, the test body and the cleanup alike, sees the same exit.
type fixtureSleeper struct {
	identity metadata.ProcessIdentity
	done     chan struct{}
	err      error
}

// startFixtureSleeper starts it in its own session with the given environment
// additions and argv tail; PMX_TEST_PROCESS_ROOT is inherited from nowhere. If
// the test ends first, the exact pid and birth that were recorded are killed
// and collected.
func startFixtureSleeper(t *testing.T, env []string, argv ...string) *fixtureSleeper {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatalf("python3 required for the sleeper: %v", err)
	}
	cmd := exec.Command(python, append([]string{"-c", "import time; time.sleep(300)"}, argv...)...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PMX_TEST_PROCESS_ROOT=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	identity, _, err := localipc.Process(cmd.Process.Pid)
	if err != nil || identity.OwnerUID != uint32(os.Getuid()) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("sleeper identity: %v", err)
	}
	sleeper := &fixtureSleeper{identity: identity, done: make(chan struct{})}
	go func() {
		sleeper.err = cmd.Wait()
		close(sleeper.done)
	}()
	t.Cleanup(func() {
		if current, _, err := localipc.Process(identity.PID); err == nil && current == identity {
			_ = syscall.Kill(identity.PID, syscall.SIGKILL)
		}
		select {
		case <-sleeper.done:
		case <-time.After(3 * time.Second):
			t.Errorf("sleeper pid=%d birth=%v is still running after SIGKILL", identity.PID, identity)
		}
	})
	return sleeper
}

// stoppedWithin reports whether the sleeper's Wait returned within d.
func (s *fixtureSleeper) stoppedWithin(d time.Duration) bool {
	select {
	case <-s.done:
		return true
	case <-time.After(d):
		return false
	}
}

// TestSDKNativeCleanupReapsSocketlessArgvOnlyProcess pins the SDK fixture's
// process reap. A same-uid process that names the fixture state directory in
// its argv, carries no PMX_TEST_PROCESS_ROOT and owns no socket is stopped by
// SIGTERM when cleanupSDKNativePeers runs; a socket-only cleanup left it
// running. A foreign process carries an explicit empty PMX_TEST_PROCESS_ROOT
// and an empty argv element. An empty root alone and an empty state directory
// alone must not select it, and it survives the SDK cleanup too. Without /proc
// nothing may be stopped, so the same decoy must survive.
func TestSDKNativeCleanupReapsSocketlessArgvOnlyProcess(t *testing.T) {
	state := t.TempDir()
	_, procErr := os.Stat("/proc/self/environ")
	decoy := startFixtureSleeper(t, nil, state)
	foreign := startFixtureSleeper(t, []string{"PMX_TEST_PROCESS_ROOT="}, "", filepath.Join(state, "other"))

	stopFixtureProcesses(t, "", "")
	stopFixtureProcesses(t, "", filepath.Join(state, "absent"))
	stopFixtureProcesses(t, filepath.Join(state, "absent-root"), "")
	for name, sleeper := range map[string]*fixtureSleeper{"decoy": decoy, "foreign": foreign} {
		if sleeper.stoppedWithin(200 * time.Millisecond) {
			t.Fatalf("%s was stopped by a selector that names neither of them: %v", name, sleeper.err)
		}
	}

	cleanupSDKNativePeers(t, state)

	if foreign.stoppedWithin(200 * time.Millisecond) {
		t.Fatalf("foreign process pid=%d was stopped by the SDK cleanup: %v", foreign.identity.PID, foreign.err)
	}
	if procErr != nil {
		if decoy.stoppedWithin(200 * time.Millisecond) {
			t.Fatalf("decoy pid=%d was stopped without /proc: %v", decoy.identity.PID, decoy.err)
		}
		return
	}
	if !decoy.stoppedWithin(3 * time.Second) {
		t.Fatalf("socketless argv-only decoy survived the SDK cleanup: pid=%d birth=%v", decoy.identity.PID, decoy.identity)
	}
	var exit *exec.ExitError
	if !errors.As(decoy.err, &exit) {
		t.Fatalf("socketless argv-only decoy pid=%d ended without a signal: %v", decoy.identity.PID, decoy.err)
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM {
		t.Fatalf("socketless argv-only decoy pid=%d was not stopped by SIGTERM: %v", decoy.identity.PID, decoy.err)
	}
}
