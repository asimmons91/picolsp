package types

import (
	"strings"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

// DocInfo is the parsed/validated annotation content of one doc-comment block.
type DocInfo struct {
	Doc            *luacats.DocBlock
	Span           source.Span
	Attached       bool
	HasType        bool
	TypeExpr       *luacats.TypeExpr
	TypeText       string
	TypeSpan       source.Span
	Classes        []luacats.ClassAnnotation
	ClassFields    [][]FieldSpec
	ClassSpans     []source.Span
	Aliases        []luacats.AliasAnnotation
	AliasSpans     []source.Span
	Enums          []luacats.EnumAnnotation
	EnumFields     [][]FieldSpec
	EnumSpans      []source.Span
	Fields         []FieldSpec
	Params         []ParamSpec
	Vararg         *luacats.ParamAnnotation
	VarargSpan     source.Span
	Returns        []ReturnSpec
	Overloads      []*luacats.TypeExpr
	OverloadSpans  []source.Span
	Generics       []luacats.GenericParam
	GenericSpans   []source.Span
	Casts          []CastSpec
	Directives     []DirectiveSpec
	Deprecated     bool
	DeprecatedText string
	Meta           bool
	Malformed      []AnnotationDiagnostic
}

// FieldSpec carries a parsed @field annotation with its origin span.
type FieldSpec struct {
	Ann  luacats.FieldAnnotation
	Span source.Span
	Tag  luacats.DocTag
}

// ParamSpec carries a parsed @param annotation with its origin span.
type ParamSpec struct {
	Ann  luacats.ParamAnnotation
	Span source.Span
	Tag  luacats.DocTag
}

// ReturnSpec carries a parsed @return annotation with its origin span.
type ReturnSpec struct {
	Ann  luacats.ReturnAnnotation
	Span source.Span
	Tag  luacats.DocTag
}

// DirectiveSpec carries a parsed ---@diagnostic directive and position.
type DirectiveSpec struct {
	Dir    luacats.DiagnosticDirective
	Offset int // flat offset of the directive line's comment start
	Span   source.Span
	URI    string
	Line   int
}

// CastSpec carries a parsed @cast directive and position.
type CastSpec struct {
	Ann    luacats.CastAnnotation
	Offset int
	Span   source.Span
}

// AnnotationDiagnostic is a diagnostic produced while parsing annotations, in
// flat coordinates for unit content or origin coordinates for meta files.
type AnnotationDiagnostic struct {
	Code    string
	Message string
	Span    source.Span
}

func tagSpan(tag luacats.DocTag) source.Span {
	if tag.LineEnd > tag.LineStart {
		return source.Span{Start: tag.LineStart, End: tag.LineEnd}
	}
	start := tag.Offset
	if start < 0 {
		start = 0
	}
	return source.Span{Start: start, End: start + len(tag.Raw) + 3}
}

// ParseDocInfo validates and parses all recognized annotations in a doc block.
// Unknown tags remain comments and are ignored.
func ParseDocInfo(doc *luacats.DocBlock, attached bool) *DocInfo {
	info := &DocInfo{Doc: doc, Attached: attached}
	if doc == nil {
		return info
	}
	info.Span = doc.Span
	malformed := func(tag luacats.DocTag, err error) {
		info.Malformed = append(info.Malformed, AnnotationDiagnostic{
			Code: "malformed-annotation", Message: "Malformed @" + tag.Name + " annotation: " + err.Error(), Span: tagSpan(tag),
		})
	}
	type declPos struct {
		kind string
		idx  int
	}
	var typeOrder []declPos
	var fieldBeforeType []int
	for _, tag := range doc.Tags {
		switch tag.Name {
		case "class":
			ann, err := luacats.ParseClassTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			info.Classes = append(info.Classes, ann)
			info.ClassFields = append(info.ClassFields, nil)
			info.ClassSpans = append(info.ClassSpans, tagSpan(tag))
			typeOrder = append(typeOrder, declPos{kind: "class", idx: len(info.Classes) - 1})
		case "alias":
			ann, err := luacats.ParseAliasTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			info.Aliases = append(info.Aliases, ann)
			info.AliasSpans = append(info.AliasSpans, tagSpan(tag))
		case "enum":
			ann, err := luacats.ParseEnumTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			info.Enums = append(info.Enums, ann)
			info.EnumFields = append(info.EnumFields, nil)
			info.EnumSpans = append(info.EnumSpans, tagSpan(tag))
			typeOrder = append(typeOrder, declPos{kind: "enum", idx: len(info.Enums) - 1})
		case "field":
			ann, err := luacats.ParseFieldTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			spec := FieldSpec{Ann: ann, Span: tagSpan(tag), Tag: tag}
			info.Fields = append(info.Fields, spec)
			fieldBeforeType = append(fieldBeforeType, len(typeOrder))
		case "type":
			expr, err := luacats.ParseTypeTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			if info.HasType {
				malformed(tag, errDuplicateTag("type"))
				continue
			}
			info.HasType = true
			info.TypeExpr = expr
			info.TypeText = expr.Raw
			info.TypeSpan = tagSpan(tag)
		case "param":
			ann, err := luacats.ParseParamTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			info.Params = append(info.Params, ParamSpec{Ann: ann, Span: tagSpan(tag), Tag: tag})
		case "return":
			ann, err := luacats.ParseReturnTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			info.Returns = append(info.Returns, ReturnSpec{Ann: ann, Span: tagSpan(tag), Tag: tag})
		case "vararg":
			ann, err := luacats.ParseVarargTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			if info.Vararg != nil {
				malformed(tag, errDuplicateTag("vararg"))
				continue
			}
			info.Vararg = &ann
			info.VarargSpan = tagSpan(tag)
		case "overload":
			expr, err := luacats.ParseOverloadTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			info.Overloads = append(info.Overloads, expr)
			info.OverloadSpans = append(info.OverloadSpans, tagSpan(tag))
		case "generic":
			gps, err := luacats.ParseGenericTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			info.Generics = append(info.Generics, gps...)
			for range gps {
				info.GenericSpans = append(info.GenericSpans, tagSpan(tag))
			}
		case "cast":
			ann, err := luacats.ParseCastTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			info.Casts = append(info.Casts, CastSpec{
				Ann: ann, Offset: tag.Offset, Span: tagSpan(tag),
			})
		case "diagnostic":
			dir, err := luacats.ParseDiagnosticTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			offset := tag.Offset
			if tag.LineStart > 0 || tag.LineEnd > 0 {
				offset = tag.LineStart
			}
			info.Directives = append(info.Directives, DirectiveSpec{
				Dir: dir, Offset: offset, Span: tagSpan(tag),
			})
		case "deprecated":
			text, err := luacats.ParseDeprecatedTag(tag)
			if err != nil {
				malformed(tag, err)
				continue
			}
			info.Deprecated = true
			info.DeprecatedText = text
		case "meta":
			info.Meta = true
		default:
			// Unknown/deferred tags are preserved comments and silently ignored.
		}
	}
	// Attach @field tags order-independently to the class/enum in this block:
	// fields follow the most recent type declaration, or lead the first one
	// when they appear before @class/@enum.
	for fi, spec := range info.Fields {
		if fi >= len(fieldBeforeType) || len(typeOrder) == 0 {
			continue
		}
		before := fieldBeforeType[fi]
		target := declPos{}
		if before > 0 && before <= len(typeOrder) {
			target = typeOrder[before-1]
		} else {
			target = typeOrder[0]
		}
		switch target.kind {
		case "class":
			if target.idx >= 0 && target.idx < len(info.ClassFields) {
				info.ClassFields[target.idx] = append(info.ClassFields[target.idx], spec)
			}
		case "enum":
			if target.idx >= 0 && target.idx < len(info.EnumFields) {
				info.EnumFields[target.idx] = append(info.EnumFields[target.idx], spec)
			}
		}
	}
	return info
}

type tagErr string

func (e tagErr) Error() string { return string(e) }

func errDuplicateTag(name string) error {
	return tagErr("duplicate @" + name + " annotation")
}

// ScanDocBlocks scans a parser tree for contiguous `---` doc blocks and maps
// each block to the first non-trivia token index of the following line when
// immediately attached (no blank line / non-doc comment). It also returns all
// doc blocks in source order, including standalone ones.
func ScanDocBlocks(tree *parser.Tree) (attached map[int]*luacats.DocBlock, all []*luacats.DocBlock, infos map[int]*DocInfo, allInfos []*DocInfo) {
	attached = map[int]*luacats.DocBlock{}
	infos = map[int]*DocInfo{}
	if tree == nil {
		return
	}
	tokens := tree.Tokens
	for i := 0; i < len(tokens); {
		tok := tokens[i]
		if tok.Kind != lexer.TokenLineComment || !tok.Doc {
			i++
			continue
		}
		if !docCommentStartsLine(tokens, i) {
			// A trailing doc comment on a code line is not attached to the next
			// declaration, but standalone directives such as disable-line still
			// apply to its own line.
			lines := []luacats.DocLine{luacats.NewDocLine(tok.Text, tok.Span.Start)}
			doc := luacats.ParseDocLines(lines, tok.Span)
			info := ParseDocInfo(doc, false)
			all = append(all, doc)
			allInfos = append(allInfos, info)
			i++
			continue
		}
		lines := []luacats.DocLine{luacats.NewDocLine(tok.Text, tok.Span.Start)}
		lastIdx := i
		for {
			j := lastIdx + 1
			if j >= len(tokens) || tokens[j].Kind != lexer.TokenNewline {
				break
			}
			j++
			for j < len(tokens) && tokens[j].Kind == lexer.TokenWhitespace {
				j++
			}
			if j < len(tokens) && tokens[j].Kind == lexer.TokenLineComment && tokens[j].Doc {
				lines = append(lines, luacats.NewDocLine(tokens[j].Text, tokens[j].Span.Start))
				lastIdx = j
				continue
			}
			break
		}
		span := source.Span{Start: tokens[i].Span.Start, End: tokens[lastIdx].Span.End}
		doc := luacats.ParseDocLines(lines, span)
		j := lastIdx + 1
		// Only an immediate newline followed by a non-trivia token on the next
		// line attaches. Blank lines (another newline) and `--` comments break
		// the block.
		attachIdx := -1
		if j < len(tokens) && tokens[j].Kind == lexer.TokenNewline {
			k := j + 1
			for k < len(tokens) && tokens[k].Kind == lexer.TokenWhitespace {
				k++
			}
			if k < len(tokens) && !tokens[k].Kind.IsTrivia() {
				attachIdx = k
			}
		}
		all = append(all, doc)
		info := ParseDocInfo(doc, attachIdx >= 0)
		allInfos = append(allInfos, info)
		if attachIdx >= 0 {
			attached[attachIdx] = doc
			infos[attachIdx] = info
		}
		i = lastIdx + 1
	}
	return
}

func docCommentStartsLine(tokens []lexer.Token, i int) bool {
	for j := i - 1; j >= 0; j-- {
		switch tokens[j].Kind {
		case lexer.TokenWhitespace:
			continue
		case lexer.TokenNewline:
			return true
		default:
			return false
		}
	}
	return true
}

// DocForNode returns the (already parsed) DocInfo attached to n's first token.
func DocForNode(tree *parser.Tree, infos map[int]*luacats.DocBlock, docInfos map[int]*DocInfo, n *parser.Node) *DocInfo {
	idx := FirstTokenIdx(tree, n)
	if idx < 0 {
		return nil
	}
	if info, ok := docInfos[idx]; ok {
		return info
	}
	if doc, ok := infos[idx]; ok {
		info := ParseDocInfo(doc, true)
		docInfos[idx] = info
		return info
	}
	return nil
}

// DocForTokenIdx returns attached DocInfo for a token index.
func DocForTokenIdx(tree *parser.Tree, infos map[int]*luacats.DocBlock, docInfos map[int]*DocInfo, idx int) *DocInfo {
	if idx < 0 {
		return nil
	}
	if info, ok := docInfos[idx]; ok {
		return info
	}
	if doc, ok := infos[idx]; ok {
		info := ParseDocInfo(doc, true)
		docInfos[idx] = info
		return info
	}
	return nil
}

// FirstTokenIdx returns the first direct/descendant token index of n.
func FirstTokenIdx(tree *parser.Tree, n *parser.Node) int {
	if n == nil {
		return -1
	}
	for _, part := range n.Parts {
		if part.Node != nil {
			if idx := FirstTokenIdx(tree, part.Node); idx >= 0 {
				return idx
			}
			continue
		}
		if part.Token >= 0 {
			return part.Token
		}
	}
	return -1
}

// TokenText returns token i's text.
func TokenText(tree *parser.Tree, idx int) string {
	if tree == nil || idx < 0 || idx >= len(tree.Tokens) {
		return ""
	}
	return tree.Tokens[idx].Text
}

// NormalizeAnnotationName trims whitespace around a tag payload token.
func NormalizeAnnotationName(s string) string { return strings.TrimSpace(s) }
