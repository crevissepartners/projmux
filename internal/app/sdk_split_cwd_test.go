package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// splitCWDHomes points HOME, XDG_CONFIG_HOME and XDG_STATE_HOME at one empty
// temporary root and returns it.
func splitCWDHomes(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	return root
}

// writeSplitCWDConfig writes raw at path; an empty raw leaves no file.
func writeSplitCWDConfig(t *testing.T, path, raw string) {
	t.Helper()
	if raw == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

const (
	splitCWDPaneTOML    = "[ai]\nsplit_cwd_from = \"pane\"\n"
	splitCWDProjectTOML = "[ai]\nsplit_cwd_from = \"project\"\n"
	splitCWDUnknownTOML = "[ai]\nsplit_cwd_from = \"elsewhere\"\n"
	splitCWDBrokenTOML  = "[ai\n"
)

func TestSDKSplitCWDSourceEqualsCLI(t *testing.T) {
	for _, test := range []struct {
		name, from, project, global string
		noRoot                      bool
		source, origin              string
	}{
		{name: "flag", from: "pane", project: splitCWDProjectTOML, source: "pane", origin: "flag"},
		{name: "flag spaced", from: " project ", global: splitCWDPaneTOML, source: "project", origin: "flag"},
		{name: "flag unknown", from: "elsewhere", project: splitCWDPaneTOML, source: "pane", origin: "project"},
		{name: "project", project: splitCWDPaneTOML, global: splitCWDProjectTOML, source: "pane", origin: "project"},
		{name: "project unknown", project: splitCWDUnknownTOML, global: splitCWDPaneTOML, source: "pane", origin: "global"},
		{name: "project broken", project: splitCWDBrokenTOML, global: splitCWDPaneTOML, source: "pane", origin: "global"},
		{name: "no root", noRoot: true, project: splitCWDProjectTOML, global: splitCWDPaneTOML, source: "pane", origin: "global"},
		{name: "global broken", global: splitCWDBrokenTOML, source: "project", origin: "default"},
		{name: "default", source: "project", origin: "default"},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := splitCWDHomes(t)
			root := filepath.Join(home, "repo")
			writeSplitCWDConfig(t, filepath.Join(root, ".projmux", "config.toml"), test.project)
			writeSplitCWDConfig(t, filepath.Join(home, "config", "projmux", "config.toml"), test.global)
			if test.noRoot {
				root = ""
			}
			client, err := projmux.NewClient(projmux.Options{})
			if err != nil {
				t.Fatal(err)
			}
			cliResult := resolveUISplitCWDSource(test.from, root, os.UserHomeDir, os.Getenv)
			if string(cliResult.Source) != test.source || string(cliResult.Origin) != test.origin {
				t.Fatalf("command control: %+v", cliResult)
			}
			got, err := client.ResolveSplitCWDSource(context.Background(), core.SplitCWDSourceRequest{From: test.from, ProjectRoot: root})
			if err != nil || string(got.Source) != string(cliResult.Source) || string(got.Origin) != string(cliResult.Origin) {
				t.Fatalf("SDK %+v err=%v, CLI %+v", got, err, cliResult)
			}
		})
	}

	t.Run("relative root", func(t *testing.T) {
		splitCWDHomes(t)
		client, err := projmux.NewClient(projmux.Options{})
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.ResolveSplitCWDSource(context.Background(), core.SplitCWDSourceRequest{ProjectRoot: "repo"})
		var refusal *projmux.Refusal
		if !errors.As(err, &refusal) || refusal.Code != projmux.CodeRuntimeRequestInvalid {
			t.Fatalf("relative root: %v", err)
		}
	})
}

func TestSDKSplitCWDSourceUsesCapturedConfigHome(t *testing.T) {
	home := splitCWDHomes(t)
	writeSplitCWDConfig(t, filepath.Join(home, "config", "projmux", "config.toml"), splitCWDPaneTOML)
	captured, err := projmux.NewClient(projmux.Options{})
	if err != nil {
		t.Fatal(err)
	}
	explicitDir := filepath.Join(home, "explicit")
	writeSplitCWDConfig(t, filepath.Join(explicitDir, "config.toml"), splitCWDProjectTOML)
	explicit, err := projmux.NewClient(projmux.Options{ConfigDir: explicitDir})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "later"))

	for name, test := range map[string]struct {
		client *projmux.Client
		want   core.SplitCWDResolution
	}{
		"captured": {captured, core.SplitCWDResolution{Source: core.SplitCWDSourcePane, Origin: core.SplitCWDOriginGlobal}},
		"explicit": {explicit, core.SplitCWDResolution{Source: core.SplitCWDSourceProject, Origin: core.SplitCWDOriginGlobal}},
	} {
		got, err := test.client.ResolveSplitCWDSource(context.Background(), core.SplitCWDSourceRequest{})
		if err != nil || got != test.want {
			t.Errorf("%s: %+v err=%v want %+v", name, got, err, test.want)
		}
	}
}
