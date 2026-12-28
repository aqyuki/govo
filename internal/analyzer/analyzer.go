// This file is the package's API and the analysis state that the other
// files read and update.
//declscope:core

// Package analyzer implements checks for protected Go value objects.
package analyzer

import (
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// Analyzer checks conversions and untyped constants involving //govo:protect types.
var Analyzer = newAnalyzer()

// Rule IDs for protected types have the GOV prefix and rule IDs for
// directives the GOVD prefix, so each category is numbered independently.
//
//declscope:shared // every check reports under these IDs
const (
	ruleConstruction = "GOV001"
	ruleExtraction   = "GOV002"
	ruleOperation    = "GOV003"

	ruleInvalidDirective   = "GOVD001"
	ruleUnusedIgnore       = "GOVD002"
	ruleMissingReason      = "GOVD003"
	ruleRedundantDirective = "GOVD004"
)

// knownRules lists the rule IDs that an ignore directive may name.
//
//declscope:shared // ignore.go validates ignore directives against it
var knownRules = []string{
	ruleConstruction, ruleExtraction, ruleOperation,
	ruleInvalidDirective, ruleUnusedIgnore, ruleMissingReason, ruleRedundantDirective,
}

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

// state is the state of one analysis pass.
//
//declscope:shared // the methods of every check are declared on it
type state struct {
	pass     *analysis.Pass
	config   Config
	protects protectedTypes
	ignores  ignoreList
	//declscope:private
	files map[*ast.File]*fileInfo
	//declscope:private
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
	// issue records a diagnostic in file.
	issue func(pos token.Pos, rule, message string)
	file  *ast.File
	// granted is the permission of the enclosing function declaration.
	granted permissionGrant
	// inConst is set in a const declaration.
	inConst bool
	// signature is that of the innermost enclosing function, or nil outside
	// functions.
	signature *types.Signature
}

// permission returns what the code being checked may do with p directly:
// what the directives of its function grant, and every way of construction in
// a const declaration in the file that declares p.
//
//declscope:shared // the checks consult it
func (c checker) permission(p *protectedType) permission {
	granted := c.granted[p]
	if c.inConst && p.file == c.file {
		granted |= permissionConstruct | permissionConstructUntyped | permissionScale
	}

	return granted
}

// issue is a diagnostic waiting for ignore directives to be applied.
//
//declscope:shared // ignore.go matches issues against ignore directives
type issue struct {
	pos  token.Pos
	rule string
	file *ast.File
	//declscope:private
	message string
}

type fileInfo struct {
	name      string
	generated bool
	cursor    inspector.Cursor
	src       []byte
	srcErr    error
	srcLoaded bool
}

func run(pass *analysis.Pass) (any, error) {
	if excludedPackage(pass) {
		return nil, nil
	}

	config, err := loadConfig()
	if err != nil {
		return nil, err
	}

	s := &state{
		pass:   pass,
		config: config,
		files:  make(map[*ast.File]*fileInfo),
		protects: newProtectedTypes(pass.Pkg, func(name *types.TypeName) bool {
			return pass.ImportObjectFact(name, new(protectedFact))
		}),
	}

	// The children of the root are the files, in the order of pass.Files.
	inspected := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	for cursor := range inspected.Root().Children() {
		f := cursor.Node().(*ast.File)
		s.files[f] = &fileInfo{
			name:      pass.Fset.PositionFor(f.Pos(), false).Filename,
			generated: ast.IsGenerated(f),
			cursor:    cursor,
		}
		s.collectProtect(f)
	}

	for _, f := range pass.Files {
		grants := s.collectDirectives(f)

		if s.skipFile(f) {
			continue
		}

		c := checker{
			info:     pass.TypesInfo,
			protects: s.protects,
			issue:    func(pos token.Pos, rule, message string) { s.issue(pos, rule, message, f) },
			file:     f,
		}
		c.walkFile(s.files[f].cursor, grants)
	}

	s.reportIssues()

	return nil, nil
}

// reportIssues reports every issue that no ignore directive suppresses, and
// then the ignore directives that are redundant or suppressed nothing.
func (s *state) reportIssues() {
	for _, problem := range s.issues {
		if s.skipFile(problem.file) || s.ignores.suppress(problem, s.pass.Fset.PositionFor(problem.pos, false).Line) {
			continue
		}

		s.report(problem.pos, problem.rule, problem.message)
	}

	s.reportRedundantIgnores()
	s.reportUnusedIgnores()
}

// report reports a diagnostic of rule at pos. The rule ID is the diagnostic's
// category and also prefixes its message for plain-text output.
//
//declscope:shared // ignore.go reports unused ignore directives through it
func (s *state) report(pos token.Pos, rule, message string) {
	s.pass.Report(analysis.Diagnostic{
		Pos:      pos,
		Category: rule,
		Message:  rule + ": " + message,
	})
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

// skipFile reports whether diagnostics in f are left out.
//
//declscope:shared // ignore.go leaves out unused ignores in the same files
func (s *state) skipFile(f *ast.File) bool {
	info := s.files[f]
	if info.generated {
		return true
	}

	return !s.config.Tests && strings.HasSuffix(info.name, "_test.go")
}

// fileCursor returns the cursor of f in the inspector of the pass.
//
//declscope:shared // ignore.go finds the target of an ignore directive in it
func (s *state) fileCursor(f *ast.File) inspector.Cursor {
	return s.files[f].cursor
}

// source returns the contents of f, reading the file at most once.
//
//declscope:shared // ignore.go reads the line of an ignore directive
func (s *state) source(f *ast.File) ([]byte, error) {
	info := s.files[f]
	if !info.srcLoaded {
		if s.pass.ReadFile != nil {
			info.src, info.srcErr = s.pass.ReadFile(info.name)
		} else {
			info.src, info.srcErr = os.ReadFile(info.name)
		}

		info.srcLoaded = true
	}

	return info.src, info.srcErr
}

// issue records a diagnostic, which reportIssues reports unless an ignore
// directive suppresses it.
//
//declscope:shared // every check records its diagnostics through it
func (s *state) issue(pos token.Pos, rule, msg string, f *ast.File) {
	s.issues = append(s.issues, issue{pos: pos, rule: rule, message: msg, file: f})
}

// typeString returns the protected type t as diagnostics name it: the type
// that an alias denotes, with the type arguments of an instance and without
// package qualifiers, as in Code or List[int].
//
//declscope:shared // the checks name protected types in their diagnostics
func typeString(t types.Type) string {
	return types.TypeString(types.Unalias(t), func(*types.Package) string { return "" })
}
