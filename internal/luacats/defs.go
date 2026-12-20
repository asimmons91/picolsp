package luacats

import (
	"fmt"
	"strings"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

// DefKind classifies an entry in a LuaCATS definition file.
type DefKind string

const (
	DefFunction DefKind = "function"
	DefMethod   DefKind = "method"
	DefAlias    DefKind = "alias"
	DefClass    DefKind = "class"
	DefEnum     DefKind = "enum"
)

// Definition is one catalog-style definition parsed from a LuaCATS meta file.
type Definition struct {
	Kind      DefKind
	Name      string
	ClassName string // receiver class for methods
	Params    []string
	Vararg    bool
	Alias     *AliasAnnotation
	Class     *ClassAnnotation
	Enum      *EnumAnnotation
	Fields    []FieldAnnotation
	Doc       *DocBlock
	Source    string // declaration line, if any
	Line      int
}

// File is a parsed LuaCATS definition file.
type File struct {
	Filename    string
	Meta        bool
	Definitions []Definition
}

type defLine struct {
	start int
	text  string
}

// ParseDefinitionFile parses a LuaCATS meta definition file. The supported
// layout (pinned in docs/specs/types.md) consists of contiguous `---` doc
// blocks, optionally immediately followed by a one-line `function` stub.
func ParseDefinitionFile(filename string, src []byte) (*File, error) {
	lines := splitDefinitionLines(src)
	file := &File{Filename: filename}
	var block []DocLine
	blockLine := 0
	var pending *DocBlock
	pendingLine := 0
	finalize := func(decl *funcDecl) error {
		if pending == nil {
			return nil
		}
		defer func() { pending = nil }()
		def, metaOnly, err := buildDefinition(pending, decl, pendingLine)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", filename, pendingLine+1, err)
		}
		if metaOnly {
			file.Meta = true
			return nil
		}
		if def != nil {
			file.Definitions = append(file.Definitions, *def)
		}
		return nil
	}
	for i, ln := range lines {
		trimmedLeft := strings.TrimLeft(ln.text, " \t")
		if strings.HasPrefix(trimmedLeft, "---") && !strings.HasPrefix(trimmedLeft, "----") {
			if pending == nil && len(block) == 0 {
				blockLine = i
			}
			lineRawStart := ln.start + (len(ln.text) - len(trimmedLeft))
			block = append(block, NewDocLine(trimmedLeft, lineRawStart))
			continue
		}
		if strings.TrimSpace(ln.text) == "" {
			if pending == nil && len(block) > 0 {
				span := source.Span{Start: block[0].RawStart, End: block[len(block)-1].RawEnd}
				pending = ParseDocLines(block, span)
				pendingLine = blockLine
				block = nil
			}
			if pending != nil {
				if err := finalize(nil); err != nil {
					return nil, err
				}
			}
			continue
		}
		if len(block) > 0 {
			span := source.Span{Start: block[0].RawStart, End: block[len(block)-1].RawEnd}
			pending = ParseDocLines(block, span)
			pendingLine = blockLine
			block = nil
		}
		if pending != nil {
			if decl, ok, err := parseDefinitionDeclaration(ln.text); err != nil {
				return nil, fmt.Errorf("%s:%d: %w", filename, i+1, err)
			} else if ok {
				if err := finalize(decl); err != nil {
					return nil, err
				}
				continue
			}
			if err := finalize(nil); err != nil {
				return nil, err
			}
		}
		// Other non-doc lines (for example class placeholders) are ignored.
	}
	if len(block) > 0 && pending == nil {
		span := source.Span{Start: block[0].RawStart, End: block[len(block)-1].RawEnd}
		pending = ParseDocLines(block, span)
		pendingLine = blockLine
	}
	if pending != nil {
		if err := finalize(nil); err != nil {
			return nil, err
		}
	}
	return file, nil
}

func textOffsetInDocRaw(raw string) int {
	if strings.HasPrefix(raw, "---") {
		if len(raw) > 3 && raw[3] == ' ' {
			return 4
		}
		return 3
	}
	return 0
}

func splitDefinitionLines(src []byte) []defLine {
	var lines []defLine
	start := 0
	for i := 0; i < len(src); {
		if src[i] == '\n' {
			text := string(src[start:i])
			text = strings.TrimSuffix(text, "\r")
			lines = append(lines, defLine{start: start, text: text})
			i++
			start = i
			continue
		}
		i++
	}
	if start < len(src) {
		text := strings.TrimSuffix(string(src[start:]), "\r")
		lines = append(lines, defLine{start: start, text: text})
	}
	return lines
}

type funcDecl struct {
	Name      string
	ClassName string
	IsMethod  bool
	Params    []string
	Vararg    bool
	LineText  string
}

