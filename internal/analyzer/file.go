package analyzer

import (
	"go/ast"
	"os"
	"strings"
	"sync"

	"golang.org/x/tools/go/ast/inspector"
)

//declscope:shared // each step of the analysis of a file is a method of it
type fileState struct {
	state  *state
	syntax *ast.File
	cursor inspector.Cursor
	// docs maps the doc comment of each function and type that the file
	// declares at the top level to its declaration.
	docs map[*ast.CommentGroup]ast.Node
	// skipped is set if the file gets no diagnostics. The other files still
	// use the protected types that it declares.
	skipped bool
	// source returns the contents of the file, which it reads at most once.
	source   func() ([]byte, error)
	declared []*protectedType
	ignores  ignoreList
}

//declscope:shared // analyzer.go creates the state of each file
func newFileState(s *state, cursor inspector.Cursor) *fileState {
	syntax := cursor.Node().(*ast.File)
	name := s.pass.Fset.PositionFor(syntax.Pos(), false).Filename

	readFile := s.pass.ReadFile
	if readFile == nil {
		readFile = os.ReadFile
	}

	return &fileState{
		state:   s,
		syntax:  syntax,
		cursor:  cursor,
		docs:    fileDocs(syntax),
		skipped: ast.IsGenerated(syntax) || !s.config.Tests && strings.HasSuffix(name, "_test.go"),
		source:  sync.OnceValues(func() ([]byte, error) { return readFile(name) }),
	}
}

func fileDocs(file *ast.File) map[*ast.CommentGroup]ast.Node {
	docs := make(map[*ast.CommentGroup]ast.Node)

	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			docs[decl.Doc] = decl
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}

				// A declaration's doc comment applies to its spec only when
				// the declaration is not grouped.
				if decl.Lparen.IsValid() {
					docs[ts.Doc] = ts
				} else {
					docs[decl.Doc] = ts
				}
			}
		}
	}

	// The declarations without a doc comment share this key.
	delete(docs, nil)

	return docs
}
