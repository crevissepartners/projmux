package app

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	intpickercompat "github.com/crevissepartners/projmux/internal/ui/pickercompat"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestAgentIdleSleepSettingsSameFileAndCancel(t *testing.T) {
	client, cli, paths := settingsClient(t, t.TempDir())
	c := &settingsCommand{ai: testAICommand(t.TempDir()), homeDir: cli.homeDir, lookupEnv: cli.lookupEnv}
	if !hasEntryValue(c.aiRootEntries(), settingsAIIdleSleep) || c.currentAgentIdleSleep() != "30m" {
		t.Fatal("default row missing")
	}
	before := settingsFiles(t, paths)
	c.runner, c.nativePicker = scriptedPicker(t, []pickerStep{{reply: intpickercompat.Result{Key: "esc", Value: settingsActionPrefixAgentIdleSleep + "off"}}})
	if err := c.runAIAgentIdleSleepSection(&bytes.Buffer{}, &bytes.Buffer{}); !errors.Is(err, errSettingsClosed) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, settingsFiles(t, paths)) {
		t.Fatal("cancel wrote")
	}
	c.runner, c.nativePicker = scriptedPicker(t, []pickerStep{{reply: intpickercompat.Result{Key: "enter", Value: settingsActionPrefixAgentIdleSleep + "off"}}, {reply: intpickercompat.Result{Key: "enter", Value: settingsBackValue}}})
	if err := c.runAIAgentIdleSleepSection(&bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	v, err := client.GetConfig(context.Background(), core.ConfigAgentIdleSleep)
	if err != nil || v.SleepAfter != "off" || c.currentAgentIdleSleep() != "off" {
		t.Fatalf("TUI/SDK: %+v %v", v, err)
	}
	var out, stderr bytes.Buffer
	if err := cli.runAgentIdleSleep(nil, &out, &stderr); err != nil || out.String() != "after off\n" {
		t.Fatalf("CLI: %q %v", out.String(), err)
	}
	out.Reset()
	if err := cli.runAgentIdleSleep([]string{"--after", "90m"}, &out, &stderr); err != nil || out.String() != "after 1h30m\n" {
		t.Fatalf("CLI save: %q %v", out.String(), err)
	}
	files := settingsFiles(t, paths)
	if len(files) != 1 || files[config.AgentIdleSleepFileName] != "1h30m\n" {
		t.Fatalf("other settings changed: %+v", files)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	off := "off"
	if _, err = client.SetConfig(ctx, core.ConfigUpdate{Key: core.ConfigAgentIdleSleep, SleepAfter: &off}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(files, settingsFiles(t, paths)) {
		t.Fatal("canceled SDK wrote")
	}
	v, err = client.SetConfig(context.Background(), core.ConfigUpdate{Key: core.ConfigAgentIdleSleep})
	if err != nil || v.SleepAfter != "1h30m" {
		t.Fatal("nil lost value", err)
	}
}

func TestAgentIdleSleepRefusesBeforeWrite(t *testing.T) {
	client, cli, paths := settingsClient(t, t.TempDir())
	for _, args := range [][]string{{"--after"}, {"--after="}, {"--after", "30"}, {"--after", "59s"}, {"--after", "-1h"}, {"30m"}, {"--unknown"}, {"--after", "30m", "extra"}} {
		var out, stderr bytes.Buffer
		if err := cli.runAgentIdleSleep(args, &out, &stderr); err == nil || !IsUsageError(err) || out.Len() != 0 {
			t.Fatalf("%v: %v stdout %q", args, err, out.String())
		}
		if len(settingsFiles(t, paths)) != 0 {
			t.Fatalf("%v wrote", args)
		}
	}
	bad := "59s"
	_, err := client.SetConfig(context.Background(), core.ConfigUpdate{Key: core.ConfigAgentIdleSleep, SleepAfter: &bad})
	var refusal *projmux.Refusal
	if !errors.As(err, &refusal) || refusal.Field != "ConfigUpdate.SleepAfter" || refusal.CLIInput != "config agent-idle-sleep --after" {
		t.Fatalf("SDK refusal: %+v %v", refusal, err)
	}
	var out, stderr bytes.Buffer
	cliErr := cli.runAgentIdleSleep([]string{"--after", bad}, &out, &stderr)
	if cliErr == nil || refusal.CLIInput+refusal.Reason != cliErr.Error() {
		t.Fatalf("SDK %q != CLI %v", refusal.CLIInput+refusal.Reason, cliErr)
	}
	if len(settingsFiles(t, paths)) != 0 {
		t.Fatal("refused input wrote")
	}
}
