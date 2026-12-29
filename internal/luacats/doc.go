package luacats

import (
	"fmt"
	"strings"

	"github.com/asimmons91/picolsp/internal/source"
)

// DocLine is one `---` documentation comment line.
type DocLine struct {
	Raw       string // full comment token text, e.g. "--- text"
	Text      string // text after `---` (one optional leading space removed)
	RawStart  int    // flat offset of Raw
	RawEnd    int
	TextStart int // flat offset of Text
}

// DocTag is one parsed `---@name args` annotation line.
type DocTag struct {
	Name       string // without '@'
	Args       string
	Raw        string // original line text (after ---)
	Line       int    // index in DocBlock.Lines, or -1 when parsed standalone
	Offset     int    // flat offset of '@'
	ArgsOffset int    // flat offset of Args
	LineStart  int    // flat offset of the comment token start
	LineEnd    int    // flat offset just past the comment token end
}

// DocBlock is a contiguous block of `---` doc comments.
type DocBlock struct {
	Lines []DocLine
	Tags  []DocTag
	Prose []string
	Raw   string
	Span  source.Span
}

// NewDocLine builds a DocLine from a raw lexer line-comment token.
func NewDocLine(raw string, start int) DocLine {
	text := raw
	offset := 0
	if strings.HasPrefix(text, "---") {
		text = text[3:]
		offset = 3
	} else if strings.HasPrefix(text, "--") {
		text = text[2:]
		offset = 2
	}
	if strings.HasPrefix(text, " ") {
		text = text[1:]
		offset++
	}
	return DocLine{
		Raw: raw, Text: text,
		RawStart: start, RawEnd: start + len(raw),
		TextStart: start + offset,
	}
}

// ParseDocText parses one standalone doc-comment line block from raw lines.
func ParseDocText(lines []string, span source.Span) *DocBlock {
	dl := make([]DocLine, 0, len(lines))
	for _, line := range lines {
		dl = append(dl, NewDocLine(line, 0))
	}
	return ParseDocLines(dl, span)
}

// ParseDocLines parses a contiguous block of doc-comment lines.
func ParseDocLines(lines []DocLine, span source.Span) *DocBlock {
	b := &DocBlock{Lines: append([]DocLine(nil), lines...), Span: span}
	rawLines := make([]string, 0, len(lines))
	for i, line := range lines {
		rawLines = append(rawLines, line.Raw)
		text := line.Text
		trimmedLeft := strings.TrimLeft(text, " \t")
		if strings.HasPrefix(trimmedLeft, "@") {
			atIdx := len(text) - len(trimmedLeft)
			nameStart := atIdx + 1
			for nameStart < len(text) && (text[nameStart] == ' ' || text[nameStart] == '\t') {
				nameStart++
			}
			nameEnd := nameStart
			for nameEnd < len(text) && text[nameEnd] != ' ' && text[nameEnd] != '\t' {
				nameEnd++
			}
			name := text[nameStart:nameEnd]
			argsStart := nameEnd
			for argsStart < len(text) && (text[argsStart] == ' ' || text[argsStart] == '\t') {
				argsStart++
			}
			args := strings.TrimRight(text[argsStart:], " \t")
			b.Tags = append(b.Tags, DocTag{
				Name: name, Args: args, Raw: text, Line: i,
				Offset:     line.TextStart + atIdx,
				ArgsOffset: line.TextStart + argsStart,
				LineStart:  line.RawStart,
				LineEnd:    line.RawEnd,
			})
			continue
		}
		b.Prose = append(b.Prose, strings.TrimSpace(text))
	}
	b.Raw = strings.Join(rawLines, "\n")
	return b
}

// Summary returns the prose text joined into a single paragraph.
func (b *DocBlock) Summary() string {
	if b == nil {
		return ""
	}
	var parts []string
	for _, p := range b.Prose {
		p = strings.TrimSpace(p)
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " ")
}

