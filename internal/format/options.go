package format

// LineEndings selects line-ending output behavior.
type LineEndings string

const (
	LineEndingsPreserve LineEndings = "preserve"
	LineEndingsUnix     LineEndings = "unix"
	LineEndingsWindows  LineEndings = "windows"
)

// QuoteStyle selects short-string quote normalization.
type QuoteStyle string

const (
	QuoteAutoPreferDouble QuoteStyle = "autoPreferDouble"
	QuoteAutoPreferSingle QuoteStyle = "autoPreferSingle"
	QuoteForceDouble      QuoteStyle = "forceDouble"
	QuoteForceSingle      QuoteStyle = "forceSingle"
)

// CallParentheses selects call-sugar parenthesis normalization.
type CallParentheses string

const (
	CallParensAlways         CallParentheses = "always"
	CallParensNoSingleString CallParentheses = "noSingleString"
	CallParensNoSingleTable  CallParentheses = "noSingleTable"
	CallParensNone           CallParentheses = "none"
	CallParensInput          CallParentheses = "input"
)

// SpaceAfterFunctionNames selects spacing before call/definition parentheses.
type SpaceAfterFunctionNames string

const (
	SpaceAfterNever       SpaceAfterFunctionNames = "never"
	SpaceAfterDefinitions SpaceAfterFunctionNames = "definitions"
	SpaceAfterCalls       SpaceAfterFunctionNames = "calls"
	SpaceAfterAlways      SpaceAfterFunctionNames = "always"
)

// BlockNewlineGaps selects blank-line handling at block edges.
type BlockNewlineGaps string

const (
	BlockGapsNever    BlockNewlineGaps = "never"
	BlockGapsPreserve BlockNewlineGaps = "preserve"
)

// CollapseSimpleStatement selects simple-statement collapsing.
type CollapseSimpleStatement string

const (
	CollapseNever           CollapseSimpleStatement = "never"
	CollapseInput           CollapseSimpleStatement = "input"
	CollapseFunctionOnly    CollapseSimpleStatement = "functionOnly"
	CollapseConditionalOnly CollapseSimpleStatement = "conditionalOnly"
	CollapseAlways          CollapseSimpleStatement = "always"
)

// Options controls formatting. Indentation comes from TabSize/InsertSpaces;
// zero-valued formatting options receive Phase 9 defaults.
type Options struct {
	TabSize                 int
	InsertSpaces            bool
	ColumnWidth             int // 0 = default 80; negative = no width wrapping
	LineEndings             LineEndings
	QuoteStyle              QuoteStyle
	CallParentheses         CallParentheses
	SpaceAfterFunctionNames SpaceAfterFunctionNames
	BlockNewlineGaps        BlockNewlineGaps
	CollapseSimpleStatement CollapseSimpleStatement
	SortRequires            bool
}

// DefaultOptions returns the Phase 9 built-in formatter defaults.
func DefaultOptions() Options {
	return Options{
		TabSize:                 2,
		InsertSpaces:            true,
		ColumnWidth:             80,
		LineEndings:             LineEndingsPreserve,
		QuoteStyle:              QuoteAutoPreferDouble,
		CallParentheses:         CallParensAlways,
		SpaceAfterFunctionNames: SpaceAfterNever,
		BlockNewlineGaps:        BlockGapsNever,
		CollapseSimpleStatement: CollapseNever,
	}
}

// Normalize returns a copy with defaults applied.
func (o Options) normalized() Options {
	if o.TabSize <= 0 {
		o.TabSize = 2
		if !o.InsertSpaces {
			o.InsertSpaces = true
		}
	}
	if o.ColumnWidth == 0 {
		o.ColumnWidth = 80
	} else if o.ColumnWidth < 0 {
		o.ColumnWidth = 0 // normalized sentinel for no width wrapping
	}
	if o.LineEndings == "" {
		o.LineEndings = LineEndingsPreserve
	}
	if o.QuoteStyle == "" {
		o.QuoteStyle = QuoteAutoPreferDouble
	}
	if o.CallParentheses == "" {
		o.CallParentheses = CallParensAlways
	}
	if o.SpaceAfterFunctionNames == "" {
		o.SpaceAfterFunctionNames = SpaceAfterNever
	}
	if o.BlockNewlineGaps == "" {
		o.BlockNewlineGaps = BlockGapsNever
	}
	if o.CollapseSimpleStatement == "" {
		o.CollapseSimpleStatement = CollapseNever
	}
	return o
}
