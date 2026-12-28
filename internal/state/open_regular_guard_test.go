package state

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// userFileStores are the packages that own the user-edited files and their
// snapshots, relative to the repository root.
var userFileStores = []string{
	"internal/core/agentguidance",
	"internal/core/persona",
	"internal/core/profile",
	"internal/core/projectlinks",
}

// fileOpeners are the functions and methods that open a file by name, whatever
// they are called on: os, *os.Root, io/fs, syscall and golang.org/x/sys/unix.
// OpenFileUnderParent is personacmd's helper for a file named on the command
// line.
var fileOpeners = map[string]bool{
	"Open": true, "OpenFile": true, "OpenInRoot": true, "Openat": true, "Openat2": true,
	"ReadFile": true, "WriteFile": true, "Create": true,
	"OpenFileUnderParent": true,
}

// otherOpens are the uses of fileOpeners, by file and function, that open
// something other than a stored user file. A file the user names on the
// command line may be a FIFO on purpose, such as a shell's <(command).
var otherOpens = map[string]int{
	"internal/app/agent_guidance.go runGuidanceEdit":                                        1, // --file
	"internal/app/link_rules.go Run":                                                        1, // --file
	"internal/app/personacmd/persona.go OpenFileUnderParent":                                1, // the helper itself
	"internal/app/personacmd/persona.go runEdit":                                            2, // the temporary copy given to the editor
	"internal/app/personacmd/persona.go runSet":                                             1, // --file
	"internal/app/profile.go runInspect":                                                    1, // --file
	"internal/app/profile.go runSet":                                                        1, // --file
	"internal/services/agentguidance/agentguidance.go Read":                                 1, // the store's own ReadFile
	"internal/services/agentguidance/agentguidance.go Write":                                1, // the store's own WriteFile
	"internal/services/agentguidance/project.go ReadProject":                                1, // the store's own ReadFile
	"internal/services/mutations/runtime/process_deferred_launch_read.go ReadDeferredState": 1, // a private state file
	"internal/services/agentguidance/project.go WriteProject":                               1, // the store's own WriteFile
	"pkg/projmux/relaunch_agent.go relaunchCodexProbe":                                      1, // a connection to the Codex app server
}