// Tag returns the first tag with the given name.
func (b *DocBlock) Tag(name string) (DocTag, bool) {
	if b == nil {
		return DocTag{}, false
	}
	for _, tag := range b.Tags {
		if tag.Name == name {
			return tag, true
		}
	}
	return DocTag{}, false
}

// TagsNamed returns all tags with the given name in order.
func (b *DocBlock) TagsNamed(name string) []DocTag {
	if b == nil {
		return nil
	}
	var out []DocTag
	for _, tag := range b.Tags {
		if tag.Name == name {
			out = append(out, tag)
		}
	}
	return out
}

// ParamAnnotation is a parsed @param tag.
type ParamAnnotation struct {
	Name        string
	Optional    bool
	Vararg      bool
	Type        *TypeExpr
	TypeText    string
	Description string
}

// ReturnAnnotation is a parsed @return tag.
type ReturnAnnotation struct {
	Type        *TypeExpr
	TypeText    string
	Description string
	Variadic    bool
}

// FieldAnnotation is a parsed @field tag. Indexer is true for `[Key] Type`
// indexer fields; Name is empty for indexers.
type FieldAnnotation struct {
	Name        string
	Optional    bool
	Indexer     bool
	Key         *TypeExpr
	KeyText     string
	Type        *TypeExpr
	TypeText    string
	Description string
}

// ClassAnnotation is a parsed @class tag.
type ClassAnnotation struct {
	Name        string
	Parent      string
	Generics    []string
	GenericDefs []GenericParam
}

// AliasAnnotation is a parsed @alias tag.
type AliasAnnotation struct {
	Name     string
	Type     *TypeExpr
	TypeText string
}

// EnumAnnotation is a parsed @enum tag.
type EnumAnnotation struct {
	Name          string
	ValueType     *TypeExpr
	ValueTypeText string
}

// GenericParam is one type parameter declared by @generic.
type GenericParam struct {
	Name            string
	NameStart       int // offset within the tag args payload
	NameEnd         int
	Constraint      *TypeExpr
	ConstraintText  string
	ConstraintStart int // offset within the tag args payload
}

// CastAnnotation is a parsed @cast directive.
type CastAnnotation struct {
	Name     string
	Type     *TypeExpr
	TypeText string
}

// DiagnosticDirective is a parsed ---@diagnostic directive.
type DiagnosticDirective struct {
	Kind  string // disable, enable, disable-next-line, disable-line
	All   bool
	Codes []string
}

var diagnosticKindsOrder = []string{
	"disable", "enable", "disable-next-line", "disable-line",
}

var diagnosticKinds = func() map[string]bool {
	out := make(map[string]bool, len(diagnosticKindsOrder))
	for _, kind := range diagnosticKindsOrder {
		out[kind] = true
	}
	return out
}()

// DiagnosticKinds returns supported @diagnostic directive kinds in canonical
// order.
func DiagnosticKinds() []string {
	return append([]string(nil), diagnosticKindsOrder...)
}

// ParseParamTag parses `name[?] type [description]` (also accepts `[name]`).
func ParseParamTag(tag DocTag) (ParamAnnotation, error) {
	name, optional, rest, err := parseNameAndRest(tag.Args)
	if err != nil {
		return ParamAnnotation{}, fmt.Errorf("@param: %w", err)
	}
	typ, desc, err := ParseTypePrefix(rest)
	if err != nil {
		return ParamAnnotation{}, fmt.Errorf("@param %s: %w", name, err)
	}
	return ParamAnnotation{
		Name: name, Optional: optional, Vararg: name == "...",
		Type: typ, TypeText: typ.Raw, Description: desc,
	}, nil
}

// ParseReturnTag parses `type [description]` (a leading `...` marks variadic).
func ParseReturnTag(tag DocTag) (ReturnAnnotation, error) {
	args := strings.TrimSpace(tag.Args)
	variadic := false
	if strings.HasPrefix(args, "...") {
		variadic = true
		args = strings.TrimSpace(strings.TrimPrefix(args, "..."))
	}
	typ, desc, err := ParseTypePrefix(args)
	if err != nil {
		return ReturnAnnotation{}, fmt.Errorf("@return: %w", err)
	}
	return ReturnAnnotation{Type: typ, TypeText: typ.Raw, Description: desc, Variadic: variadic}, nil
}

