package app

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"syscall"

	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
)

// Consume the first delimiter only. Flag-shaped text remains provider input.
func splitAgentTurnText(args []string) ([]string, string, error) {
	sep := slices.Index(args, "--")
	if sep < 2 || len(args) != sep+2 || strings.TrimSpace(args[1]) == "" || strings.TrimSpace(args[sep+1]) == "" {
		if slices.Contains(args, "--image") {
			return nil, "", usageError("expected <agent-ref> [--image <path>]... -- <text>; quote text as one argument")
		}
		if len(args) > 0 && args[0] == "deliver" {
			return nil, "", usageError("agent turn deliver requires <agent-ref> -- <text>; quote text as one argument")
		}
		return nil, "", usageError("agent turn start|steer requires <agent-ref> -- <text>; quote text as one argument")
	}
	var paths []string
	for i := 2; i < sep; i += 2 {
		if args[i] != "--image" || i+1 >= sep || args[i+1] == "" {
			return nil, "", usageError("expected --image <path> before -- <text>")
		}
		if len(paths) >= antigravity.MaxImages {
			return nil, "", usageError(antigravity.ErrImageLimit.Error())
		}
		paths = append(paths, args[i+1])
	}
	return paths, args[sep+1], nil
}

func readTurnImages(provider string, paths []string) ([][]byte, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	if provider != aiModeAntigravity {
		return nil, usageError("--image requires an Antigravity process Agent")
	}
	remaining := antigravity.MaxTotalImageBytes
	images := make([][]byte, 0, len(paths))
	for i, path := range paths {
		data, err := readTurnImage(path, int64(min(remaining, antigravity.MaxImageBytes)))
		if err != nil {
			return nil, fmt.Errorf("--image %d: %w", i+1, err)
		}
		if err := antigravity.ValidateImages([][]byte{data}); err != nil {
			return nil, usageError(fmt.Sprintf("--image %d: %v", i+1, err))
		}
		remaining -= len(data)
		images = append(images, data)
	}
	return images, nil
}

func readTurnImage(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file")
	}
	// Nonblocking open avoids hanging on a FIFO. Check the opened descriptor,
	// not just the path, and bound the read even if the file grows.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) // #nosec G304 -- explicit local --image argument, read only.
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || !os.SameFile(info, st) {
		return nil, fmt.Errorf("expected a regular file")
	}
	if st.Size() > limit {
		return nil, antigravity.ErrImageLimit
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, antigravity.ErrImageLimit
	}
	if int64(len(data)) != st.Size() {
		return nil, fmt.Errorf("image size changed during read")
	}
	return data, nil
}
