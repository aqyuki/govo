package analyzer_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
	"pgregory.net/rapid"

	"github.com/aqyuki/govo/internal/analyzer"
)

// harness analyzes packages generated in memory, which are in one module
// and can import those analyzed before them.
//
//declscope:shared // model_test.go and the property tests analyze code with it
type harness struct {
	//declscope:private
	imported map[string]*types.Package
	// protected holds the types with an object fact.
	//
	//declscope:private
	protected map[types.Object]bool
}

// harnessDiagnostic is a diagnostic. Lines and columns start at 1.
//
//declscope:shared // model_test.go and the property tests compare these
type harnessDiagnostic struct {
	file    string
	line    int
	column  int
	rule    string
	message string
}

//declscope:shared // model_test.go and the property tests create it
func newHarness() *harness {
	return &harness{imported: make(map[string]*types.Package), protected: make(map[types.Object]bool)}
}

// Import implements types.Importer.
func (h *harness) Import(path string) (*types.Package, error) {
	if pkg := h.imported[path]; pkg != nil {
		return pkg, nil
	}

	return nil, fmt.Errorf("package %q has not been analyzed", path)
}

// analyze returns the diagnostics of the package path, whose files map their
// names to their sources, in source order.
//
//declscope:shared // model_test.go and the property tests run it
func (h *harness) analyze(t rapid.TB, path string, files map[string]string) []harnessDiagnostic {
	t.Helper()

	var (
		fset   = token.NewFileSet()
		parsed []*ast.File
	)

	for _, name := range slices.Sorted(maps.Keys(files)) {
		f, err := parser.ParseFile(fset, name, files[name], parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("generated code does not parse: %v\n%s", err, files[name])
		}

		parsed = append(parsed, f)
	}

	info := &types.Info{
		Types:      make(map[ast.Expr]types.TypeAndValue),
		Instances:  make(map[*ast.Ident]types.Instance),
		Defs:       make(map[*ast.Ident]types.Object),
		Uses:       make(map[*ast.Ident]types.Object),
		Implicits:  make(map[ast.Node]types.Object),
		Selections: make(map[*ast.SelectorExpr]*types.Selection),
		Scopes:     make(map[ast.Node]*types.Scope),
	}

	pkg, err := (&types.Config{Importer: h}).Check(path, fset, parsed, info)
	if err != nil {
		t.Fatalf("generated code does not compile: %v\n%s", err, strings.Join(slices.Collect(maps.Values(files)), "\n"))
	}

	h.imported[path] = pkg

	var diagnostics []harnessDiagnostic

	pass := &analysis.Pass{
		Analyzer:  analyzer.Analyzer,
		Fset:      fset,
		Files:     parsed,
		Pkg:       pkg,
		TypesInfo: info,
		Module:    &analysis.Module{Path: "example.com/test", Main: true},
		ResultOf:  map[*analysis.Analyzer]any{inspect.Analyzer: inspector.New(parsed)},
		ReadFile:  func(name string) ([]byte, error) { return []byte(files[name]), nil },
		Report: func(d analysis.Diagnostic) {
			pos := fset.Position(d.Pos)
			diagnostics = append(diagnostics, harnessDiagnostic{pos.Filename, pos.Line, pos.Column, d.Category, d.Message})
		},
		ImportObjectFact: func(obj types.Object, _ analysis.Fact) bool { return h.protected[obj] },
		ExportObjectFact: func(obj types.Object, _ analysis.Fact) { h.protected[obj] = true },
	}
	if _, err := analyzer.Analyzer.Run(pass); err != nil {
		t.Fatalf("analysis failed: %v", err)
	}

	slices.SortStableFunc(diagnostics, func(a, b harnessDiagnostic) int {
		if c := strings.Compare(a.file, b.file); c != 0 {
			return c
		}

		return (a.line-b.line)*1000 + a.column - b.column
	})

	return diagnostics
}

// harnessRequireReasons sets ignore.missing-reason to error for the rest of
// the test.
//
//declscope:shared // model_test.go checks cases with this configuration
func harnessRequireReasons(t *testing.T) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "govo.yaml")
	if err := os.WriteFile(path, []byte("ignore:\n  missing-reason: error\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	flag := analyzer.Analyzer.Flags.Lookup("config")
	old := flag.Value.String()

	if err := flag.Value.Set(path); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := flag.Value.Set(old); err != nil {
			t.Error(err)
		}
	})
}
