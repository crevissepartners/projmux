package app

import (
	"strings"
	"testing"
)

func TestCLINamedCreateRefusalsPreserveProjectAndWindowCounts(t *testing.T) {
	for _, tc := range []struct {
		name, kind, rejected, want string
	}{
		{"project name conflict", "project", "beta", `project name "beta" is already used`},
		{"reserved project name", "project", "..", `name ".." is reserved`},
		{"reserved window name", "window", "..", `name ".." is reserved`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeResourceStore(t)
			beta, ok := store.registry.Project("prj-beta")
			if !ok {
				t.Fatal("missing Project fixture")
			}
			beta.Spec.Root = t.TempDir()
			root := t.TempDir()
			store.dirs[beta.Spec.Root], store.dirs[root] = true, true
			create, _ := newTestResourceCreateCommand(t, store, newFakeTmux())
			target := []string{"--root", root}
			if tc.kind == "window" {
				target = []string{"--project", "uid:prj-beta"}
			}
			run := func(name string) (string, string, error) {
				args := append([]string{tc.kind}, target...)
				return runRoute(t, create, append(args, "--name", name, "-o", "json")...)
			}
			counts := func() [2]int {
				return [2]int{len(store.registry.Projects), len(store.registry.Windows)}
			}
			before := counts()
			out, _, err := run(tc.rejected)
			if out != "" || !IsUsageError(err) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("rejected create: stdout=%q err=%v, want usage refusal %q", out, err, tc.want)
			}
			if after := counts(); after != before {
				t.Fatalf("Project/Window counts = %v after refusal, want %v", after, before)
			}

			// On the same route and store, changing only the requested name
			// must actually register the requested kind. A new Project also
			// registers its initial Window.
			out, stderr, err := run("created-fixture")
			if err != nil {
				t.Fatalf("fresh name: stdout=%q stderr=%q err=%v", out, stderr, err)
			}
			want := before
			if tc.kind == "project" {
				want[0]++
			}
			want[1]++
			if after := counts(); after != want {
				t.Fatalf("Project/Window counts = %v after successful create, want %v", after, want)
			}
		})
	}
}
