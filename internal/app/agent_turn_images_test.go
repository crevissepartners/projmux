package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
)

func TestTurnImageArguments(t *testing.T) {
	if _, _, err := splitAgentTurnText([]string{"start", "ref", "--image", "test"}); err == nil || !strings.Contains(err.Error(), "--image") {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"start", "ref", "--image", "--", "text"},
		{"steer", "ref", "--image", "", "--", "text"},
		{"deliver", "ref", "--image", "path", "--", " "},
		{"deliver", "ref", "--image", "path", "--", "one", "two"},
		{"deliver", "ref", "--other", "path", "--", "text"},
	} {
		if _, _, err := splitAgentTurnText(args); err == nil {
			t.Fatal(args)
		}
	}
	args := []string{"start", "ref"}
	for range antigravity.MaxImages + 1 {
		args = append(args, "--image", "file")
	}
	if _, _, err := splitAgentTurnText(append(args, "--", "text")); err == nil {
		t.Fatal("count limit")
	}
}

func TestTurnImageFiles(t *testing.T) {
	root := t.TempDir()
	fifo := filepath.Join(root, "fifo")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readTurnImages(aiModeAntigravity, []string{fifo}); err == nil {
		t.Fatal("read fifo")
	}
	path := filepath.Join(root, "test")
	if err := os.WriteFile(path, []byte("GIF89a"), 0600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(root, "bad")
	if err := os.WriteFile(bad, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readTurnImages(aiModeAntigravity, []string{path, bad}); err == nil || !strings.Contains(err.Error(), "--image 2:") {
		t.Fatal(err)
	}
	if _, err := readTurnImages(aiModeClaude, []string{path}); err == nil {
		t.Fatal("accepted Claude image")
	}
	if _, err := readTurnImage(path, 5); !errors.Is(err, antigravity.ErrImageLimit) {
		t.Fatal(err)
	}
	if data, err := readTurnImage(path, 6); err != nil || string(data) != "GIF89a" {
		t.Fatal(data, err)
	}
}
