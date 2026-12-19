/// Suppression by the ignore directives of one statement or declaration, and
/// the diagnostics about those directives.
/// Section "Directives" of docs/spec.md.
module ignores {
  /// The rule IDs that an ignore directive can suppress.
  pure val SUPPRESSIBLE = Set("GOV001", "GOV002", "GOV003", "GOVD001", "GOVD003", "GOVD004")

  /// An ignore directive. `rules` holds the IDs as written; it is empty when
  /// the directive omits them. Positions order everything in the source.
  type Ignore = { pos: int, trailing: bool, rules: List[str], reason: bool }

  /// A diagnostic at `pos`. `about` tells apart those at the same position.
  type Issue = { pos: int, rule: str, about: str }

  /// The ignore directives that share a target, and what is found there.
  type Site = {
    ignores: List[Ignore],
    // The position of the statement or declaration. Trailing directives are
    // on its line.
    target: int,
    // The diagnostics other than those about the ignore directives.
    found: Set[Issue],
    // Whether `ignore.missing-reason` is `error`.
    strict: bool,
  }

  pure def targetsAll(ignore: Ignore): bool = ignore.rules == []

  /// "Invalid rule IDs are left out of the directive."
  pure def validRules(ignore: Ignore): Set[str] =
    ignore.rules.indices().map(i => ignore.rules[i]).intersect(SUPPRESSIBLE)

  /// A directive that lists no valid rule ID is ignored as a whole.
  pure def isActive(ignore: Ignore): bool =
    targetsAll(ignore) or validRules(ignore) != Set()

  pure def names(ignore: Ignore, rule: str): bool =
    targetsAll(ignore) or rule.in(validRules(ignore))

  /// A standalone directive "also applies to comments between it and that
  /// statement or declaration", but not to a directive before it. A trailing
  /// one covers what precedes it on its line. Neither covers itself.
  pure def covers(site: Site, ignore: Ignore, pos: int): bool =
    if (ignore.trailing) pos == site.target
    else ignore.pos < pos and pos <= site.target

  pure def activeIgnores(site: Site): Set[Ignore] =
    site.ignores.indices().map(i => site.ignores[i]).filter(isActive)

  /// The diagnostics about an ignore directive that another one can suppress.
  pure def ownIssues(site: Site, ignore: Ignore): Set[Issue] = {
    pure val invalid = ignore.rules.indices().map(i => ignore.rules[i]).exclude(SUPPRESSIBLE)
    pure val missing = site.strict and isActive(ignore) and not(ignore.reason)
    invalid.map(id => { pos: ignore.pos, rule: "GOVD001", about: id })
      .union(if (missing) Set({ pos: ignore.pos, rule: "GOVD003", about: "" }) else Set())
  }

  pure def issues(site: Site): Set[Issue] =
    site.found.union(site.ignores.indices().map(i => ownIssues(site, site.ignores[i])).flatten())

  pure def suppresses(site: Site, ignore: Ignore, issue: Issue): bool =
    names(ignore, issue.rule) and covers(site, ignore, issue.pos)

  pure def isSuppressed(site: Site, issue: Issue): bool =
    activeIgnores(site).exists(ignore => suppresses(site, ignore, issue))

  /// "Ignore directives at the end of a line are compared only within
  /// themselves."
  pure def comparable(site: Site, ignore: Ignore): Set[Ignore] =
    if (ignore.trailing) Set()
    else activeIgnores(site).filter(other => not(other.trailing) and other.pos != ignore.pos)

  /// A directive that omits rule IDs is redundant beside one that lists rule
  /// IDs, wherever it appears, and after another one that also omits them.
  pure def isRedundantWhole(site: Site, ignore: Ignore): bool =
    targetsAll(ignore) and comparable(site, ignore).exists(other =>
      not(targetsAll(other)) or other.pos < ignore.pos)

  /// "A listed rule ID is reported as `GOVD004` when it is listed more than
  /// once in one directive, or when an earlier directive for the same target
  /// lists it."
  pure def redundantRules(site: Site, ignore: Ignore): Set[str] =
    validRules(ignore).filter(rule => or {
      ignore.rules.select(id => id == rule).length() > 1,
      comparable(site, ignore).exists(other => other.pos < ignore.pos and rule.in(validRules(other))),
    })

  /// "If rule IDs are listed, usage is checked separately for each ID, and an
  /// ID that suppresses no diagnostics is reported as unused." A redundant
  /// directive or rule ID "is not also reported as `GOVD002`".
  pure def unusedRules(site: Site, ignore: Ignore): Set[str] = {
    pure val used = issues(site).filter(issue => suppresses(site, ignore, issue)).map(issue => issue.rule)
    validRules(ignore).exclude(used).exclude(redundantRules(site, ignore))
  }

  pure def isUnusedWhole(site: Site, ignore: Ignore): bool = and {
    targetsAll(ignore),
    not(isRedundantWhole(site, ignore)),
    not(issues(site).exists(issue => suppresses(site, ignore, issue))),
  }

  /// The diagnostics about the active ignore directives that nothing can
  /// suppress. `about` is "" when they concern the whole directive.
  pure def ignoreFindings(site: Site): Set[Issue] =
    activeIgnores(site).map(ignore => Set(
      redundantRules(site, ignore).map(id => { pos: ignore.pos, rule: "GOVD004", about: id }),
      if (isRedundantWhole(site, ignore)) Set({ pos: ignore.pos, rule: "GOVD004", about: "" }) else Set(),
      unusedRules(site, ignore).map(id => { pos: ignore.pos, rule: "GOVD002", about: id }),
      if (isUnusedWhole(site, ignore)) Set({ pos: ignore.pos, rule: "GOVD002", about: "" }) else Set(),
    ).flatten()).flatten()

  /// Every diagnostic that govo reports for the site.
  pure def report(site: Site): Set[Issue] =
    issues(site).filter(issue => not(isSuppressed(site, issue))).union(ignoreFindings(site))
}
