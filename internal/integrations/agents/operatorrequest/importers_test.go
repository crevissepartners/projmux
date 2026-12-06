package operatorrequest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only the queue, the SDK and the CLI's request path import the request store,
// so the question and approval commands cannot reach a request's state.
func TestOnlyTheRequestPathImportsTheRequestStore(t *testing.T) {
	t.Parallel()
	const importPath = `"github.com/crevissepartners/projmux/internal/integrations/agents/operatorrequest"`
	allowed := map[string]bool{
		"internal/app/agent.go":                         true,
		"internal/app/agent_message_operator.go":        true,
		"internal/services/operatorrequests/service.go": true,
		"pkg/projmux/operator_requests.go":              true,
	}
	root := filepath.Join("..", "..", "..", "..")
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "node_modules", ".wt":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path) // #nosec G304 -- repository source under the test's checkout.
		if err != nil || !strings.Contains(string(data), importPath) {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		seen[rel] = true
		if !allowed[rel] {
			t.Errorf("%s imports the operator request store; only the request path may", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != len(allowed) {
		t.Fatalf("importers = %v, want exactly %d request-path files", seen, len(allowed))
	}
}