// ParseFieldTag parses `[visibility] name[?] type [description]` or
// `[Key] type [description]`.
func ParseFieldTag(tag DocTag) (FieldAnnotation, error) {
	args := strings.TrimSpace(tag.Args)
	// Visibility tags are accepted for compatibility but tolerate the common
	// LuaLS prefixes when present.
	if sp := strings.IndexAny(args, " \t"); sp > 0 {
		first := args[:sp]
		switch first {
		case "public", "private", "protected", "package":
			args = strings.TrimSpace(args[sp:])
		}
	}
	if strings.HasPrefix(args, "[") {
		// Indexer field: [Key] type. Find the matching ']' accounting for
		// nested brackets in union/table key types.
		close := -1
		depth := 0
		for i := 0; i < len(args); i++ {
			if args[i] == '"' || args[i] == '\'' {
				i = skipQuotedLiteral(args, i) - 1
				continue
			}
			switch args[i] {
			case '[':
				depth++
			case ']':
				depth--
				if depth == 0 {
					close = i
				}
			}
			if close >= 0 {
				break
			}
		}
		if close < 0 {
			return FieldAnnotation{}, fmt.Errorf("@field: unterminated indexer key")
		}
		keyText := strings.TrimSpace(args[1:close])
		rest := strings.TrimSpace(args[close+1:])
		rest = strings.TrimPrefix(rest, ":")
		rest = strings.TrimSpace(rest)
		key, err := ParseType(keyText)
		if err != nil {
			return FieldAnnotation{}, fmt.Errorf("@field indexer: %w", err)
		}
		typ, desc, err := ParseTypePrefix(rest)
		if err != nil {
			return FieldAnnotation{}, fmt.Errorf("@field indexer: %w", err)
		}
		return FieldAnnotation{
			Indexer: true, Key: key, KeyText: key.Raw, Type: typ, TypeText: typ.Raw, Description: desc,
		}, nil
	}
	name, optional, rest, err := parseNameAndRest(args)
	if err != nil {
		return FieldAnnotation{}, fmt.Errorf("@field: %w", err)
	}
	typ, desc, err := ParseTypePrefix(rest)
	if err != nil {
		return FieldAnnotation{}, fmt.Errorf("@field %s: %w", name, err)
	}
	return FieldAnnotation{Name: name, Optional: optional, Type: typ, TypeText: typ.Raw, Description: desc}, nil
}