// TestUserFilesAreOpenedOnlyThroughOpenRegular keeps every open of a profile,
// an instructions file, agent guidance, Project link rules, or a snapshot of
// them going through OpenRegular, so none can wait on a FIFO. It reads the
// store packages, every file that imports one of them and so can ask a store
// where its files are, and every file that names snapshotFlag and so can take
// a snapshot's path from the arguments of a launch.
//
// When it fails, open the file with OpenRegular. Add to otherOpens only an
// open of something else.
func TestUserFilesAreOpenedOnlyThroughOpenRegular(t *testing.T) {
	t.Parallel()

	const repository = "../.."
	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	for _, top := range []string{"internal", "pkg", "cmd"} {
		err := filepath.WalkDir(filepath.Join(repository, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			name, err := filepath.Rel(repository, path)
			if err != nil {
				return err
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			files[filepath.ToSlash(name)] = file
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, store := range userFileStores {
		found := false
		for name := range files {
			found = found || strings.HasPrefix(name, store+"/")
		}
		if !found {
			t.Errorf("%s has no Go file; update userFileStores", store)
		}
	}

	opens := userFileOpens(fset, files)
	for where, positions := range opens {
		if len(positions) != otherOpens[where] {
			t.Errorf("%s opens a file without state.OpenRegular %d times, want %d:\n\t%s", where, len(positions), otherOpens[where], strings.Join(positions, "\n\t"))
		}
	}
	for where := range otherOpens {
		if len(opens[where]) == 0 {
			t.Errorf("%s opens nothing any more; remove it from otherOpens", where)
		}
	}
}

// userFileOpens returns the position of every use of fileOpeners in the files
// touchesUserFileStore selects, keyed by "file function".
// Three uses cannot wait on a FIFO and are left out: opening ".", creating
// with O_EXCL, and reading an embed.FS.
func userFileOpens(fset *token.FileSet, files map[string]*ast.File) map[string][]string {
	embedded := map[string]bool{}
	for name, file := range files {
		for _, decl := range file.Decls {
			if general, ok := decl.(*ast.GenDecl); ok {
				for _, spec := range general.Specs {
					value, ok := spec.(*ast.ValueSpec)
					if ok && isSelector(value.Type, "embed", "FS") {
						for _, ident := range value.Names {
							embedded[filepath.Dir(name)+" "+ident.Name] = true
						}
					}
				}
			}
		}
	}

	opens := map[string][]string{}
	for name, file := range files {
		if !touchesUserFileStore(name, file) {
			continue
		}
		for _, decl := range file.Decls {
			where := name
			if function, ok := decl.(*ast.FuncDecl); ok {
				where += " " + function.Name.Name
			}
			harmless := map[ast.Node]bool{}
			ast.Inspect(decl, func(n ast.Node) bool {
				var opener string
				switch n := n.(type) {
				case *ast.CallExpr:
					if opensDirectoryOrNewFile(n) {
						harmless[n.Fun] = true
					}
				case *ast.SelectorExpr:
					receiver, _ := n.X.(*ast.Ident)
					if !harmless[n] && (receiver == nil || !embedded[filepath.Dir(name)+" "+receiver.Name]) {
						opener = n.Sel.Name
					}
					harmless[n.Sel] = true
				case *ast.FuncDecl:
					harmless[n.Name] = true
				case *ast.Ident:
					// A dot import, or a helper of the same package.
					if !harmless[n] {
						opener = n.Name
					}
				}
				if fileOpeners[opener] {
					opens[where] = append(opens[where], fset.Position(n.Pos()).String())
				}
				return true
			})
		}
	}
	return opens
}

// snapshotFlag is the Claude flag that carries the path of an instructions,
// guidance or link rules snapshot. The code that reads launch arguments names
// it beside --settings, which carries a profile settings snapshot.
const snapshotFlag = "--append-system-prompt-file"

// touchesUserFileStore reports whether file belongs to or imports one of
// userFileStores, or names snapshotFlag.
func touchesUserFileStore(name string, file *ast.File) bool {
	names := false
	ast.Inspect(file, func(n ast.Node) bool {
		literal, ok := n.(*ast.BasicLit)
		names = names || ok && literal.Kind == token.STRING && strings.Contains(literal.Value, snapshotFlag)
		return !names
	})
	if names {
		return true
	}
	for _, store := range userFileStores {
		if strings.HasPrefix(name, store+"/") {
			return true
		}
		for _, spec := range file.Imports {
			if path, err := strconv.Unquote(spec.Path.Value); err == nil && strings.HasSuffix(path, "/"+store) {
				return true
			}
		}
	}
	return false
}

func opensDirectoryOrNewFile(call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch {
	case selector.Sel.Name == "Open" && len(call.Args) == 1:
		literal, ok := call.Args[0].(*ast.BasicLit)
		return ok && literal.Value == `"."`
	case selector.Sel.Name == "OpenFile" && len(call.Args) == 3:
		return requiresNewFile(call.Args[1])
	}
	return false
}

// requiresNewFile reports whether flags is an | of constants with os.O_EXCL
// and os.O_CREATE among them.
func requiresNewFile(flags ast.Expr) bool {
	has := map[string]bool{}
	var collect func(ast.Expr)
	collect = func(e ast.Expr) {
		switch e := e.(type) {
		case *ast.BinaryExpr:
			if e.Op == token.OR {
				collect(e.X)
				collect(e.Y)
			}
		case *ast.SelectorExpr:
			has[e.Sel.Name] = true
		}
	}
	collect(flags)
	return has["O_EXCL"] && has["O_CREATE"]
}

func isSelector(e ast.Expr, pkg, name string) bool {
	selector, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	ident, ok := selector.X.(*ast.Ident)
	return ok && ident.Name == pkg && selector.Sel.Name == name
}

// TestUserFileOpensFindsEachWayAroundOpenRegular is the guard's own test: each
// of these lines, added to a store or to a file that uses one, must be found.
func TestUserFileOpensFindsEachWayAroundOpenRegular(t *testing.T) {
	t.Parallel()

	const store = `import "github.com/crevissepartners/projmux/internal/core/profile"; `
	for _, test := range []struct {
		name, file, source string
		want               int
	}{
		{"root.Open", "internal/core/profile/new.go", `func f() { root.Open(name) }`, 1},
		{"os.Open", "internal/core/persona/new.go", `func f() { os.Open(path) }`, 1},
		{"os.ReadFile", "internal/core/projectlinks/new.go", `func f() { os.ReadFile(path) }`, 1},
		{"os.WriteFile", "internal/core/agentguidance/new.go", `func f() { os.WriteFile(path, nil, 0) }`, 1},
		{"open for writing", "internal/core/profile/new.go", `func f() { root.OpenFile(name, os.O_WRONLY|os.O_CREATE, 0) }`, 1},
		{"method value", "internal/core/profile/new.go", `func f() { open := root.Open; open(name) }`, 1},
		{"call on a call", "internal/core/profile/new.go", `func f() { root.FS().Open(name) }`, 1},
		{"dot import", "internal/core/profile/new.go", `func f() { ReadFile(name) }`, 1},
		{"package variable", "internal/core/profile/new.go", `var open = os.Open`, 1},
		{"store user", "internal/app/new.go", store + `func f() { os.ReadFile(store.Path(name)) }`, 1},
		{"command line helper", "internal/app/new.go", store + `func f() { personacmd.OpenFileUnderParent(path) }`, 1},

		{"launch arguments", "internal/app/new.go", `func f() { if arg == "--append-system-prompt-file" { os.Open(next) } }`, 1},

		{"OpenRegular", "internal/core/profile/new.go", `func f() { state.OpenRegular(root, name) }`, 0},
		{"directory", "internal/core/profile/new.go", `func f() { root.Open(".") }`, 0},
		{"new file", "internal/core/profile/new.go", `func f() { root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0) }`, 0},
		{"embedded", "internal/core/profile/new.go", `import "embed"; var assets embed.FS; func f() { assets.ReadFile(name) }`, 0},
		{"unrelated file", "internal/app/new.go", `func f() { os.ReadFile(path) }`, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, test.file, "package p; "+test.source, 0)
			if err != nil {
				t.Fatal(err)
			}
			got := userFileOpens(fset, map[string]*ast.File{test.file: file})
			count := 0
			for positions := range maps.Values(got) {
				count += len(positions)
			}
			if count != test.want {
				t.Fatalf("found %s, want %d", fmt.Sprint(got), test.want)
			}
		})
	}
}
