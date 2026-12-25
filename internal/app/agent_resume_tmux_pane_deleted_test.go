package app

import (
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// A tmux Agent whose Pane was deleted resumes in tmux even when the saved
// default Agent host is process: a resume never reads that default.
func TestAgentResumeAfterTmuxPaneDeletionStaysInTmuxUnderAProcessDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/config")
	t.Setenv("XDG_STATE_HOME", home+"/state")
	paths := config.DefaultPaths(home+"/config", home+"/state")
	if err := config.SaveAgentDefaultHostFile(paths.AgentDefaultHostFile(), config.AgentHostProcess); err != nil {
		t.Fatal(err)
	}
	store := newFakeResourceStore(t)
	setFixtureSessionRef(t, store, "agt-beta-codex", resumeFixtureRef(resourceFixtureClock))
	old := releaseResumeFixturePane(t, store, "reviewer")
	if err := store.mutator().DeletePane(&store.registry, old.Metadata.UID); err != nil {
		t.Fatal(err)
	}
	pane, _, launcher := runPaneNameResume(t, store, newFakeTmux())
	if pane.Spec.Runtime.EffectiveKind() != coremetadata.RuntimeTmux || len(launcher.bound) != 1 || launcher.bound[0].paneID == "" {
		t.Fatalf("resumed pane = %+v, bindings = %+v", pane.Spec.Runtime, launcher.bound)
	}
}