// ParseClassTag parses `Name[<Generics>][: Parent]`, tolerating spaces
// around the colon and generic parameters/constraints on the class name.
func ParseClassTag(tag DocTag) (ClassAnnotation, error) {
	s := strings.TrimSpace(tag.Args)
	if s == "" {
		return ClassAnnotation{}, fmt.Errorf("@class: missing class name")
	}
	i := 0
	for i < len(s) && s[i] != ' ' && s[i] != '\t' && s[i] != ':' && s[i] != '<' {
		i++
	}
	name := s[:i]
	if name == "" {
		return ClassAnnotation{}, fmt.Errorf("@class: missing class name")
	}
	j := i
	var generics []string
	var genericDefs []GenericParam
	if j < len(s) && s[j] == '<' {
		depth := 0
		genStart := j + 1
		closed := false
		for ; j < len(s); j++ {
			if s[j] == '"' || s[j] == '\'' {
				j = skipQuotedLiteral(s, j) - 1
				continue
			}
			switch s[j] {
			case '<':
				depth++
			case '>':
				depth--
				if depth == 0 {
					rawInner := s[genStart:j]
					inner := strings.TrimSpace(rawInner)
					if inner == "" {
						return ClassAnnotation{}, fmt.Errorf("@class %s: empty generic parameter list", name)
					}
					innerBase := genStart + strings.Index(rawInner, inner)
					for _, bounds := range splitGenericParamParts(inner) {
						partOffset := innerBase + bounds[0]
						rawPart := inner[bounds[0]:bounds[1]]
						lead := len(rawPart) - len(strings.TrimLeft(rawPart, " \t"))
						gp := strings.TrimSpace(rawPart)
						if gp == "" {
							return ClassAnnotation{}, fmt.Errorf("@class %s: empty generic parameter", name)
						}
						gpName := gp
						var constraint *TypeExpr
						constraintStart := 0
						if colon := topLevelColon(gp); colon >= 0 {
							gpName = strings.TrimSpace(gp[:colon])
							restRaw := gp[colon+1:]
							restLead := len(restRaw) - len(strings.TrimLeft(restRaw, " \t"))
							ctext := strings.TrimSpace(restRaw)
							if gpName == "" || ctext == "" {
								return ClassAnnotation{}, fmt.Errorf("@class %s: malformed generic constraint", name)
							}
							typ, err := ParseType(ctext)
							if err != nil {
								return ClassAnnotation{}, fmt.Errorf("@class %s generic %s: %w", name, gpName, err)
							}
							constraint = typ
							constraintStart = partOffset + lead + colon + 1 + restLead
						}
						if !isGenericParamName(gpName) {
							return ClassAnnotation{}, fmt.Errorf("@class %s: invalid generic parameter name %q", name, gpName)
						}
						generics = append(generics, gpName)
						nameStart := partOffset + lead + strings.Index(gp, gpName)
						genericDefs = append(genericDefs, GenericParam{
							Name: gpName, NameStart: nameStart, NameEnd: nameStart + len(gpName),
							Constraint: constraint, ConstraintText: constraintText(constraint), ConstraintStart: constraintStart,
						})
					}
					j++
					closed = true
					goto genericDone
				}
			}
		}
	genericDone:
		if !closed {
			return ClassAnnotation{}, fmt.Errorf("@class %s: unterminated generic parameter list", name)
		}
	}
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	parent := ""
	if j < len(s) && s[j] == ':' {
		j++
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
		k := j
		for k < len(s) && s[k] != ' ' && s[k] != '\t' {
			k++
		}
		parent = s[j:k]
		if parent == "" {
			return ClassAnnotation{}, fmt.Errorf("@class %s: missing parent after ':'", name)
		}
		j = k
	}
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	if j < len(s) {
		return ClassAnnotation{}, fmt.Errorf("@class %s: unexpected trailing text %q", name, s[j:])
	}
	return ClassAnnotation{Name: name, Parent: parent, Generics: generics, GenericDefs: genericDefs}, nil
}

func splitTopLevelCommas(s string) []string {
	parts := splitTopLevelCommaParts(s)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, s[p[0]:p[1]])
	}
	return out
}

func splitTopLevelCommaParts(s string) [][2]int {
	var out [][2]int
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '"' || s[i] == '\'' {
			i = skipQuotedLiteral(s, i) - 1
			continue
		}
		switch s[i] {
		case '<', '{', '(', '[':
			depth++
		case '>', '}', ')', ']':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, [2]int{start, i})
				start = i + 1
			}
		}
	}
	out = append(out, [2]int{start, len(s)})
	return out
}

// splitGenericParamParts splits comma-separated generic parameters while
// keeping a function-type constraint's top-level return-list commas attached
// to the constraint (e.g. `T: fun(): number, string`).
func splitGenericParamParts(s string) [][2]int {
	ranges := splitTopLevelCommaParts(s)
	var out [][2]int
	for i := 0; i < len(ranges); i++ {
		start, end := ranges[i][0], ranges[i][1]
		if genericPartConstraintStartsFunction(s[start:end]) {
			for i+1 < len(ranges) {
				nextPart := s[ranges[i+1][0]:ranges[i+1][1]]
				if looksLikeBareGenericParam(nextPart) {
					break
				}
				candEnd := ranges[i+1][1]
				if genericPartFunctionConstraintParses(s[start:candEnd]) {
					end = candEnd
					i++
					continue
				}
				break
			}
		}
		out = append(out, [2]int{start, end})
	}
	return out
}