func parseDefinitionDeclaration(line string) (*funcDecl, bool, error) {
	toks := lexer.Lex([]byte(line)).Tokens
	var sig []lexer.Token
	for _, tok := range toks {
		if tok.Kind.IsTrivia() {
			continue
		}
		sig = append(sig, tok)
	}
	if len(sig) == 0 || sig[0].Kind != lexer.TokenKeyword || sig[0].Text != "function" {
		return nil, false, nil
	}
	i := 1
	if i >= len(sig) || sig[i].Kind != lexer.TokenIdentifier {
		return nil, false, fmt.Errorf("malformed function declaration: expected name")
	}
	var nameParts []string
	nameParts = append(nameParts, sig[i].Text)
	i++
	isMethod := false
	className := ""
	for i+1 < len(sig) && sig[i].Kind == lexer.TokenOperator && (sig[i].Text == "." || sig[i].Text == ":") {
		sep := sig[i].Text
		if sig[i+1].Kind != lexer.TokenIdentifier {
			return nil, false, fmt.Errorf("malformed function declaration: expected field name")
		}
		if sep == ":" {
			isMethod = true
			className = strings.Join(nameParts, ".")
			nameParts = []string{sig[i+1].Text}
			i += 2
			break
		}
		nameParts = append(nameParts, sig[i+1].Text)
		i += 2
	}
	name := strings.Join(nameParts, ".")
	if !isMethod && len(nameParts) > 1 {
		name = strings.Join(nameParts, ".")
	}
	if i >= len(sig) || sig[i].Kind != lexer.TokenOperator || sig[i].Text != "(" {
		return nil, false, fmt.Errorf("malformed function declaration: expected '('")
	}
	i++
	decl := &funcDecl{Name: name, ClassName: className, IsMethod: isMethod, LineText: line}
	firstParam := true
	for i < len(sig) && !(sig[i].Kind == lexer.TokenOperator && sig[i].Text == ")") {
		if !firstParam {
			if sig[i].Kind != lexer.TokenOperator || sig[i].Text != "," {
				return nil, false, fmt.Errorf("malformed function declaration: expected ',' between parameters near %q", sig[i].Text)
			}
			i++
			if i >= len(sig) || (sig[i].Kind == lexer.TokenOperator && sig[i].Text == ")") {
				return nil, false, fmt.Errorf("malformed function declaration: expected parameter after ','")
			}
		}
		switch {
		case sig[i].Kind == lexer.TokenIdentifier:
			decl.Params = append(decl.Params, sig[i].Text)
			i++
		case sig[i].Kind == lexer.TokenOperator && sig[i].Text == "...":
			decl.Params = append(decl.Params, "...")
			decl.Vararg = true
			i++
		default:
			return nil, false, fmt.Errorf("malformed function declaration parameter near %q", sig[i].Text)
		}
		firstParam = false
	}
	if i >= len(sig) || sig[i].Text != ")" {
		return nil, false, fmt.Errorf("malformed function declaration: expected ')'")
	}
	return decl, true, nil
}

func buildDefinition(doc *DocBlock, decl *funcDecl, line int) (*Definition, bool, error) {
	hasAlias := false
	hasClass := false
	hasEnum := false
	hasMeta := false
	for _, tag := range doc.Tags {
		switch tag.Name {
		case "alias":
			hasAlias = true
		case "class":
			hasClass = true
		case "enum":
			hasEnum = true
		case "meta":
			hasMeta = true
		}
	}
	kindCount := 0
	for _, b := range []bool{hasAlias, hasClass, hasEnum} {
		if b {
			kindCount++
		}
	}
	if kindCount > 1 {
		return nil, false, fmt.Errorf("doc block mixes @alias/@class/@enum declarations")
	}
	if decl != nil && kindCount > 0 {
		// Allow class/alias blocks to have no declaration; authoring a
		// function with class tags is malformed.
		return nil, false, fmt.Errorf("function declaration cannot carry @alias/@class/@enum")
	}
	if kindCount == 0 && decl == nil {
		if hasMeta && len(doc.Tags) == 1 {
			return nil, true, nil
		}
		if hasMeta {
			// A @meta block may also contain shared annotations; ignore it as
			// file metadata rather than a catalog entry.
			return nil, true, nil
		}
		if len(doc.Tags) == 0 && doc.Summary() == "" {
			return nil, true, nil
		}
		if len(doc.Prose) == 0 && len(doc.Tags) == 0 {
			return nil, true, nil
		}
		return nil, false, fmt.Errorf("doc block has no attached declaration or type tag")
	}
	if hasAlias {
		tag, _ := doc.Tag("alias")
		ann, err := ParseAliasTag(tag)
		if err != nil {
			return nil, false, err
		}
		return &Definition{
			Kind: DefAlias, Name: ann.Name, Alias: &ann, Doc: doc, Line: line,
		}, false, nil
	}
	if hasClass {
		tag, _ := doc.Tag("class")
		ann, err := ParseClassTag(tag)
		if err != nil {
			return nil, false, err
		}
		var fields []FieldAnnotation
		for _, ft := range doc.TagsNamed("field") {
			fa, err := ParseFieldTag(ft)
			if err != nil {
				return nil, false, err
			}
			fields = append(fields, fa)
		}
		return &Definition{
			Kind: DefClass, Name: ann.Name, Class: &ann, Fields: fields,
			Doc: doc, Line: line,
		}, false, nil
	}
	if hasEnum {
		tag, _ := doc.Tag("enum")
		ann, err := ParseEnumTag(tag)
		if err != nil {
			return nil, false, err
		}
		var fields []FieldAnnotation
		for _, ft := range doc.TagsNamed("field") {
			fa, err := ParseFieldTag(ft)
			if err != nil {
				return nil, false, err
			}
			fields = append(fields, fa)
		}
		return &Definition{
			Kind: DefEnum, Name: ann.Name, Enum: &ann, Fields: fields,
			Doc: doc, Line: line,
		}, false, nil
	}
	// Function declaration.
	def := &Definition{
		Kind: DefFunction, Name: decl.Name, ClassName: decl.ClassName,
		Params: append([]string(nil), decl.Params...), Vararg: decl.Vararg,
		Doc: doc, Source: decl.LineText, Line: line,
	}
	if decl.IsMethod {
		def.Kind = DefMethod
	}
	for _, tag := range doc.Tags {
		if tag.Name == "field" {
			fa, err := ParseFieldTag(tag)
			if err != nil {
				return nil, false, err
			}
			def.Fields = append(def.Fields, fa)
		}
	}
	return def, false, nil
}
