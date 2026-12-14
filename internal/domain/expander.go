package domain

// ExpanderInput is what an expander reads: the fetched page of an entry
// (a newsletter issue such as TLDR), or the entry's own content when the
// feed carries the links itself.
type ExpanderInput string

const (
	InputPage  ExpanderInput = "page"
	InputEntry ExpanderInput = "entry"
)

// ExpanderHealth follows an expander's runs: failing after
// ExpanderFailuresUntilUnhealthy script failures in a row, empty after as
// many runs in a row that kept no link (the page's layout probably changed).
type ExpanderHealth string

const (
	ExpanderOK      ExpanderHealth = "ok"
	ExpanderFailing ExpanderHealth = "failing"
	ExpanderEmpty   ExpanderHealth = "empty"
)

const ExpanderFailuresUntilUnhealthy = 3

// Expander turns a digest entry into one item per linked article (ADR
// 0012). It applies to pages whose address matches URLPattern and, when
// SourceIDs isn't empty, only to those sources.
type Expander struct {
	ID            int64
	Name          string
	URLPattern    string
	SourceIDs     []int64
	Input         ExpanderInput
	AllowSameSite bool
	// VersionID and Script are the version switched on; an expander
	// without one doesn't run.
	VersionID *int64
	Script    string
	Health    ExpanderHealth
}

// ExpansionOutcome is how one run of an expander on a digest item ended.
type ExpansionOutcome string

const (
	ExpansionExpanded ExpansionOutcome = "expanded"
	ExpansionFailed   ExpansionOutcome = "failed"
	ExpansionEmpty    ExpansionOutcome = "empty"
)

// ExpandedLinkMaxTeaser bounds the teaser a digest gives a link; it becomes
// the link's feed content, its text when the article can't be read.
const ExpandedLinkMaxTeaser = 2000

// MaxExpandedLinks is how many links one digest item may become.
const MaxExpandedLinks = 200

// RetainExpansionRuns is how far back failed digests can be run again: their
// raw HTML is kept as long by default (RAW_HTML_RETENTION_DAYS).
const RetainExpansionRuns = RetainRawHTML