func looksLikeBareGenericParam(part string) bool {
	t := strings.TrimSpace(part)
	if t == "" || topLevelColon(t) >= 0 || !isGenericParamName(t) {
		return false
	}
	// A short all-uppercase identifier (T, U, K, V, T1) after a function
	// constraint's return list is a new generic parameter rather than a
	// return type continuation. Longer PascalCase names remain return types.
	if len(t) > 2 {
		return false
	}
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c >= 'a' && c <= 'z' {
			return false
		}
	}
	return true
}

func genericPartConstraintStartsFunction(part string) bool {
	colon := topLevelColon(part)
	if colon < 0 {
		return false
	}
	c := strings.TrimSpace(part[colon+1:])
	return strings.HasPrefix(c, "fun") || strings.HasPrefix(c, "function")
}

func genericPartFunctionConstraintParses(part string) bool {
	colon := topLevelColon(part)
	if colon < 0 {
		return false
	}
	c := strings.TrimSpace(part[colon+1:])
	if c == "" {
		return false
	}
	_, err := ParseType(c)
	return err == nil
}

func topLevelColon(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '"' || s[i] == '\'' {
			i = skipQuotedLiteral(s, i) - 1
			continue
		}
		switch s[i] {
		case '<', '{', '(', '[':
			depth++
		case '>', '}', ')', ']':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func skipQuotedLiteral(s string, i int) int {
	if i < 0 || i >= len(s) || (s[i] != '"' && s[i] != '\'') {
		return i
	}
	quote := s[i]
	i++
	for i < len(s) {
		if s[i] == '\\' {
			i += 2
			continue
		}
		if s[i] == quote {
			return i + 1
		}
		i++
	}
	return len(s)
}

func isGenericParamName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		if i == 0 {
			if !isTypeIdentStart(name[i]) {
				return false
			}
		} else if !isTypeIdentContinue(name[i]) {
			return false
		}
	}
	return true
}

func constraintText(t *TypeExpr) string {
	if t == nil {
		return ""
	}
	return t.Raw
}

func ParseAliasTag(tag DocTag) (AliasAnnotation, error) {
	args := strings.TrimSpace(tag.Args)
	if args == "" {
		return AliasAnnotation{}, fmt.Errorf("@alias: missing alias name")
	}
	sp := strings.IndexAny(args, " \t")
	if sp < 0 {
		return AliasAnnotation{}, fmt.Errorf("@alias %s: missing type", args)
	}
	name := args[:sp]
	rest := strings.TrimSpace(args[sp:])
	typ, err := ParseType(rest)
	if err != nil {
		return AliasAnnotation{}, fmt.Errorf("@alias %s: %w", name, err)
	}
	return AliasAnnotation{Name: name, Type: typ, TypeText: typ.Raw}, nil
}

// ParseEnumTag parses `Name[ Type]`.
func ParseEnumTag(tag DocTag) (EnumAnnotation, error) {
	args := strings.TrimSpace(tag.Args)
	if args == "" {
		return EnumAnnotation{}, fmt.Errorf("@enum: missing enum name")
	}
	name := args
	rest := ""
	if sp := strings.IndexAny(args, " \t"); sp >= 0 {
		name = args[:sp]
		rest = strings.TrimSpace(args[sp:])
	}
	if name == "" {
		return EnumAnnotation{}, fmt.Errorf("@enum: missing enum name")
	}
	ann := EnumAnnotation{Name: name}
	if rest != "" {
		typ, err := ParseType(rest)
		if err != nil {
			return EnumAnnotation{}, fmt.Errorf("@enum %s: %w", name, err)
		}
		ann.ValueType = typ
		ann.ValueTypeText = typ.Raw
	}
	return ann, nil
}

