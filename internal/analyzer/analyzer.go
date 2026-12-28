// This file is the package's API and the analysis state that the other
// files read and update.
//declscope:core

// Package analyzer implements checks for protected Go value objects.
package analyzer

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// Analyzer checks conversions and untyped constants involving //govo:protect types.
var Analyzer = newAnalyzer()

func newAnalyzer() *analysis.Analyzer {
	a := &analysis.Analyzer{
		Name:      "govo",
		Doc:       "check protected value object construction and extraction",
		Run:       run,
		Requires:  []*analysis.Analyzer{inspect.Analyzer},
		FactTypes: []analysis.Fact{new(protectedFact)},
	}
	registerConfigFlag(&a.Flags)

	return a
}

//declscope:shared // file.go holds it, and issue.go and ignore.go report with it
type state struct {
	pass     *analysis.Pass
	config   Config
	protects protectedTypes
	files    []*fileState
	// issues holds the issues of all files in the order that they were found.
	// The drivers print diagnostics in the order that they are reported.
	issues []issue
}

// checker checks a piece of code. It is a value that depends on the types
// and permissions of that code but not on the analysis pass, so the code
// nested in a function literal or a const declaration is checked with a
// changed copy.
//
//declscope:shared // the methods of every check are declared on it
type checker struct {
	info     *types.Info
	protects protectedTypes
	issue    func(pos token.Pos, rule, message string)
	file     *ast.File
	// granted is the permission of the enclosing function declaration, which
	// the function literals in it share.
	granted permissionGrant
	inConst bool
	// signature is that of the innermost enclosing function, or nil outside
	// functions.
	signature *types.Signature
}

func run(pass *analysis.Pass) (any, error) {
	if excludedPackage(pass) {
		return nil, nil
	}

	config, err := loadConfig()
	if err != nil {
		return nil, err
	}

	s := newState(pass, config)

	for _, f := range s.files {
		f.collectProtect()
	}

	for _, f := range s.files {
		if f.skipped {
			continue
		}

		grants := f.collectDirectives()

		c := checker{
			info:     pass.TypesInfo,
			protects: s.protects,
			issue:    f.issue,
			file:     f.syntax,
		}
		c.walkFile(f.cursor, grants)
	}

	s.reportIssues()
	s.reportRedundantIgnores()
	s.reportUnusedIgnores()

	return nil, nil
}

func newState(pass *analysis.Pass, config Config) *state {
	s := &state{pass: pass, config: config, protects: newProtectedTypes(pass)}

	// The children of the root are the files, in the order of pass.Files.
	inspected := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	for cursor := range inspected.Root().Children() {
		s.files = append(s.files, newFileState(s, cursor))
	}

	return s
}

func excludedPackage(pass *analysis.Pass) bool {
	// Only packages in the main module contribute facts or diagnostics.
	if pass.Module == nil || pass.Module.Path == "" || externalModule(pass.Module) {
		return true
	}

	if len(pass.Files) == 0 {
		return true
	}

	return vendoredPackage(pass)
}

// vendoredPackage reports whether pass analyzes a copy of a dependency in
// a vendor directory. In module mode the import path of a vendored package
// is the dependency's own path, and its files are in vendor/<import path>.
// Matching the whole suffix avoids excluding a main-module package that
// merely has a directory named vendor in its path.
func vendoredPackage(pass *analysis.Pass) bool {
	if pass.Pkg == nil {
		return false
	}

	filename := pass.Fset.PositionFor(pass.Files[0].Pos(), false).Filename
	dir := filepath.ToSlash(filepath.Dir(filename))

	return strings.HasSuffix(dir, "/vendor/"+pass.Pkg.Path())
}

// externalModule reports whether a module with a non-empty path is a
// dependency rather than the main module.
func externalModule(module *analysis.Module) bool {
	if module.Main {
		return false
	}

	// go vet before Go 1.27 supplies Path, Version, and GoVersion but not
	// Main. The main module then has no version; versioned dependencies do.
	return module.Version != "" || module.Dir != "" || module.GoMod != "" || module.Replace != nil
}

// typeString returns the protected type t as diagnostics name it: the type
// that an alias denotes, with the type arguments of an instance and without
// package qualifiers, as in Code or List[int].
//
//declscope:shared // the checks name protected types in their diagnostics
func typeString(t types.Type) string {
	return types.TypeString(types.Unalias(t), func(*types.Package) string { return "" })
}
