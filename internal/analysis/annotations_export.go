package analysis

import (
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/source"
)

// DocTypeRef is one named-type occurrence inside a doc-comment block.
type DocTypeRef struct {
	Name string
	Span source.Span
}

// DocTypeRefs returns named-type references in a doc block in source order,
// using the same offset rules as symbol indexing.
func DocTypeRefs(doc *luacats.DocBlock) []DocTypeRef {
	if doc == nil {
		return nil
	}
	var out []DocTypeRef
	add := func(tag luacats.DocTag, expr *luacats.TypeExpr, restStart int) {
		if expr == nil {
			return
		}
		for _, ref := range luacats.NamedTypeRefs(expr) {
			if luacats.IsPrimitiveType(ref.Name) {
				continue
			}
			start := tag.ArgsOffset + restStart + ref.Start
			end := tag.ArgsOffset + restStart + ref.End
			out = append(out, DocTypeRef{Name: ref.Name, Span: source.Span{Start: start, End: end}})
		}
	}
	for _, tag := range doc.Tags {
		switch tag.Name {
		case "class":
			if ann, err := luacats.ParseClassTag(tag); err == nil {
				if ann.Parent != "" {
					if idx, ok := locateClassParentOffset(tag.Args, ann.Parent); ok {
						start := tag.ArgsOffset + idx
						out = append(out, DocTypeRef{Name: ann.Parent, Span: source.Span{Start: start, End: start + len(ann.Parent)}})
					}
				}
				for _, gp := range ann.GenericDefs {
					if gp.Constraint != nil && gp.ConstraintStart > 0 {
						add(tag, gp.Constraint, gp.ConstraintStart)
					}
				}
			}
		case "alias":
			if ann, err := luacats.ParseAliasTag(tag); err == nil && ann.Type != nil {
				add(tag, ann.Type, locateAfterFirstToken(tag.Args))
			}
		case "param":
			if ann, err := luacats.ParseParamTag(tag); err == nil && ann.Type != nil {
				add(tag, ann.Type, locateParamRestStart(tag.Args))
			}
		case "return":
			if ann, err := luacats.ParseReturnTag(tag); err == nil && ann.Type != nil {
				add(tag, ann.Type, locateReturnRestStart(tag.Args))
			}
		case "field":
			if ann, err := luacats.ParseFieldTag(tag); err == nil {
				if ann.Indexer && ann.Key != nil {
					if idx, ok := locateFieldKeyStart(tag.Args); ok {
						add(tag, ann.Key, idx)
					}
				}
				if ann.Type != nil {
					add(tag, ann.Type, locateFieldRestStart(tag.Args))
				}
			}
		case "type":
			if expr, err := luacats.ParseTypeTag(tag); err == nil {
				add(tag, expr, 0)
			}
		case "overload":
			if expr, err := luacats.ParseOverloadTag(tag); err == nil {
				add(tag, expr, 0)
			}
		case "cast":
			if ann, err := luacats.ParseCastTag(tag); err == nil && ann.Type != nil {
				add(tag, ann.Type, locateAfterFirstToken(tag.Args))
			}
		case "enum":
			if ann, err := luacats.ParseEnumTag(tag); err == nil && ann.ValueType != nil {
				add(tag, ann.ValueType, locateAfterFirstToken(tag.Args))
			}
		case "generic":
			if gps, err := luacats.ParseGenericTag(tag); err == nil {
				for _, gp := range gps {
					if gp.Constraint != nil && gp.ConstraintText != "" && gp.ConstraintStart > 0 {
						add(tag, gp.Constraint, gp.ConstraintStart)
					}
				}
			}
		case "vararg":
			if ann, err := luacats.ParseVarargTag(tag); err == nil && ann.Type != nil {
				add(tag, ann.Type, 0)
			}
		}
	}
	return out
}

// DocFieldNameSpan returns the source span of the declared field name in a
// @field annotation. Indexer fields and malformed forms return false.
func DocFieldNameSpan(tag luacats.DocTag, ann luacats.FieldAnnotation) (source.Span, bool) {
	if ann.Indexer || ann.Name == "" {
		return source.Span{}, false
	}
	_, start, end, ok := locateNameInArgs(tag.Args)
	if !ok || end <= start {
		return source.Span{}, false
	}
	s := tag.ArgsOffset + start
	return source.Span{Start: s, End: s + (end - start)}, true
}

// DocGenericSpan returns the source span of a parsed generic parameter name.
func DocGenericSpan(tag luacats.DocTag, gp luacats.GenericParam) source.Span {
	return genericParamSpan(tag, gp)
}