// ParseVarargTag parses `Type [description]` for @vararg.
func ParseVarargTag(tag DocTag) (ParamAnnotation, error) {
	typ, desc, err := ParseTypePrefix(tag.Args)
	if err != nil {
		return ParamAnnotation{}, fmt.Errorf("@vararg: %w", err)
	}
	return ParamAnnotation{
		Name: "...", Vararg: true, Type: typ, TypeText: typ.Raw, Description: desc,
	}, nil
}

// ParseGenericTag parses one or more comma-separated type parameters with
// optional `: Constraint` upper bounds.
func ParseGenericTag(tag DocTag) ([]GenericParam, error) {
	s := strings.TrimSpace(tag.Args)
	if s == "" {
		return nil, fmt.Errorf("@generic: missing type parameter")
	}
	var out []GenericParam
	// Split on commas at top level (constraints can contain table/function
	// types with commas).
	depth := 0
	start := 0
	flush := func(partStart int, rawPart string) error {
		lead := len(rawPart) - len(strings.TrimLeft(rawPart, " \t"))
		part := strings.TrimSpace(rawPart)
		if part == "" {
			return fmt.Errorf("@generic: empty type parameter")
		}
		gp := GenericParam{}
		colon := -1
		d := 0
		for i := 0; i < len(part); i++ {
			if part[i] == '"' || part[i] == '\'' {
				i = skipQuotedLiteral(part, i) - 1
				continue
			}
			switch part[i] {
			case '{', '(', '<', '[':
				d++
			case '}', ')', '>', ']':
				if d > 0 {
					d--
				}
			case ':':
				if d == 0 && colon < 0 {
					colon = i
				}
			}
		}
		if colon >= 0 {
			gp.Name = strings.TrimSpace(part[:colon])
			restRaw := part[colon+1:]
			restLead := len(restRaw) - len(strings.TrimLeft(restRaw, " \t"))
			rest := strings.TrimSpace(restRaw)
			if rest == "" {
				return fmt.Errorf("@generic %s: missing constraint type", gp.Name)
			}
			typ, err := ParseType(rest)
			if err != nil {
				return fmt.Errorf("@generic %s: %w", gp.Name, err)
			}
			gp.Constraint = typ
			gp.ConstraintText = typ.Raw
			gp.ConstraintStart = partStart + lead + colon + 1 + restLead
		} else {
			gp.Name = part
		}
		if gp.Name == "" {
			return fmt.Errorf("@generic: missing type parameter name")
		}
		if !isGenericParamName(gp.Name) {
			return fmt.Errorf("@generic: invalid type parameter name %q", gp.Name)
		}
		gp.NameStart = partStart + lead + strings.Index(part, gp.Name)
		gp.NameEnd = gp.NameStart + len(gp.Name)
		out = append(out, gp)
		return nil
	}
	_ = depth
	for _, bounds := range splitGenericParamParts(s) {
		if err := flush(bounds[0], s[bounds[0]:bounds[1]]); err != nil {
			return nil, err
		}
	}
	_ = start
	return out, nil
}

// ParseCastTag parses `name Type`.
func ParseCastTag(tag DocTag) (CastAnnotation, error) {
	args := strings.TrimSpace(tag.Args)
	if args == "" {
		return CastAnnotation{}, fmt.Errorf("@cast: missing variable name")
	}
	sp := strings.IndexAny(args, " \t")
	if sp < 0 {
		return CastAnnotation{}, fmt.Errorf("@cast %s: missing type", args)
	}
	name := args[:sp]
	rest := strings.TrimSpace(args[sp:])
	typ, err := ParseType(rest)
	if err != nil {
		return CastAnnotation{}, fmt.Errorf("@cast %s: %w", name, err)
	}
	return CastAnnotation{Name: name, Type: typ, TypeText: typ.Raw}, nil
}

