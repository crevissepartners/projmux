package projmux_test

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const publicConstantsGolden = "testdata/public_constants.txt"

// Consumers in other repositories copy these values and sentences, and a
// constant derived from an internal one moves with it unseen. The golden file
// holds every exported constant of both public packages, so a changed, removed
// or added one fails here. A core constant that internal/core/metadata also
// declares under its name is marked with that package while both are equal.
//
// Edit the file by hand when the change is meant: for a consumer a changed or
// removed line is a breaking change.
func TestPublicConstantsMatchGolden(t *testing.T) {
	packages := newConstantPackages()
	metadataValues := packages.exported(t, "internal/core/metadata")
	var got []string
	for _, public := range []string{"pkg/projmux", "pkg/projmux/core"} {
		for name, value := range packages.exported(t, public) {
			line := filepath.Base(public) + "." + name + " " + value
			if strings.HasSuffix(public, "/core") && metadataValues[name] == value {
				line += " =metadata"
			}
			got = append(got, line)
		}
	}
	slices.Sort(got)
	raw, err := os.ReadFile(publicConstantsGolden)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	for _, line := range got {
		if !slices.Contains(want, line) {
			t.Errorf("not in %s:\n+%s", publicConstantsGolden, line)
		}
	}
	for _, line := range want {
		if !slices.Contains(got, line) {
			t.Errorf("no longer declared as in %s:\n-%s", publicConstantsGolden, line)
		}
	}
}

const constantModule = "github.com/crevissepartners/projmux/"

// constantPackages type-checks this module's packages for their constants
// alone: function bodies are skipped, and a package outside the module and the
// time package is empty, since no constant here needs another one.
type constantPackages struct {
	fset     *token.FileSet
	standard types.Importer
	checked  map[string]*types.Package
}

func newConstantPackages() *constantPackages {
	fset := token.NewFileSet()
	return &constantPackages{fset: fset, standard: importer.ForCompiler(fset, "source", nil), checked: map[string]*types.Package{}}
}

func (c *constantPackages) Import(path string) (*types.Package, error) {
	if pkg, ok := c.checked[path]; ok {
		return pkg, nil
	}
	relative, inModule := strings.CutPrefix(path, constantModule)
	if path == "time" {
		return c.standard.Import(path)
	}
	if !inModule {
		pkg := types.NewPackage(path, filepath.Base(path))
		pkg.MarkComplete()
		c.checked[path] = pkg
		return pkg, nil
	}
	dir := filepath.Join("..", "..", filepath.FromSlash(relative))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if match, err := build.Default.MatchFile(dir, name); err != nil || !match {
			continue
		}
		file, err := parser.ParseFile(c.fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	// Uses of the empty packages are errors; a constant that needs one has no
	// value, which exported reports.
	config := types.Config{Importer: c, IgnoreFuncBodies: true, Error: func(error) {}}
	pkg, _ := config.Check(path, c.fset, files, nil)
	c.checked[path] = pkg
	return pkg, nil
}

func (c *constantPackages) exported(t *testing.T, dir string) map[string]string {
	t.Helper()
	pkg, err := c.Import(constantModule + dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, name := range pkg.Scope().Names() {
		object, ok := pkg.Scope().Lookup(name).(*types.Const)
		if !ok || !object.Exported() {
			continue
		}
		if object.Val().Kind() == constant.Unknown {
			t.Fatalf("%s.%s has no value here", dir, name)
		}
		out[name] = fmt.Sprint(object.Val().ExactString())
	}
	if len(out) == 0 {
		t.Fatalf("%s declares no exported constant", dir)
	}
	return out
}
