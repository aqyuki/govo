package analyzer

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strings"

	"golang.org/x/tools/go/ast/inspector"
)

// ignoreList holds the ignore directives of a file, in source order.
//
//declscope:shared // file.go holds the list
type ignoreList []*ignoreDirective

type ignoreDirective struct {
	comment *ast.Comment
	// lineStart is the start of the line that a trailing directive covers.
	// It is invalid for a directive on its own line, which covers target.
	lineStart token.Pos
	target    inspector.Cursor
	// all is set if the directive lists no rule IDs, so it names all rules.
	all bool
	// rules counts how often the directive lists each valid rule ID.
	rules map[string]int
	// used holds the rules that the directive suppressed.
	used map[string]bool
}

// parseIgnore validates the ignore directive d and records it. A directive
// that has no target or lists no valid rule ID is reported and not recorded.
//
//declscope:shared // directive.go hands ignore directives to it
func (f *fileState) parseIgnore(d directive) {
	ignore := &ignoreDirective{comment: d.comment, all: d.args == "", used: make(map[string]bool)}
	if !ignore.all {
		ignore.rules = f.parseIgnoreRules(d)
	}

	if start, ok := f.trailingIgnoreLine(d.comment); ok {
		ignore.lineStart = start
	} else if target, ok := nextIgnoreTarget(f.cursor, d.comment); ok {
		ignore.target = target
	} else {
		f.rejectDirective(d, "ignore is not followed by a statement or declaration")
		return
	}

	if !ignore.all && len(ignore.rules) == 0 {
		return
	}

	if d.reason == "" && f.state.config.Ignore.MissingReason == configMissingReasonError {
		f.issue(d.comment.Pos(), ruleMissingReason, "ignore directive has no reason")
	}

	f.ignores = append(f.ignores, ignore)
}

// parseIgnoreRules counts how often d lists each valid rule ID, and reports
// the invalid ones.
func (f *fileState) parseIgnoreRules(d directive) map[string]int {
	rules := make(map[string]int)

	for id := range strings.SplitSeq(d.args, ",") {
		id = strings.TrimSpace(id)

		switch {
		case id == ruleUnusedIgnore:
			// Unused ignore directives are found after suppression.
			f.rejectDirective(d, fmt.Sprintf("ignore rule %s cannot be suppressed", id))
		case !slices.Contains(knownRules, id):
			f.rejectDirective(d, fmt.Sprintf("unknown ignore rule %q", id))
		default:
			rules[id]++
		}
	}

	return rules
}

// trailingIgnoreLine returns the start of the line that comment is on, and
// reports whether code precedes comment there. It does not use line numbers,
// since //line directives change them.
func (f *fileState) trailingIgnoreLine(comment *ast.Comment) (token.Pos, bool) {
	src, err := f.source()

	end := int(comment.Pos() - f.syntax.FileStart)
	if err != nil || end > len(src) {
		return token.NoPos, false
	}

	before := src[bytes.LastIndexByte(src[:end], '\n')+1 : end]

	return comment.Pos() - token.Pos(len(before)), len(bytes.TrimSpace(before)) > 0
}

// suppress reports whether an ignore directive suppresses problem, and
// records the use in every directive that does.
//
//declscope:shared // issue.go asks it before reporting each issue
func (l ignoreList) suppress(problem issue) bool {
	suppressed := false

	for _, ignore := range l {
		if ignore.names(problem.rule) && ignore.covers(problem.pos) {
			ignore.used[problem.rule] = true
			suppressed = true
		}
	}

	return suppressed
}

func (ignore *ignoreDirective) names(rule string) bool {
	return ignore.all || ignore.rules[rule] > 0
}

// covers reports whether a diagnostic at pos is in the code that the
// directive applies to. No directive covers the diagnostics about itself,
// which are at its position.
func (ignore *ignoreDirective) covers(pos token.Pos) bool {
	if ignore.lineStart.IsValid() {
		return ignore.lineStart <= pos && pos < ignore.comment.Pos()
	}

	return pos >= ignore.comment.End() && ignoreTargetCovers(ignore.target, pos)
}

// reportRedundantIgnores reports the ignore directives, and the rule IDs that
// they list, that are redundant. Ignore directives do not apply to these
// diagnostics, since the first one for a target would suppress those about
// the others.
//
//declscope:shared // analyzer.go runs it after reportIssues
func (s *state) reportRedundantIgnores() {
	for _, f := range s.files {
		for i, ignore := range f.ignores {
			if message := f.ignores.redundantAll(i); message != "" {
				s.reportIssue(ignore.comment.Pos(), ruleRedundantDirective, message)
			}

			for _, rule := range slices.Sorted(maps.Keys(ignore.rules)) {
				if message := f.ignores.redundantRule(i, rule); message != "" {
					s.reportIssue(ignore.comment.Pos(), ruleRedundantDirective, message)
				}
			}
		}
	}
}

// reportUnusedIgnores reports the ignore directives, and the rule IDs that
// they list, that suppressed nothing. It leaves out the redundant ones, since
// removing them is the fix either way.
//
//declscope:shared // analyzer.go runs it after reportIssues has applied the directives
func (s *state) reportUnusedIgnores() {
	for _, f := range s.files {
		for i, ignore := range f.ignores {
			if ignore.all && len(ignore.used) == 0 && f.ignores.redundantAll(i) == "" {
				s.reportIssue(ignore.comment.Pos(), ruleUnusedIgnore, "unused ignore directive")
			}

			for _, rule := range slices.Sorted(maps.Keys(ignore.rules)) {
				if !ignore.used[rule] && f.ignores.redundantRule(i, rule) == "" {
					s.reportIssue(ignore.comment.Pos(), ruleUnusedIgnore, "unused ignore rule "+rule)
				}
			}
		}
	}
}

// redundantAll returns why the i-th directive is redundant if it names all
// rules, or "" if it is not. Listed rule IDs take precedence over naming all
// rules, so a directive that lists some for the same target makes it
// redundant even if it comes later.
func (l ignoreList) redundantAll(i int) string {
	if !l[i].all {
		return ""
	}

	listsRules := func(other *ignoreDirective) bool { return !other.all && other.sharesTarget(l[i]) }

	switch {
	case slices.ContainsFunc(l, listsRules):
		return "redundant ignore directive; another ignore directive lists the rules to suppress here"
	case slices.ContainsFunc(l[:i], l[i].sharesTarget):
		return "redundant ignore directive; another ignore directive already suppresses all rules here"
	}

	return ""
}

// redundantRule returns why rule, which the i-th directive lists, is
// redundant there, or "" if it is not.
func (l ignoreList) redundantRule(i int, rule string) string {
	listsRule := func(other *ignoreDirective) bool { return other.rules[rule] > 0 && other.sharesTarget(l[i]) }

	switch {
	case l[i].rules[rule] > 1:
		return fmt.Sprintf("redundant ignore rule %s; it is listed more than once", rule)
	case slices.ContainsFunc(l[:i], listsRule):
		return fmt.Sprintf("redundant ignore rule %s; another ignore directive already suppresses it here", rule)
	}

	return ""
}

func (ignore *ignoreDirective) sharesTarget(other *ignoreDirective) bool {
	return ignore.target.Valid() && ignore.target == other.target
}