// ParseDiagnosticTag parses a `---@diagnostic` directive payload.
func ParseDiagnosticTag(tag DocTag) (DiagnosticDirective, error) {
	args := strings.TrimSpace(tag.Args)
	if args == "" {
		return DiagnosticDirective{}, fmt.Errorf("@diagnostic: missing directive")
	}
	colon := strings.IndexByte(args, ':')
	if colon < 0 {
		return DiagnosticDirective{}, fmt.Errorf("@diagnostic: expected '<kind>: <codes>'")
	}
	kind := strings.TrimSpace(args[:colon])
	if !diagnosticKinds[kind] {
		return DiagnosticDirective{}, fmt.Errorf("@diagnostic: unknown directive %q", kind)
	}
	rest := strings.TrimSpace(args[colon+1:])
	if rest == "" {
		return DiagnosticDirective{}, fmt.Errorf("@diagnostic %s: missing diagnostic codes", kind)
	}
	directive := DiagnosticDirective{Kind: kind}
	if rest == "all" {
		directive.All = true
		return directive, nil
	}
	for _, raw := range strings.Split(rest, ",") {
		code := strings.TrimSpace(raw)
		if code == "" {
			return DiagnosticDirective{}, fmt.Errorf("@diagnostic %s: empty diagnostic code", kind)
		}
		if code == "all" {
			if strings.TrimSpace(rest) != "all" {
				return DiagnosticDirective{}, fmt.Errorf("@diagnostic %s: 'all' cannot be combined with codes", kind)
			}
			directive.All = true
			continue
		}
		for i := 0; i < len(code); i++ {
			c := code[i]
			if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
				return DiagnosticDirective{}, fmt.Errorf("@diagnostic: invalid diagnostic code %q", code)
			}
		}
		directive.Codes = append(directive.Codes, code)
	}
	if !directive.All && len(directive.Codes) == 0 {
		return DiagnosticDirective{}, fmt.Errorf("@diagnostic %s: missing diagnostic codes", kind)
	}
	return directive, nil
}

// ParseDeprecatedTag validates an @deprecated tag and returns its message.
func ParseDeprecatedTag(tag DocTag) (string, error) {
	args := strings.TrimSpace(tag.Args)
	if strings.ContainsAny(args, "\n\r") {
		return "", fmt.Errorf("@deprecated: invalid newline")
	}
	return args, nil
}

// ParseOverloadTag parses a `fun(...): ...` function type.
func ParseOverloadTag(tag DocTag) (*TypeExpr, error) {
	typ, err := ParseType(tag.Args)
	if err != nil {
		return nil, fmt.Errorf("@overload: %w", err)
	}
	if typ.Kind != TypeFunction {
		return nil, fmt.Errorf("@overload: expected function type, got %s", typ.Kind)
	}
	return typ, nil
}

// ParseTypeTag parses a @type expression.
func ParseTypeTag(tag DocTag) (*TypeExpr, error) {
	typ, rest, err := ParseTypePrefix(tag.Args)
	if err != nil {
		return nil, fmt.Errorf("@type: %w", err)
	}
	if rest != "" {
		return nil, fmt.Errorf("@type: unexpected trailing text %q", rest)
	}
	return typ, nil
}

func parseNameAndRest(args string) (name string, optional bool, rest string, err error) {
	s := strings.TrimSpace(args)
	if s == "" {
		return "", false, "", fmt.Errorf("missing name")
	}
	if s[0] == '[' {
		close := strings.IndexByte(s, ']')
		if close < 0 {
			return "", false, "", fmt.Errorf("unterminated optional parameter name")
		}
		name = strings.TrimSpace(s[1:close])
		optional = true
		rest = strings.TrimSpace(s[close+1:])
	} else {
		sp := strings.IndexAny(s, " \t")
		if sp < 0 {
			return "", false, "", fmt.Errorf("missing type after name %q", s)
		}
		name = s[:sp]
		rest = strings.TrimSpace(s[sp:])
	}
	if strings.HasSuffix(name, "?") {
		optional = true
		name = strings.TrimSuffix(name, "?")
	}
	if name == "" {
		return "", false, "", fmt.Errorf("missing name")
	}
	return name, optional, rest, nil
}
