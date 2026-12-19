package c

//govo:protect
type Code string // want Code:"&{}"

func use(c Code) {
	//govo:ignore GOV003 // with a reason
	_ = c == "A"

	_ = c == "B" /* want "GOVD003: ignore directive has no reason" */ //govo:ignore GOV003

	// An ignore does not suppress the diagnostic about its own reason.
	_ = c == "C" /* want "GOVD003: ignore directive has no reason" */ //govo:ignore
	_ = c        /* want "GOVD003: ignore directive has no reason" "GOVD002: unused ignore directive" */ //govo:ignore
	_ = c == "D" /* want "GOVD003: ignore directive has no reason" "GOVD002: unused ignore rule GOVD003" */ //govo:ignore GOV003,GOVD003

	// Another ignore does.
	//
	//govo:ignore GOVD003 // the reason is tracked elsewhere
	//govo:ignore GOV003
	_ = c == "E"

	// An ignore that lists no valid rule ID is ignored, so its reason is not
	// checked.
	_ = c /* want `GOVD001: unknown ignore rule "GOV009"` */ //govo:ignore GOV009
}
