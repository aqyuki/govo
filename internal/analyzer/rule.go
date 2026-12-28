package analyzer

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

//declscope:shared // ignore.go rejects the IDs that are not in it
var knownRules = []string{
	ruleConstruction, ruleExtraction, ruleOperation,
	ruleInvalidDirective, ruleUnusedIgnore, ruleMissingReason, ruleRedundantDirective,
}
