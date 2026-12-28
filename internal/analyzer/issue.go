package analyzer

import (
	"go/token"

	"golang.org/x/tools/go/analysis"
)

// issue is a diagnostic waiting for ignore directives to be applied.
//
//declscope:shared // analyzer.go holds them, and ignore.go suppresses them
type issue struct {
	pos  token.Pos
	rule string
	//declscope:private
	message string
	//declscope:private
	file *fileState
}

// issue records a diagnostic, which reportIssues reports unless an ignore
// directive suppresses it. It drops those of a skipped file, whose protect
// directives are collected all the same.
//
//declscope:shared // every check records its diagnostics through it
func (f *fileState) issue(pos token.Pos, rule, message string) {
	if f.skipped {
		return
	}

	f.state.issues = append(f.state.issues, issue{pos: pos, rule: rule, message: message, file: f})
}

//declscope:shared // analyzer.go runs it after checking every file
func (s *state) reportIssues() {
	for _, problem := range s.issues {
		if !problem.file.ignores.suppress(problem) {
			s.reportIssue(problem.pos, problem.rule, problem.message)
		}
	}
}

// reportIssue reports a diagnostic to which no ignore directive applies. The
// rule ID is the diagnostic's category and also prefixes its message for
// plain-text output.
//
//declscope:shared // ignore.go reports redundant and unused ignore directives with it
func (s *state) reportIssue(pos token.Pos, rule, message string) {
	s.pass.Report(analysis.Diagnostic{
		Pos:      pos,
		Category: rule,
		Message:  rule + ": " + message,
	})
}
