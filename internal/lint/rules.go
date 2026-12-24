package lint

import (
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/format"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

func init() {
	registerRule("almost-swapped", ruleAlmostSwapped)
	registerRule("duplicate-keys", ruleDuplicateKeys)
	registerRule("constant-table-comparison", ruleConstantTableComparison)
	registerRule("if-same-then-else", ruleIfSameThenElse)
	registerRule("ifs-same-cond", ruleIfsSameCond)
	registerRule("type-check-inside-call", ruleTypeCheckInsideCall)
	registerRule("suspicious-reverse-loop", ruleSuspiciousReverseLoop)
	registerRule("unbalanced-assignments", ruleUnbalancedAssignments)
	registerRule("unreachable-code", ruleUnreachableCode)
	registerRule("same-scope-redeclaration", ruleSameScopeRedeclaration)
	registerRule("and-or-fallback", ruleAndOrFallback)
	registerRule("empty-if", ruleEmptyIf)
	registerRule("empty-loop", ruleEmptyLoop)
	registerRule("conflicting-callbacks", ruleConflictingCallbacks)
	registerRule("non-global-callback", ruleNonGlobalCallback)
	registerRule("must-use-call", ruleMustUseCall)
	registerRule("unused-local", ruleUnusedLocal)
	registerRule("unused-parameter", ruleUnusedParameter)
	registerRule("shadowed-local", ruleShadowedLocal)
	registerRule("compound-assignment", ruleCompoundAssignment)
	registerRule("list-append-idiom", ruleListAppendIdiom)
	registerRule("print-shorthand", rulePrintShorthand)
	registerRule("unfolded-sign-literal", ruleUnfoldedSignLiteral)
	registerRule("call-sugar-parens", ruleCallSugarParens)

	registerRule("unscoped-global-write", ruleUnscopedGlobalWrite)
	registerRule("misspelled-global", ruleMisspelledGlobal)
	registerRule("shadowed-builtin", ruleShadowedBuiltin)
	registerRule("callback-typo", ruleCallbackTypo)
	registerRule("self-comparison", ruleSelfComparison)
	registerRule("constant-condition", ruleConstantCondition)
	registerRule("cyclomatic-complexity", ruleCyclomaticComplexity)
	registerRule("parenthese-conditions", ruleParentheseConditions)
	registerRule("multiple-statements", ruleMultipleStatements)
	registerRule("mixed-table", ruleMixedTable)
	registerRule("unnecessary-string-escape", ruleUnnecessaryStringEscape)
}

// --- generic CST helpers ---

func walkParent(ctx *Context, fn func(n, parent *parser.Node)) {
	if ctx == nil || ctx.Tree == nil || ctx.Tree.Root == nil {
		return
	}
	var visit func(n, parent *parser.Node)
	visit = func(n, parent *parser.Node) {
		if n == nil {
			return
		}
		fn(n, parent)
		for _, part := range n.Parts {
			if part.Node != nil {
				visit(part.Node, n)
			}
		}
	}
	visit(ctx.Tree.Root, nil)
}

func directTokenIndices(n *parser.Node) []int {
	if n == nil {
		return nil
	}
	var out []int
	for _, p := range n.Parts {
		if p.Node == nil && p.Token >= 0 {
			out = append(out, p.Token)
		}
	}
	return out
}

func directToken(ctx *Context, n *parser.Node, text string) int {
	for _, idx := range directTokenIndices(n) {
		if idx >= 0 && idx < len(ctx.Tree.Tokens) && ctx.Tree.Tokens[idx].Text == text {
			return idx
		}
	}
	return -1
}

func firstTokenIndex(ctx *Context, n *parser.Node) int {
	if n == nil {
		return -1
	}
	for i := 0; i < len(n.Parts); i++ {
		p := n.Parts[i]
		if p.Node != nil {
			if idx := firstTokenIndex(ctx, p.Node); idx >= 0 {
				return idx
			}
			continue
		}
		if p.Token >= 0 {
			return p.Token
		}
	}
	return -1
}

func spanHasComment(ctx *Context, sp source.Span) bool {
	return ctx != nil && ctx.hasCommentTokenIn(sp)
}

func nodeHasComment(ctx *Context, n *parser.Node) bool {
	return n != nil && spanHasComment(ctx, n.Span)
}

func containsCall(n *parser.Node) bool {
	if n == nil {
		return false
	}
	found := false
	var visit func(*parser.Node)
	visit = func(x *parser.Node) {
		if x == nil || found {
			return
		}
		switch x.Kind {
		case parser.NodeCallExpr, parser.NodeMethodCallExpr:
			found = true
			return
		}
		for _, p := range x.Parts {
			if p.Node != nil {
				visit(p.Node)
			}
		}
	}
	visit(n)
	return found
}

func tokenTextAt(ctx *Context, idx int) string {
	if ctx == nil || ctx.Tree == nil || idx < 0 || idx >= len(ctx.Tree.Tokens) {
		return ""
	}
	return ctx.Tree.Tokens[idx].Text
}

func rawText(ctx *Context, sp source.Span) string {
	if ctx == nil || sp.Start < 0 || sp.End < sp.Start || sp.End > len(ctx.Flat) {
		return ""
	}
	return string(ctx.Flat[sp.Start:sp.End])
}

func trimSpanText(ctx *Context, sp source.Span) string {
	return strings.TrimSpace(rawText(ctx, sp))
}

// --- assignment/if parsers ---

type assignScan struct {
	eqPart      int
	targets     int
	values      int
	firstTarget *parser.Node
	lastTarget  *parser.Node
	firstValue  *parser.Node
	lastValue   *parser.Node
	ok          bool
}

// scanAssignment inspects an assignment/local declaration CST node without
// allocating target/value slices.
func scanAssignment(ctx *Context, n *parser.Node) assignScan {
	var sc assignScan
	sc.eqPart = -1
	if n == nil || (n.Kind != parser.NodeLocalDeclStmt && n.Kind != parser.NodeAssignStmt) {
		return sc
	}
	inTargets := true
	for i, p := range n.Parts {
		if p.Node != nil {
			if inTargets {
				if n.Kind == parser.NodeLocalDeclStmt && p.Node.Kind != parser.NodeNameExpr {
					continue
				}
				sc.targets++
				if sc.firstTarget == nil {
					sc.firstTarget = p.Node
				}
				sc.lastTarget = p.Node
			} else {
				sc.values++
				if sc.firstValue == nil {
					sc.firstValue = p.Node
				}
				sc.lastValue = p.Node
			}
			continue
		}
		if p.Token >= 0 && p.Token < len(ctx.Tree.Tokens) && ctx.Tree.Tokens[p.Token].Text == "=" && inTargets {
			sc.eqPart = i
			inTargets = false
		}
	}
	sc.ok = sc.eqPart >= 0
	return sc
}

type ifBranch struct {
	kwTok int
	cond  *parser.Node
	body  *parser.Node
}

func parseIfBranches(ctx *Context, n *parser.Node) []ifBranch {
	if n == nil {
		return nil
	}
	var branches []ifBranch
	switch n.Kind {
	case parser.NodeIfStmt, parser.NodeShorthandIfStmt:
		var cur ifBranch
		expectCond := false
		expectBody := false
		active := false
		for _, p := range n.Parts {
			if p.Node != nil {
				if expectCond && p.Node.Kind != parser.NodeBlock {
					cur.cond = p.Node
					expectCond = false
					expectBody = true
					continue
				}
				if expectBody && p.Node.Kind == parser.NodeBlock {
					cur.body = p.Node
					if active {
						branches = append(branches, cur)
					}
					cur = ifBranch{}
					expectBody = false
					active = false
					continue
				}
				continue
			}
			if p.Token < 0 || p.Token >= len(ctx.Tree.Tokens) {
				continue
			}
			t := ctx.Tree.Tokens[p.Token].Text
			switch t {
			case "if":
				cur = ifBranch{kwTok: p.Token}
				active = true
				expectCond = true
			case "elseif":
				cur = ifBranch{kwTok: p.Token}
				active = true
				expectCond = true
			case "else":
				cur = ifBranch{kwTok: p.Token}
				active = true
				expectCond = false
				expectBody = true
			}
		}
	}
	return branches
}

func blockStatements(block *parser.Node) []*parser.Node {
	if block == nil || block.Kind != parser.NodeBlock {
		return nil
	}
	var out []*parser.Node
	for _, ch := range block.Children() {
		out = append(out, ch)
	}
	return out
}

func blockEmpty(block *parser.Node) bool {
	if block == nil {
		return false
	}
	for _, st := range blockStatements(block) {
		if st == nil {
			continue
		}
		if st.Kind == parser.NodeEmptyStmt {
			continue
		}
		return false
	}
	return true
}

func childBlock(n *parser.Node) *parser.Node {
	if n == nil {
		return nil
	}
	for _, ch := range n.Children() {
		if ch.Kind == parser.NodeBlock {
			return ch
		}
	}
	return nil
}

func compileConfigRegex(pattern, fallback string) *regexp.Regexp {
	if pattern == "" {
		pattern = fallback
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		re = regexp.MustCompile(fallback)
	}
	return re
}

func factsOrEmpty(ctx *Context) *Facts {
	if ctx == nil || ctx.Facts == nil {
		return &Facts{}
	}
	return ctx.Facts
}

func factsBindingByID(f *Facts) map[int]BindingFact {
	out := make(map[int]BindingFact, len(f.Bindings))
	for _, b := range f.Bindings {
		out[b.ID] = b
	}
	return out
}

// functionStmtGlobalTarget reports whether a simple `function name()` statement
// resolves to a top-level global (not shadowed by a local binding).
func functionStmtGlobalTarget(ctx *Context, nameNode *parser.Node) (bool, string) {
	if ctx == nil || nameNode == nil {
		return false, ""
	}
	idx := firstTokenIndex(ctx, nameNode)
	if idx < 0 || idx >= len(ctx.Tree.Tokens) {
		return false, ""
	}
	tok := ctx.Tree.Tokens[idx]
	byID := factsBindingByID(factsOrEmpty(ctx))
	for _, ri := range ctx.refsByStart[nameNode.Span.Start] {
		r := ctx.Facts.Refs[ri]
		if !r.Write || r.Span != nameNode.Span || r.BindingID == 0 {
			continue
		}
		b, ok := byID[r.BindingID]
		if !ok {
			continue
		}
		if b.IsGlobal && !b.IsLocal && !b.IsMember && !b.IsType {
			return true, tok.Text
		}
		return false, tok.Text
	}
	return false, tok.Text
}

func globalFunctionDecls(ctx *Context) map[string][]source.Span {
	out := map[string][]source.Span{}
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeFunctionStmt || !safeNode(ctx, n) {
			return
		}
		sawFunction := false
		var names []*parser.Node
		qualified := false
		for _, p := range n.Parts {
			if p.Node != nil {
				if p.Node.Kind == parser.NodeFunctionParams || p.Node.Kind == parser.NodeBlock {
					break
				}
				if p.Node.Kind == parser.NodeNameExpr {
					names = append(names, p.Node)
				}
				continue
			}
			if p.Token < 0 || p.Token >= len(ctx.Tree.Tokens) {
				continue
			}
			t := ctx.Tree.Tokens[p.Token].Text
			if t == "function" {
				sawFunction = true
			} else if sawFunction && (t == "." || t == ":") {
				qualified = true
			}
		}
		if !sawFunction || qualified || len(names) != 1 {
			return
		}
		isGlobal, name := functionStmtGlobalTarget(ctx, names[0])
		if !isGlobal || name == "" {
			return
		}
		out[name] = append(out[name], names[0].Span)
	})
	return out
}

// --- rules ---

func ruleAlmostSwapped(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeBlock || !safeNode(ctx, n) {
			return
		}
		stmts := blockStatements(n)
		for i := 0; i+1 < len(stmts); i++ {
			a, b := stmts[i], stmts[i+1]
			if a.Kind != parser.NodeAssignStmt || b.Kind != parser.NodeAssignStmt || !safeNode(ctx, a) || !safeNode(ctx, b) {
				continue
			}
			as := scanAssignment(ctx, a)
			bs := scanAssignment(ctx, b)
			if !as.ok || !bs.ok || as.targets != 1 || as.values != 1 || bs.targets != 1 || bs.values != 1 {
				continue
			}
			if as.firstTarget.Kind != parser.NodeNameExpr || as.firstValue.Kind != parser.NodeNameExpr ||
				bs.firstTarget.Kind != parser.NodeNameExpr || bs.firstValue.Kind != parser.NodeNameExpr {
				continue
			}
			aName, bName := trimSpanText(ctx, as.firstTarget.Span), trimSpanText(ctx, as.firstValue.Span)
			if aName == "" || bName == "" || aName == bName {
				continue
			}
			// First is a = b; second must be b = a.
			if trimSpanText(ctx, bs.firstTarget.Span) != bName || trimSpanText(ctx, bs.firstValue.Span) != aName {
				continue
			}
			span := source.Span{Start: a.Span.Start, End: b.Span.End}
			if spanHasComment(ctx, span) {
				continue
			}
			out = append(out, rawDiag{
				code: "almost-swapped", message: "statements look like a failed variable swap",
				span: span,
				fix: &rawFix{
					action:    "Swap assignments with multiple assignment",
					preferred: true,
					edits:     []flatEdit{{span: span, newText: aName + ", " + bName + " = " + bName + ", " + aName}},
				},
			})
		}
	})
	return out
}

type staticKey struct {
	kind string
	val  string
	ok   bool
}

func staticKeyForExpr(ctx *Context, n *parser.Node) staticKey {
	if n == nil {
		return staticKey{}
	}
	switch n.Kind {
	case parser.NodeParenExpr:
		ch := n.Children()
		if len(ch) == 1 {
			return staticKeyForExpr(ctx, ch[0])
		}
	case parser.NodeStringExpr, parser.NodeLongStringExpr:
		if raw := trimSpanText(ctx, n.Span); raw != "" {
			if v, ok := types.DecodeStringLiteral(raw); ok {
				return staticKey{kind: "string", val: v, ok: true}
			}
			return staticKey{kind: "string", val: raw, ok: true}
		}
	case parser.NodeNumberExpr:
		if raw := trimSpanText(ctx, n.Span); raw != "" {
			if v, ok := types.ParseNumberNormalized(raw); ok {
				return staticKey{kind: "number", val: v, ok: true}
			}
		}
	case parser.NodeUnaryExpr:
		toks := directTokenIndices(n)
		kids := n.Children()
		if len(toks) == 1 && len(kids) == 1 {
			op := tokenTextAt(ctx, toks[0])
			if op == "-" || op == "~" {
				if r, ok := constNumber(ctx, n); ok {
					return staticKey{kind: "number", val: ratCanonicalKey(r), ok: true}
				}
			}
		}
	case parser.NodeTrueExpr:
		return staticKey{kind: "bool", val: "true", ok: true}
	case parser.NodeFalseExpr:
		return staticKey{kind: "bool", val: "false", ok: true}
	}
	return staticKey{}
}

func ratCanonicalKey(r *big.Rat) string {
	if r == nil {
		return "0"
	}
	if r.IsInt() {
		return r.Num().String()
	}
	den := new(big.Int).Set(r.Denom())
	two := big.NewInt(2)
	five := big.NewInt(5)
	zeros2, zeros5 := 0, 0
	mod := new(big.Int)
	for {
		mod.Mod(den, two)
		if mod.Sign() != 0 {
			break
		}
		den.Quo(den, two)
		zeros2++
	}
	for {
		mod.Mod(den, five)
		if mod.Sign() != 0 {
			break
		}
		den.Quo(den, five)
		zeros5++
	}
	if den.Cmp(big.NewInt(1)) != 0 {
		return strings.TrimRight(strings.TrimRight(r.FloatString(12), "0"), ".")
	}
	digits := zeros2
	if zeros5 > digits {
		digits = zeros5
	}
	scaled := new(big.Int).Mul(r.Num(), new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil))
	scaled.Quo(scaled, r.Denom())
	neg := scaled.Sign() < 0
	if neg {
		scaled.Abs(scaled)
	}
	s := scaled.String()
	if len(s) <= digits {
		s = strings.Repeat("0", digits-len(s)+1) + s
	}
	intPart := s[:len(s)-digits]
	fracPart := strings.TrimRight(s[len(s)-digits:], "0")
	out := intPart
	if fracPart != "" {
		out += "." + fracPart
	}
	if neg && out != "0" {
		out = "-" + out
	}
	return out
}

func ruleDuplicateKeys(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeTableExpr || !safeNode(ctx, n) {
			return
		}
		seen := map[string]source.Span{}
		pos := 0
		for _, ch := range n.Children() {
			if ch.Kind != parser.NodeTableField {
				continue
			}
			var key staticKey
			var keyLabel string
			fieldSpan := ch.Span
			// Keyed [expr] = value or name = value.
			if directToken(ctx, ch, "[") >= 0 {
				// children: key expr, value expr
				kids := ch.Children()
				if len(kids) >= 1 {
					key = staticKeyForExpr(ctx, kids[0])
					if key.ok {
						keyLabel = key.kind + ":" + key.val
					}
				}
			} else if directToken(ctx, ch, "=") >= 0 {
				// Direct identifier token before '='.
				for _, p := range ch.Parts {
					if p.Node == nil && p.Token >= 0 && p.Token < len(ctx.Tree.Tokens) {
						tok := ctx.Tree.Tokens[p.Token]
						if tok.Kind == lexer.TokenIdentifier {
							key = staticKey{kind: "string", val: tok.Text, ok: true}
							keyLabel = "string:" + tok.Text
							break
						}
					}
				}
			} else {
				pos++
				key = staticKey{kind: "number", val: itoa(pos), ok: true}
				keyLabel = "number:" + itoa(pos)
			}
			if !key.ok || keyLabel == "" {
				continue
			}
			if prev, ok := seen[keyLabel]; ok {
				out = append(out, rawDiag{
					code: "duplicate-keys", message: "duplicate table key " + keyLabel[strings.Index(keyLabel, ":")+1:],
					span: fieldSpan, related: []rawRelated{{span: prev, message: "first key is here"}},
				})
			} else {
				seen[keyLabel] = fieldSpan
			}
		}
	})
	return out
}

func unwrapParens(n *parser.Node) *parser.Node {
	for n != nil && n.Kind == parser.NodeParenExpr {
		ch := n.Children()
		if len(ch) != 1 {
			break
		}
		n = ch[0]
	}
	return n
}

func binaryParts(ctx *Context, n *parser.Node) (left *parser.Node, op string, opTok int, right *parser.Node, ok bool) {
	if n == nil || n.Kind != parser.NodeBinaryExpr {
		return
	}
	kids := n.Children()
	toks := directTokenIndices(n)
	if len(kids) != 2 || len(toks) != 1 {
		return
	}
	return kids[0], tokenTextAt(ctx, toks[0]), toks[0], kids[1], true
}

func ruleConstantTableComparison(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeBinaryExpr || !safeNode(ctx, n) {
			return
		}
		l, op, opTok, r, ok := binaryParts(ctx, n)
		if !ok || (op != "==" && op != "~=") {
			return
		}
		if unwrapParens(l).Kind == parser.NodeTableExpr || unwrapParens(r).Kind == parser.NodeTableExpr {
			out = append(out, rawDiag{code: "constant-table-comparison", message: "comparison with a constant table constructor is always " + map[bool]string{true: "false", false: "true"}[op == "=="], span: ctx.Tree.Tokens[opTok].Span})
		}
	})
	return out
}

func ruleIfSameThenElse(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeIfStmt && n.Kind != parser.NodeShorthandIfStmt {
			return
		}
		if !safeNode(ctx, n) {
			return
		}
		brs := parseIfBranches(ctx, n)
		for i := 0; i < len(brs); i++ {
			bodyKey := normalizedNodeTokens(ctx, brs[i].body)
			if bodyKey == "" || brs[i].body == nil {
				continue
			}
			for j := 0; j < i; j++ {
				if brs[j].body != nil && normalizedNodeTokens(ctx, brs[j].body) == bodyKey {
					out = append(out, rawDiag{
						code: "if-same-then-else", message: "if branch has the same body as an earlier branch",
						span: brs[i].body.Span, related: []rawRelated{{span: brs[j].body.Span, message: "earlier branch body is here"}},
					})
					break
				}
			}
		}
	})
	return out
}

func ruleIfsSameCond(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeIfStmt && n.Kind != parser.NodeShorthandIfStmt {
			return
		}
		if !safeNode(ctx, n) {
			return
		}
		brs := parseIfBranches(ctx, n)
		for i := 0; i < len(brs); i++ {
			if brs[i].cond == nil || containsCall(brs[i].cond) {
				continue
			}
			key := normalizedNodeTokens(ctx, brs[i].cond)
			if key == "" {
				continue
			}
			for j := 0; j < i; j++ {
				if brs[j].cond != nil && !containsCall(brs[j].cond) && normalizedNodeTokens(ctx, brs[j].cond) == key {
					out = append(out, rawDiag{
						code: "ifs-same-cond", message: "condition is identical to an earlier branch condition",
						span: brs[i].cond.Span, related: []rawRelated{{span: brs[j].cond.Span, message: "earlier condition is here"}},
					})
					break
				}
			}
		}
	})
	return out
}

func typeCheckFixParentSafe(ctx *Context, n, parent *parser.Node) bool {
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case parser.NodeUnaryExpr, parser.NodeCallStmt:
		return false
	case parser.NodeBinaryExpr:
		toks := directTokenIndices(parent)
		if len(toks) != 1 {
			return false
		}
		op := tokenTextAt(ctx, toks[0])
		return op == "and" || op == "or"
	case parser.NodeCallExpr, parser.NodeMethodCallExpr, parser.NodeIndexExpr, parser.NodeFieldExpr:
		kids := parent.Children()
		return len(kids) == 0 || kids[0] != n
	default:
		return true
	}
}

func ruleTypeCheckInsideCall(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeCallExpr || !safeNode(ctx, n) {
			return
		}
		kids := n.Children()
		if len(kids) != 2 {
			return
		}
		base := kids[0]
		if base.Kind != parser.NodeNameExpr || trimSpanText(ctx, base.Span) != "type" {
			return
		}
		idx := firstTokenIndex(ctx, base)
		if idx < 0 {
			return
		}
		if !ctx.builtinAtToken("type", ctx.Tree.Tokens[idx].Span.Start) {
			return
		}
		arg := kids[1]
		if arg.Kind != parser.NodeBinaryExpr {
			return
		}
		l, op, _, r, ok := binaryParts(ctx, arg)
		if !ok || (op != "==" && op != "~=") {
			return
		}
		var exprNode, strNode *parser.Node
		if r.Kind == parser.NodeStringExpr {
			exprNode, strNode = l, r
		} else if l.Kind == parser.NodeStringExpr {
			exprNode, strNode = r, l
		} else {
			return
		}
		rawStr := trimSpanText(ctx, strNode.Span)
		val, ok := types.DecodeStringLiteral(rawStr)
		if !ok {
			return
		}
		switch val {
		case "nil", "boolean", "number", "string", "table", "function", "thread":
		default:
			return
		}
		if containsCall(exprNode) && exprNode.Kind != parser.NodeNameExpr {
			// Still safe (evaluated once in both forms), keep going.
		}
		diag := rawDiag{
			code: "type-check-inside-call", message: "comparison is evaluated inside type(); did you mean type(...) " + op + " " + rawStr + "?",
			span: arg.Span,
		}
		if !nodeHasComment(ctx, n) && typeCheckFixParentSafe(ctx, n, parent) {
			exprText := trimSpanText(ctx, exprNode.Span)
			newText := "type(" + exprText + ") " + op + " " + rawStr
			diag.fix = &rawFix{
				action: "Move comparison outside type()", preferred: true,
				edits: []flatEdit{{span: n.Span, newText: newText}},
			}
		}
		out = append(out, diag)
	})
	return out
}

func constNumber(ctx *Context, n *parser.Node) (*big.Rat, bool) {
	if n == nil {
		return nil, false
	}
	n = unwrapParens(n)
	switch n.Kind {
	case parser.NodeNumberExpr:
		v, ok := types.ParseNumberNormalized(trimSpanText(ctx, n.Span))
		if !ok {
			return nil, false
		}
		r, ok := new(big.Rat).SetString(v)
		return r, ok
	case parser.NodeUnaryExpr:
		toks := directTokenIndices(n)
		kids := n.Children()
		if len(toks) == 1 && len(kids) == 1 {
			op := tokenTextAt(ctx, toks[0])
			if op == "-" || op == "~" {
				r, ok := constNumber(ctx, kids[0])
				if !ok {
					return nil, false
				}
				if op == "-" {
					return new(big.Rat).Neg(r), true
				}
				// PICO-8 16.16 bitwise not; keep static simple ints if possible.
				if r.IsInt() && r.Num().IsInt64() {
					return new(big.Rat).SetInt64(^r.Num().Int64()), true
				}
			}
		}
	}
	return nil, false
}

func ruleSuspiciousReverseLoop(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeNumericForStmt || !safeNode(ctx, n) {
			return
		}
		// Collect expression nodes in order after '=' and after commas.
		var exprs []*parser.Node
		eqSeen := false
		for _, p := range n.Parts {
			if p.Node != nil {
				if eqSeen && (p.Node.Kind != parser.NodeBlock) {
					exprs = append(exprs, p.Node)
				}
				continue
			}
			if p.Token >= 0 && p.Token < len(ctx.Tree.Tokens) && ctx.Tree.Tokens[p.Token].Text == "=" {
				eqSeen = true
			}
		}
		if len(exprs) < 2 || len(exprs) >= 4 {
			return
		}
		if len(exprs) == 3 {
			return // explicit step
		}
		limitVal, ok := constNumber(ctx, exprs[1])
		if !ok || limitVal.Cmp(big.NewRat(1, 1)) != 0 {
			return
		}
		if startVal, ok := constNumber(ctx, exprs[0]); ok && startVal.Cmp(big.NewRat(1, 1)) <= 0 {
			return
		}
		diag := rawDiag{
			code: "suspicious-reverse-loop", message: "numeric for loop counts toward 1 without a negative step",
			span: exprs[0].Span,
		}
		doTok := directToken(ctx, n, "do")
		if doTok >= 0 {
			gapStart := exprs[1].Span.End
			gapEnd := ctx.Tree.Tokens[doTok].Span.End
			gap := rawText(ctx, source.Span{Start: gapStart, End: gapEnd})
			if doTok >= 0 && !strings.Contains(gap, "--") && !strings.Contains(gap, "//") && strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(gap), "do")) == "" {
				// Only whitespace between limit and do; safe to replace.
				if !strings.ContainsAny(gap, "[]{}()") && !strings.Contains(gap, "\n") && !strings.Contains(gap, "\r") {
					diag.fix = &rawFix{
						action: "Add step -1", preferred: true,
						edits: []flatEdit{{span: source.Span{Start: gapStart, End: gapEnd}, newText: ", -1 do"}},
					}
				}
			}
		}
		out = append(out, diag)
	})
	return out
}

func ruleUnbalancedAssignments(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if (n.Kind != parser.NodeAssignStmt && n.Kind != parser.NodeLocalDeclStmt) || !safeNode(ctx, n) {
			return
		}
		sc := scanAssignment(ctx, n)
		if !sc.ok || sc.targets == 0 || sc.values == 0 {
			return
		}
		// A trailing call/vararg/nil may supply the remaining values.
		if sc.values < sc.targets {
			switch sc.lastValue.Kind {
			case parser.NodeCallExpr, parser.NodeMethodCallExpr, parser.NodeVarargExpr, parser.NodeNilExpr:
				return
			}
		}
		if sc.values == sc.targets {
			return
		}
		span := source.Span{Start: sc.firstValue.Span.Start, End: sc.lastValue.Span.End}
		out = append(out, rawDiag{code: "unbalanced-assignments", message: "values on right side don't match up to the left side of the assignment", span: span})
	})
	return out
}

func terminatorName(k parser.NodeKind) string {
	switch k {
	case parser.NodeReturnStmt:
		return "return"
	case parser.NodeBreakStmt:
		return "break"
	case parser.NodeGotoStmt:
		return "goto"
	}
	return ""
}

func ruleUnreachableCode(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeBlock || !safeNode(ctx, n) {
			return
		}
		stmts := blockStatements(n)
		term := ""
		reported := false
		for _, st := range stmts {
			if st == nil || st.Kind == parser.NodeEmptyStmt {
				continue
			}
			if st.Kind == parser.NodeLabelStmt {
				term = ""
				reported = false
				continue
			}
			if term != "" {
				if !reported {
					out = append(out, rawDiag{code: "unreachable-code", message: "unreachable code after " + term, span: st.Span})
					reported = true
				}
				continue
			}
			if name := terminatorName(st.Kind); name != "" {
				term = name
			}
		}
	})
	return out
}

func ruleSameScopeRedeclaration(ctx *Context) []rawDiag {
	var out []rawDiag
	f := factsOrEmpty(ctx)
	type key struct {
		scope int
		name  string
	}
	seen := map[key]BindingFact{}
	bindings := append([]BindingFact(nil), f.Bindings...)
	sort.SliceStable(bindings, func(i, j int) bool {
		if bindings[i].NameSpan.Start != bindings[j].NameSpan.Start {
			return bindings[i].NameSpan.Start < bindings[j].NameSpan.Start
		}
		return bindings[i].ID < bindings[j].ID
	})
	for _, b := range bindings {
		isLocalDecl := b.Kind == "local" || (b.Kind == "function" && b.IsLocal)
		if !isLocalDecl || b.IsParameter || b.IsLoopVariable || b.AnnotationParam {
			continue
		}
		k := key{b.ScopeID, b.Name}
		if prev, ok := seen[k]; ok {
			out = append(out, rawDiag{
				code: "same-scope-redeclaration", message: "local '" + b.Name + "' redeclared in the same scope",
				span: b.NameSpan, related: []rawRelated{{span: prev.NameSpan, message: "previous declaration is here"}},
			})
		} else {
			seen[k] = b
		}
	}
	return out
}

func typeMayBeFalsy(t *types.Type) bool {
	if t == nil {
		return false
	}
	if t.IsAnyLike() || t.ContainsAnyLike() {
		return false
	}
	switch t.Kind {
	case types.KindNil, types.KindBoolean:
		return true
	case types.KindLiteral:
		if t.LitKind == types.LitBoolean && t.LitValue == "true" {
			return false
		}
		if t.LitKind == types.LitBoolean && t.LitValue == "false" {
			return true
		}
		return false
	case types.KindUnion:
		for _, m := range t.Members {
			if typeMayBeFalsy(m) {
				return true
			}
		}
		return false
	case types.KindAlias:
		if t.Alias != nil && t.Alias.Target != nil {
			return typeMayBeFalsy(t.Alias.Target)
		}
		return false
	case types.KindEnum:
		if t.Enum != nil && t.Enum.Underlying != nil {
			return typeMayBeFalsy(t.Enum.Underlying)
		}
		return false
	}
	return false
}

func ruleAndOrFallback(ctx *Context) []rawDiag {
	if ctx.Types == nil {
		return nil
	}
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeBinaryExpr || !safeNode(ctx, n) {
			return
		}
		l, op, _, _, ok := binaryParts(ctx, n)
		if !ok || op != "or" {
			return
		}
		if l.Kind != parser.NodeBinaryExpr {
			return
		}
		_, lop, _, middle, ok := binaryParts(ctx, l)
		if !ok || lop != "and" {
			return
		}
		t := ctx.Types.ExprType(middle)
		if t == nil || !typeMayBeFalsy(t) {
			return
		}
		out = append(out, rawDiag{code: "and-or-fallback", message: "value in 'and/or' fallback may be false or nil", span: n.Span})
	})
	return out
}

func ruleEmptyIf(ctx *Context) []rawDiag {
	var out []rawDiag
	commentsCount := ctx.Config.Lint.EmptyIfCommentsCount
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeIfStmt || !safeNode(ctx, n) {
			return
		}
		branches := parseIfBranches(ctx, n)
		for i, br := range branches {
			if br.body == nil || !blockEmpty(br.body) {
				continue
			}
			if commentsCount {
				start := br.body.Span.Start
				if br.cond != nil {
					start = br.cond.Span.End
				} else if br.kwTok >= 0 && br.kwTok < len(ctx.Tree.Tokens) {
					start = ctx.Tree.Tokens[br.kwTok].Span.End
				}
				end := n.Span.End
				if i+1 < len(branches) && branches[i+1].kwTok >= 0 && branches[i+1].kwTok < len(ctx.Tree.Tokens) {
					end = ctx.Tree.Tokens[branches[i+1].kwTok].Span.Start
				}
				if spanHasComment(ctx, source.Span{Start: start, End: end}) {
					continue
				}
			}
			span := br.body.Span
			if br.kwTok >= 0 && br.kwTok < len(ctx.Tree.Tokens) {
				span = ctx.Tree.Tokens[br.kwTok].Span
			}
			out = append(out, rawDiag{code: "empty-if", message: "empty if branch", span: span})
		}
	})
	return out
}

func ruleEmptyLoop(ctx *Context) []rawDiag {
	var out []rawDiag
	commentsCount := ctx.Config.Lint.EmptyLoopCommentsCount
	walkParent(ctx, func(n, parent *parser.Node) {
		var kw string
		switch n.Kind {
		case parser.NodeWhileStmt:
			kw = "while"
		case parser.NodeRepeatStmt:
			kw = "repeat"
		case parser.NodeNumericForStmt, parser.NodeGenericForStmt:
			kw = "for"
		default:
			return
		}
		if !safeNode(ctx, n) {
			return
		}
		body := childBlock(n)
		if body == nil || !blockEmpty(body) {
			return
		}
		if commentsCount {
			start := body.Span.Start
			if kw == "repeat" {
				if idx := directToken(ctx, n, "repeat"); idx >= 0 {
					start = ctx.Tree.Tokens[idx].Span.End
				}
			} else if idx := directToken(ctx, n, "do"); idx >= 0 {
				start = ctx.Tree.Tokens[idx].Span.End
			}
			if spanHasComment(ctx, source.Span{Start: start, End: n.Span.End}) {
				return
			}
		}
		idx := directToken(ctx, n, kw)
		span := n.Span
		if idx >= 0 {
			span = ctx.Tree.Tokens[idx].Span
		}
		out = append(out, rawDiag{code: "empty-loop", message: "empty loop body", span: span})
	})
	return out
}

var callbackNameSet = map[string]bool{"_init": true, "_update": true, "_update60": true, "_draw": true}

func callbackGlobalSpans(ctx *Context, name string, decls map[string][]source.Span) []source.Span {
	if spans := decls[name]; len(spans) > 0 {
		return spans
	}
	var out []source.Span
	for _, b := range factsOrEmpty(ctx).Bindings {
		if b.Name == name && b.IsGlobal && !b.IsLocal && !b.IsMember && !b.IsType && b.OwnerID == 0 && b.NameSpan.Start != b.NameSpan.End {
			out = append(out, b.NameSpan)
		}
	}
	return out
}

func ruleConflictingCallbacks(ctx *Context) []rawDiag {
	decls := globalFunctionDecls(ctx)
	upd := callbackGlobalSpans(ctx, "_update", decls)
	upd60 := callbackGlobalSpans(ctx, "_update60", decls)
	if len(upd) == 0 || len(upd60) == 0 {
		return nil
	}
	// If there is also a non-global binding, only consider global declarations;
	// both global declarations here conflict.
	span := upd[0]
	rel := upd60[0]
	return []rawDiag{{
		code:    "conflicting-callbacks",
		message: "_update is ignored because _update60 is defined",
		span:    span,
		related: []rawRelated{{span: rel, message: "_update60 is defined here"}},
	}}
}

func ruleNonGlobalCallback(ctx *Context) []rawDiag {
	var out []rawDiag
	seenSpan := map[source.Span]bool{}
	f := factsOrEmpty(ctx)
	for _, b := range f.Bindings {
		if !callbackNameSet[b.Name] || b.AnnotationParam || b.IsType || b.ImplicitSelf {
			continue
		}
		// Only function-valued bindings can act as PICO-8 callbacks.
		if !b.IsFunction && !b.IsMethod {
			continue
		}
		// A callback is callable by the engine only as a top-level global.
		if b.IsGlobal && !b.IsLocal && !b.IsMember && b.OwnerID == 0 &&
			b.BaseKind != "table-member" && b.BaseKind != "method" {
			continue
		}
		isMember := b.IsMember || b.OwnerID != 0 || b.BaseKind == "table-member" || b.BaseKind == "method" ||
			b.Kind == "table-member" || b.Kind == "method"
		if isMember || b.IsLocal || b.IsParameter || b.IsLoopVariable {
			if seenSpan[b.NameSpan] {
				continue
			}
			seenSpan[b.NameSpan] = true
			msg := "callback '" + b.Name + "' is not a top-level global function; PICO-8 will not call it"
			if isMember {
				msg = "callback '" + b.Name + "' is a table/method function, not a top-level global; PICO-8 will not call it"
			}
			out = append(out, rawDiag{code: "non-global-callback", message: msg, span: b.NameSpan})
		}
	}
	// Fallback for qualified function definitions that could not create a
	// member binding (for example when the base is a catalog builtin).
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeFunctionStmt || !safeNode(ctx, n) {
			return
		}
		saw := false
		qualified := false
		var last *parser.Node
		for _, p := range n.Parts {
			if p.Node != nil {
				if p.Node.Kind == parser.NodeFunctionParams || p.Node.Kind == parser.NodeBlock {
					break
				}
				if p.Node.Kind == parser.NodeNameExpr {
					last = p.Node
				}
				continue
			}
			if p.Token < 0 || p.Token >= len(ctx.Tree.Tokens) {
				continue
			}
			t := ctx.Tree.Tokens[p.Token].Text
			if t == "function" {
				saw = true
			} else if saw && (t == "." || t == ":") {
				qualified = true
			}
		}
		if saw && qualified && last != nil {
			name := trimSpanText(ctx, last.Span)
			if callbackNameSet[name] && !seenSpan[last.Span] {
				seenSpan[last.Span] = true
				out = append(out, rawDiag{code: "non-global-callback", message: "callback '" + name + "' is a table/method function, not a top-level global; PICO-8 will not call it", span: last.Span})
			}
		}
	})
	return out
}

func ruleMustUseCall(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeCallStmt || !safeNode(ctx, n) {
			return
		}
		kids := n.Children()
		if len(kids) != 1 || kids[0].Kind != parser.NodeCallExpr {
			return
		}
		call := kids[0]
		ckids := call.Children()
		if len(ckids) == 0 || ckids[0].Kind != parser.NodeNameExpr {
			return
		}
		base := ckids[0]
		idx := firstTokenIndex(ctx, base)
		if idx < 0 {
			return
		}
		name := ctx.Tree.Tokens[idx].Text
		entry := ctx.Catalog.Lookup(name)
		if entry == nil || !entry.MustUse {
			return
		}
		if !ctx.builtinAtToken(name, ctx.Tree.Tokens[idx].Span.Start) {
			return
		}
		out = append(out, rawDiag{code: "must-use-call", message: "return value of '" + name + "' is unused", span: call.Span})
	})
	return out
}

func regexpFor(ctx *Context, pattern, fallback string) *regexp.Regexp {
	return compileConfigRegex(pattern, fallback)
}

func bindingHasRead(ctx *Context, b BindingFact) bool {
	for _, idx := range ctx.refsByBinding[b.ID] {
		r := ctx.Facts.Refs[idx]
		if r.InDoc || r.Span == b.NameSpan {
			continue
		}
		if r.Write && !r.Read {
			continue
		}
		if r.Read {
			return true
		}
	}
	return false
}

func unusedBindingFix(ctx *Context, b BindingFact, action string) *rawFix {
	if b.ImplicitSelf || b.ParamDocumented || strings.HasPrefix(b.Name, "_") {
		return nil
	}
	f := factsOrEmpty(ctx)
	newName := "_" + b.Name
	for _, other := range f.Bindings {
		if other.ID != b.ID && other.Name == newName {
			return nil
		}
	}
	for _, r := range f.Refs {
		if r.Name == newName {
			return nil
		}
	}
	if ctx != nil && ctx.Tree != nil {
		for _, tok := range ctx.Tree.Tokens {
			if tok.Kind == lexer.TokenIdentifier && tok.Text == newName {
				return nil
			}
		}
	}
	edits := []flatEdit{{span: b.NameSpan, newText: newName}}
	for _, idx := range ctx.refsByBinding[b.ID] {
		r := ctx.Facts.Refs[idx]
		if r.Span == b.NameSpan {
			continue
		}
		edits = append(edits, flatEdit{span: r.Span, newText: newName})
	}
	return &rawFix{action: action, edits: edits}
}

func ruleUnusedLocal(ctx *Context) []rawDiag {
	var out []rawDiag
	f := factsOrEmpty(ctx)
	re := regexpFor(ctx, ctx.Config.Lint.UnusedLocalIgnorePattern, "^_")
	for _, b := range f.Bindings {
		if b.IsParameter || b.Kind == "parameter" || b.BaseKind == "parameter" ||
			b.AnnotationParam || b.Kind == "annotation-param" || b.IsType || b.IsMember {
			continue
		}
		if b.Kind != "local" && b.Kind != "loop-variable" && b.BaseKind != "local" && b.BaseKind != "loop-variable" &&
			!(b.IsLocal && !b.IsParameter) {
			continue
		}
		if b.Name == "" || b.Name == "..." || re.MatchString(b.Name) {
			continue
		}
		if bindingHasRead(ctx, b) {
			continue
		}
		diag := rawDiag{code: "unused-local", message: "local '" + b.Name + "' is never used", span: b.NameSpan}
		diag.fix = unusedBindingFix(ctx, b, "Prefix '"+b.Name+"' with '_' to mark unused")
		out = append(out, diag)
	}
	return out
}

func ruleUnusedParameter(ctx *Context) []rawDiag {
	var out []rawDiag
	f := factsOrEmpty(ctx)
	re := regexpFor(ctx, ctx.Config.Lint.UnusedParameterIgnorePattern, "^_")
	allowSelf := ctx.Config.Lint.UnusedParameterAllowUnusedSelf
	for _, b := range f.Bindings {
		if b.Kind != "parameter" && b.BaseKind != "parameter" && !b.IsParameter {
			continue
		}
		if b.AnnotationParam || b.Kind == "annotation-param" {
			continue
		}
		if b.Vararg || b.Name == "..." || re.MatchString(b.Name) {
			continue
		}
		if allowSelf && b.Name == "self" {
			continue
		}
		if bindingHasRead(ctx, b) {
			continue
		}
		diag := rawDiag{code: "unused-parameter", message: "parameter '" + b.Name + "' is never used", span: b.NameSpan}
		diag.fix = unusedBindingFix(ctx, b, "Prefix '"+b.Name+"' with '_' to mark unused")
		out = append(out, diag)
	}
	return out
}

func ruleShadowedLocal(ctx *Context) []rawDiag {
	var out []rawDiag
	f := factsOrEmpty(ctx)
	re := regexpFor(ctx, ctx.Config.Lint.ShadowedLocalIgnorePattern, "^_")
	isShadowable := func(b BindingFact) bool {
		if b.Name == "" || b.Name == "..." || b.AnnotationParam || b.IsType || b.IsMember || re.MatchString(b.Name) {
			return false
		}
		return b.Kind == "local" || b.Kind == "parameter" || b.Kind == "loop-variable" ||
			b.BaseKind == "local" || b.BaseKind == "parameter" || b.BaseKind == "loop-variable" ||
			b.IsLocal || b.IsParameter || b.IsLoopVariable
	}
	scopeBinding := map[int][]BindingFact{}
	for _, b := range f.Bindings {
		if isShadowable(b) {
			scopeBinding[b.ScopeID] = append(scopeBinding[b.ScopeID], b)
		}
	}
	scopeParent := map[int]int{}
	for id, sc := range f.Scopes {
		scopeParent[id] = sc.ParentID
	}
	for _, b := range f.Bindings {
		if !isShadowable(b) {
			continue
		}
		isOuterOfSameScope := func(outer BindingFact) bool {
			return outer.IsParameter || outer.IsLoopVariable || outer.Kind == "parameter" ||
				outer.Kind == "loop-variable" || outer.BaseKind == "parameter" || outer.BaseKind == "loop-variable"
		}
		reported := false
		// Parameters and loop variables share their body scope in the symbol
		// builder; a local declared in the body still shadows them.
		if !b.IsParameter && !b.IsLoopVariable {
			for _, outer := range scopeBinding[b.ScopeID] {
				if outer.ID == b.ID || outer.Name != b.Name || !isOuterOfSameScope(outer) {
					continue
				}
				if outer.VisibleFrom >= 0 && outer.VisibleFrom <= b.NameSpan.Start {
					out = append(out, rawDiag{
						code: "shadowed-local", message: "'" + b.Name + "' shadows an outer declaration",
						span: b.NameSpan, related: []rawRelated{{span: outer.NameSpan, message: "outer declaration is here"}},
					})
					reported = true
					break
				}
			}
		}
		if reported {
			continue
		}
		pid := b.ParentScopeID
		for depth := 0; pid != 0 && depth < 256; depth++ {
			for _, outer := range scopeBinding[pid] {
				if outer.Name == b.Name && outer.ID != b.ID &&
					outer.VisibleFrom >= 0 && outer.VisibleFrom <= b.NameSpan.Start {
					out = append(out, rawDiag{
						code: "shadowed-local", message: "'" + b.Name + "' shadows an outer declaration",
						span: b.NameSpan, related: []rawRelated{{span: outer.NameSpan, message: "outer declaration is here"}},
					})
					pid = 0
					break
				}
			}
			if pid == 0 {
				break
			}
			next, ok := scopeParent[pid]
			if !ok || next == pid {
				break
			}
			pid = next
		}
	}
	return out
}

func compoundOpText(op string) (string, bool) {
	switch op {
	case "+", "-", "*", "/", "%", "\\", "^", "..", "&", "|", "^^", "<<", ">>", ">>>", "<<>", ">><":
		return op + "=", true
	}
	return "", false
}

func ruleCompoundAssignment(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeAssignStmt || !safeNode(ctx, n) {
			return
		}
		sc := scanAssignment(ctx, n)
		if !sc.ok || sc.targets != 1 || sc.values != 1 {
			return
		}
		tgt, val := sc.firstTarget, sc.firstValue
		if tgt.Kind != parser.NodeNameExpr || val.Kind != parser.NodeBinaryExpr {
			return
		}
		l, op, _, r, ok := binaryParts(ctx, val)
		if !ok || l.Kind != parser.NodeNameExpr {
			return
		}
		name := trimSpanText(ctx, tgt.Span)
		if name == "" || trimSpanText(ctx, l.Span) != name {
			return
		}
		cop, ok := compoundOpText(op)
		if !ok {
			return
		}
		span := source.Span{Start: tgt.Span.Start, End: val.Span.End}
		if spanHasComment(ctx, span) {
			return
		}
		rightText := trimSpanText(ctx, r.Span)
		if rightText == "" {
			return
		}
		out = append(out, rawDiag{
			code: "compound-assignment", message: "use compound assignment instead of repeating '" + name + "'",
			span: span,
			fix: &rawFix{
				action: "Use compound assignment", preferred: true,
				edits: []flatEdit{{span: span, newText: name + " " + cop + " " + rightText}},
			},
		})
	})
	return out
}

// exprSingleValuedSideEffectFree reports whether expr in RHS position is
// guaranteed to produce exactly one value without calls or other side effects,
// so rewriting t[#t+1] = expr to add(t, expr) preserves semantics.
func exprSingleValuedSideEffectFree(n *parser.Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind {
	case parser.NodeCallExpr, parser.NodeMethodCallExpr, parser.NodeVarargExpr:
		return false
	}
	var noSideEffects func(x *parser.Node) bool
	noSideEffects = func(x *parser.Node) bool {
		if x == nil {
			return true
		}
		switch x.Kind {
		case parser.NodeCallExpr, parser.NodeMethodCallExpr, parser.NodeError, parser.NodeMissingToken:
			return false
		}
		for _, ch := range x.Children() {
			if !noSideEffects(ch) {
				return false
			}
		}
		return true
	}
	return noSideEffects(n)
}

func ruleListAppendIdiom(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeAssignStmt || !safeNode(ctx, n) {
			return
		}
		if !ctx.builtinUnshadowedAt("add", n.Span.Start) {
			return
		}
		sc := scanAssignment(ctx, n)
		if !sc.ok || sc.targets != 1 || sc.values != 1 {
			return
		}
		tgt, val := sc.firstTarget, sc.firstValue
		if tgt.Kind != parser.NodeIndexExpr {
			return
		}
		kids := tgt.Children()
		if len(kids) != 2 || kids[0].Kind != parser.NodeNameExpr {
			return
		}
		tName := trimSpanText(ctx, kids[0].Span)
		idx := kids[1]
		if idx.Kind != parser.NodeBinaryExpr {
			return
		}
		il, iop, _, ir, ok := binaryParts(ctx, idx)
		if !ok || iop != "+" {
			return
		}
		// expect #t + 1
		if il.Kind != parser.NodeUnaryExpr || ir.Kind != parser.NodeNumberExpr {
			return
		}
		unTok := directTokenIndices(il)
		unKids := il.Children()
		if len(unTok) != 1 || len(unKids) != 1 || tokenTextAt(ctx, unTok[0]) != "#" {
			return
		}
		if unKids[0].Kind != parser.NodeNameExpr || trimSpanText(ctx, unKids[0].Span) != tName {
			return
		}
		num, ok := constNumber(ctx, ir)
		if !ok || num.Cmp(big.NewRat(1, 1)) != 0 {
			return
		}
		span := source.Span{Start: tgt.Span.Start, End: val.Span.End}
		if spanHasComment(ctx, span) {
			return
		}
		vText := trimSpanText(ctx, val.Span)
		if vText == "" {
			return
		}
		diag := rawDiag{
			code: "list-append-idiom", message: "use add(t, v) for a list append",
			span: span,
		}
		if exprSingleValuedSideEffectFree(val) {
			diag.fix = &rawFix{
				action: "Use add(t, v) list append", preferred: true,
				edits: []flatEdit{{span: span, newText: "add(" + tName + ", " + vText + ")"}},
			}
		}
		out = append(out, diag)
	})
	return out
}

func soleStatementOnLine(ctx *Context, n *parser.Node) bool {
	if ctx == nil || ctx.Tree == nil || n == nil {
		return false
	}
	lineStart := n.Span.Start
	for lineStart > 0 && ctx.Flat[lineStart-1] != '\n' && ctx.Flat[lineStart-1] != '\r' {
		lineStart--
	}
	for i := lineStart; i < n.Span.Start; i++ {
		if ctx.Flat[i] != ' ' && ctx.Flat[i] != '\t' {
			return false
		}
	}
	lineEnd := n.Span.End
	for lineEnd < len(ctx.Flat) && ctx.Flat[lineEnd] != '\n' && ctx.Flat[lineEnd] != '\r' {
		if ctx.Flat[lineEnd] != ' ' && ctx.Flat[lineEnd] != '\t' {
			return false
		}
		lineEnd++
	}
	return true
}

func rulePrintShorthand(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeCallStmt || !safeNode(ctx, n) {
			return
		}
		kids := n.Children()
		if len(kids) != 1 || kids[0].Kind != parser.NodeCallExpr {
			return
		}
		call := kids[0]
		ckids := call.Children()
		if len(ckids) == 0 || ckids[0].Kind != parser.NodeNameExpr || trimSpanText(ctx, ckids[0].Span) != "print" {
			return
		}
		idx := firstTokenIndex(ctx, ckids[0])
		if idx < 0 {
			return
		}
		if !ctx.builtinAtToken("print", ctx.Tree.Tokens[idx].Span.Start) {
			return
		}
		if nodeHasComment(ctx, n) || !soleStatementOnLine(ctx, n) {
			return
		}
		direct := directTokenIndices(call)
		open, close := -1, -1
		for _, ti := range direct {
			if ctx.Tree.Tokens[ti].Text == "(" && open < 0 {
				open = ti
			}
			if ctx.Tree.Tokens[ti].Text == ")" {
				close = ti
			}
		}
		if open < 0 || close < 0 {
			return
		}
		args := strings.TrimSpace(rawText(ctx, source.Span{Start: ctx.Tree.Tokens[open].Span.End, End: ctx.Tree.Tokens[close].Span.Start}))
		diag := rawDiag{code: "print-shorthand", message: "use ? print shorthand instead of print()", span: n.Span}
		if !strings.ContainsAny(rawText(ctx, n.Span), "\r\n") {
			newText := "?"
			if args != "" {
				newText += args
			}
			diag.fix = &rawFix{
				action: "Use ? print shorthand", preferred: true,
				edits: []flatEdit{{span: n.Span, newText: newText}},
			}
		}
		out = append(out, diag)
	})
	return out
}

func ruleUnfoldedSignLiteral(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeUnaryExpr || !safeNode(ctx, n) {
			return
		}
		toks := directTokenIndices(n)
		kids := n.Children()
		if len(toks) != 1 || len(kids) != 1 || kids[0].Kind != parser.NodeNumberExpr {
			return
		}
		opTok := ctx.Tree.Tokens[toks[0]]
		if opTok.Text != "-" && opTok.Text != "~" {
			return
		}
		// Operand must be the immediately following numeric token.
		numIdx := firstTokenIndex(ctx, kids[0])
		if numIdx < 0 {
			return
		}
		numTok := ctx.Tree.Tokens[numIdx]
		if opTok.Span.End >= numTok.Span.Start {
			return
		}
		gap := ctx.Flat[opTok.Span.End:numTok.Span.Start]
		if len(gap) == 0 {
			return
		}
		for _, c := range gap {
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
				return
			}
		}
		span := source.Span{Start: opTok.Span.End, End: numTok.Span.Start}
		out = append(out, rawDiag{
			code: "unfolded-sign-literal", message: "whitespace breaks PICO-8 unary sign token folding",
			span: n.Span,
			fix: &rawFix{
				action: "Remove space to restore folded numeric literal", preferred: true,
				edits: []flatEdit{{span: span, newText: ""}},
			},
		})
	})
	return out
}

func ruleCallSugarParens(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if (n.Kind != parser.NodeCallExpr && n.Kind != parser.NodeMethodCallExpr) || !safeNode(ctx, n) {
			return
		}
		if parent != nil {
			switch parent.Kind {
			case parser.NodeIndexExpr, parser.NodeFieldExpr, parser.NodeCallExpr, parser.NodeMethodCallExpr:
				if len(parent.Children()) > 0 && parent.Children()[0] == n {
					return
				}
			}
		}
		kids := n.Children()
		if len(kids) == 0 {
			return
		}
		var arg *parser.Node
		if n.Kind == parser.NodeCallExpr {
			if len(kids) != 2 {
				return
			}
			arg = kids[1]
		} else {
			// Method call children include base + arg(s).
			if len(kids) != 2 {
				return
			}
			arg = kids[1]
		}
		argKind := ""
		switch arg.Kind {
		case parser.NodeStringExpr, parser.NodeLongStringExpr:
			argKind = "string"
		case parser.NodeTableExpr:
			argKind = "table"
		default:
			return
		}
		if !format.CallParenthesesAllowsOmission(ctx.Config.Formatter.CallParentheses, argKind) {
			return
		}
		direct := directTokenIndices(n)
		open, close := -1, -1
		for _, ti := range direct {
			if ctx.Tree.Tokens[ti].Text == "(" && open < 0 {
				open = ti
			}
			if ctx.Tree.Tokens[ti].Text == ")" {
				close = ti
			}
		}
		if open < 0 || close < 0 {
			return
		}
		if nodeHasComment(ctx, n) {
			return
		}
		callee := strings.TrimSpace(rawText(ctx, source.Span{Start: n.Span.Start, End: ctx.Tree.Tokens[open].Span.Start}))
		argText := strings.TrimSpace(rawText(ctx, source.Span{Start: ctx.Tree.Tokens[open].Span.End, End: ctx.Tree.Tokens[close].Span.Start}))
		if callee == "" || argText == "" {
			return
		}
		out = append(out, rawDiag{
			code: "call-sugar-parens", message: "single " + argKind + " call argument can omit parentheses",
			span: n.Span,
			fix: &rawFix{
				action: "Omit call parentheses", preferred: true,
				edits: []flatEdit{{span: n.Span, newText: callee + " " + argText}},
			},
		})
	})
	return out
}

// --- strict rules ---

func ruleUnscopedGlobalWrite(ctx *Context) []rawDiag {
	var out []rawDiag
	f := factsOrEmpty(ctx)
	re := regexpFor(ctx, ctx.Config.Lint.UnscopedGlobalWriteIgnorePattern, "^_")
	byID := factsBindingByID(f)
	for _, r := range f.Refs {
		if !r.Write || r.InDoc {
			continue
		}
		b, ok := byID[r.BindingID]
		if !ok || !b.IsGlobal || b.IsLocal || b.IsMember || b.IsType {
			continue
		}
		if callbackNameSet[b.Name] || b.Name == "" || re.MatchString(b.Name) || ctx.isMetaGlobal(b.Name) {
			continue
		}
		out = append(out, rawDiag{code: "unscoped-global-write", message: "global '" + b.Name + "' is assigned without a local declaration", span: r.Span})
	}
	return out
}

func ruleMisspelledGlobal(ctx *Context) []rawDiag {
	var out []rawDiag
	f := factsOrEmpty(ctx)
	metaGlobals := map[string]bool{}
	for _, name := range f.MetaGlobals {
		if name != "" {
			metaGlobals[name] = true
		}
	}
	globalNames := map[string]bool{}
	baseNames := map[string]bool{}
	addBase := func(name string) {
		if name == "" || len(name) < 3 || baseNames[name] {
			return
		}
		baseNames[name] = true
	}
	if ctx.Catalog != nil {
		for name := range ctx.Catalog.Symbols {
			addBase(name)
		}
	}
	for name := range metaGlobals {
		addBase(name)
	}
	for _, b := range f.Bindings {
		if b.Name == "" || b.IsType || b.IsMember || b.OwnerID != 0 || b.AnnotationParam || b.IsLocal {
			continue
		}
		if b.IsGlobal {
			globalNames[b.Name] = true
			addBase(b.Name)
		}
	}
	baseByLen := map[int][]string{}
	for name := range baseNames {
		baseByLen[len(name)] = append(baseByLen[len(name)], name)
	}
	for l := range baseByLen {
		sort.Strings(baseByLen[l])
	}
	byID := factsBindingByID(f)
	seen := map[int]bool{}
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeNameExpr || !safeNode(ctx, n) {
			return
		}
		toks := directTokenIndices(n)
		if len(toks) != 1 {
			return
		}
		tok := ctx.Tree.Tokens[toks[0]]
		if tok.Kind != lexer.TokenIdentifier || seen[tok.Span.Start] {
			return
		}
		if parent != nil {
			switch parent.Kind {
			case parser.NodeLocalDeclStmt, parser.NodeLocalFunctionStmt, parser.NodeFunctionStmt, parser.NodeFunctionExpr:
				// Declaration target name.
				return
			case parser.NodeFieldExpr, parser.NodeMethodCallExpr:
				// Field/method names are not global references. The base is the
				// first child; anything else is part of the access syntax.
				kids := parent.Children()
				if len(kids) == 0 || kids[0] != n {
					return
				}
			case parser.NodeTableField:
				if directToken(ctx, parent, "=") >= 0 && len(directTokenIndices(parent)) > 0 {
					// Identifier table key on the left of '='.
					for _, p := range parent.Parts {
						if p.Token == toks[0] {
							return
						}
					}
				}
			}
		}
		name := tok.Text
		if len(name) < 3 {
			return
		}
		var ref *RefFact
		for _, ri := range ctx.refsByStart[tok.Span.Start] {
			rr := ctx.Facts.Refs[ri]
			if rr.Span == tok.Span && !rr.InDoc {
				cp := rr
				ref = &cp
				break
			}
		}
		isWriteCandidate := false
		if ref != nil {
			if ref.Builtin != "" {
				return
			}
			if ref.BindingID != 0 {
				b, ok := byID[ref.BindingID]
				if !ok {
					return
				}
				if ref.Write {
					if !b.IsGlobal || b.IsLocal || b.IsMember || b.IsType || b.AnnotationParam {
						return
					}
					// Reassignments to an already-declared global are known.
					if b.NameSpan.Start != tok.Span.Start {
						return
					}
					if globalNames[name] && (b.NameSpan.Start == tok.Span.Start) {
						// This write is the binding's own first definition; it
						// remains a candidate even though the binding exists in
						// Facts (do not treat the typo target itself as known).
						isWriteCandidate = true
					}
				} else {
					return
				}
			} else if ref.Write {
				isWriteCandidate = true
			} else {
				return
			}
		}
		if !isWriteCandidate {
			if _, ok := ctx.visibleLocalBinding(name, tok.Span.Start); ok {
				return
			}
			if globalNames[name] || metaGlobals[name] || ctx.isMetaGlobal(name) {
				return
			}
			if ctx.Catalog != nil && ctx.Catalog.Lookup(name) != nil {
				return
			}
		}
		if metaGlobals[name] {
			return
		}
		if ctx.Catalog != nil && ctx.Catalog.Lookup(name) != nil {
			return
		}
		best := ""
		bestD := 2
		visibleLocals := ctx.visibleLocalNames(tok.Span.Start)
		consider := func(cand string) {
			if cand == name || len(cand) < 3 {
				return
			}
			d := damerauLevenshtein(name, cand)
			if d < bestD || (d == bestD && (best == "" || cand < best)) {
				bestD = d
				best = cand
			}
		}
		for _, l := range []int{len(name) - 1, len(name), len(name) + 1} {
			if l < 3 {
				continue
			}
			for _, cand := range baseByLen[l] {
				consider(cand)
			}
		}
		for cand := range visibleLocals {
			if len(cand) == len(name)-1 || len(cand) == len(name) || len(cand) == len(name)+1 {
				consider(cand)
			}
		}
		if best != "" && bestD == 1 {
			seen[tok.Span.Start] = true
			out = append(out, rawDiag{code: "misspelled-global", message: "unknown global '" + name + "'; did you mean '" + best + "'?", span: tok.Span})
		}
	})
	return out
}

func damerauLevenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	la, lb := len(ar), len(br)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	d := make([][]int, la+1)
	for i := range d {
		d[i] = make([]int, lb+1)
		d[i][0] = i
	}
	for j := 0; j <= lb; j++ {
		d[0][j] = j
	}
	for i := 1; i <= la; i++ {
		for j := 1; j <= lb; j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			m := d[i-1][j] + 1
			if v := d[i][j-1] + 1; v < m {
				m = v
			}
			if v := d[i-1][j-1] + cost; v < m {
				m = v
			}
			if i > 1 && j > 1 && ar[i-1] == br[j-2] && ar[i-2] == br[j-1] {
				if v := d[i-2][j-2] + 1; v < m {
					m = v
				}
			}
			d[i][j] = m
		}
	}
	return d[la][lb]
}

func ruleShadowedBuiltin(ctx *Context) []rawDiag {
	var out []rawDiag
	if ctx.Catalog == nil {
		return nil
	}
	f := factsOrEmpty(ctx)
	exempt := map[string]bool{"t": true, "ls": true, "self": true, "_": true}
	for _, b := range f.Bindings {
		if b.Name == "" || exempt[b.Name] || b.Builtin || b.AnnotationParam || b.ImplicitSelf ||
			b.IsType || b.IsMember || b.OwnerID != 0 {
			continue
		}
		if b.Kind == "table-member" || b.Kind == "method" || b.BaseKind == "table-member" || b.BaseKind == "method" {
			continue
		}
		e := ctx.Catalog.Lookup(b.Name)
		if e == nil || e.Callback {
			continue
		}
		// Restrict to lexical/global value bindings; table members, methods,
		// owner-qualified bindings, and type names are not global shadows.
		if !(b.IsLocal || b.IsParameter || b.IsLoopVariable || b.IsGlobal) {
			continue
		}
		base := b.BaseKind
		if base != "" && base != "local" && base != "parameter" && base != "loop-variable" &&
			base != "global" && base != "function" && base != "annotation-param" {
			continue
		}
		out = append(out, rawDiag{code: "shadowed-builtin", message: "'" + b.Name + "' shadows the PICO-8 catalog name '" + b.Name + "'", span: b.NameSpan})
	}
	return out
}

func ruleCallbackTypo(ctx *Context) []rawDiag {
	var out []rawDiag
	names := []string{"_init", "_update", "_update60", "_draw"}
	decls := globalFunctionDecls(ctx)
	for name, spans := range decls {
		if callbackNameSet[name] || !strings.HasPrefix(name, "_") || len(name) < 4 {
			continue
		}
		best := ""
		bestD := 2
		for _, cb := range names {
			d := damerauLevenshtein(name, cb)
			if d < bestD || (d == bestD && (best == "" || cb < best)) {
				bestD = d
				best = cb
			}
		}
		if best != "" && bestD == 1 {
			for _, sp := range spans {
				out = append(out, rawDiag{code: "callback-typo", message: "function '" + name + "' looks like callback '" + best + "'", span: sp})
			}
		}
	}
	return out
}

func ruleSelfComparison(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeBinaryExpr || !safeNode(ctx, n) {
			return
		}
		l, op, opTok, r, ok := binaryParts(ctx, n)
		if !ok || op != "==" {
			// x ~= x is an intentional NaN guard.
			return
		}
		if l.Kind == parser.NodeNameExpr && r.Kind == parser.NodeNameExpr && trimSpanText(ctx, l.Span) == trimSpanText(ctx, r.Span) {
			name := trimSpanText(ctx, l.Span)
			out = append(out, rawDiag{code: "self-comparison", message: "comparison of '" + name + "' with itself is always true except NaN", span: ctx.Tree.Tokens[opTok].Span})
		}
	})
	return out
}

func literalCondition(n *parser.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	n = unwrapParens(n)
	switch n.Kind {
	case parser.NodeTrueExpr:
		return "true", true
	case parser.NodeFalseExpr:
		return "false", true
	case parser.NodeNilExpr:
		return "nil", true
	}
	return "", false
}

func ruleConstantCondition(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if !safeNode(ctx, n) {
			return
		}
		switch n.Kind {
		case parser.NodeIfStmt, parser.NodeShorthandIfStmt:
			for _, br := range parseIfBranches(ctx, n) {
				if br.cond == nil {
					continue
				}
				if _, ok := literalCondition(br.cond); ok {
					out = append(out, rawDiag{code: "constant-condition", message: "if condition is a constant literal", span: br.cond.Span})
				}
			}
		case parser.NodeWhileStmt, parser.NodeShorthandWhileStmt:
			cond := firstConditionNode(n)
			if cond != nil {
				if lit, ok := literalCondition(cond); ok && (lit == "false" || lit == "nil") {
					out = append(out, rawDiag{code: "constant-condition", message: "while condition is always false", span: cond.Span})
				}
			}
		case parser.NodeRepeatStmt:
			if cond := repeatConditionNode(n); cond != nil {
				if _, ok := literalCondition(cond); ok {
					out = append(out, rawDiag{code: "constant-condition", message: "repeat condition is a constant literal", span: cond.Span})
				}
			}
		}
	})
	return out
}

func firstConditionNode(n *parser.Node) *parser.Node {
	if n == nil {
		return nil
	}
	for _, ch := range n.Children() {
		if ch.Kind != parser.NodeBlock {
			return ch
		}
	}
	return nil
}

func repeatConditionNode(n *parser.Node) *parser.Node {
	if n == nil || n.Kind != parser.NodeRepeatStmt {
		return nil
	}
	kids := n.Children()
	if len(kids) >= 2 {
		return kids[len(kids)-1]
	}
	return nil
}

func ruleCyclomaticComplexity(ctx *Context) []rawDiag {
	var out []rawDiag
	max := ctx.Config.Lint.CyclomaticMaximumComplexity
	if max <= 0 {
		max = 40
	}
	// Count decisions with token-aware helper (and/or/elseif).
	var count func(n *parser.Node, skipFunctions bool) int
	count = func(n *parser.Node, skipFunctions bool) int {
		if n == nil {
			return 0
		}
		c := 0
		var visit func(*parser.Node)
		visit = func(x *parser.Node) {
			if x == nil {
				return
			}
			switch x.Kind {
			case parser.NodeFunctionExpr, parser.NodeFunctionStmt, parser.NodeLocalFunctionStmt:
				if skipFunctions && x != n {
					return
				}
			case parser.NodeIfStmt:
				c++
				for _, p := range x.Parts {
					if p.Node == nil && p.Token >= 0 && p.Token < len(ctx.Tree.Tokens) && ctx.Tree.Tokens[p.Token].Text == "elseif" {
						c++
					}
				}
			case parser.NodeShorthandIfStmt:
				c++
				for _, p := range x.Parts {
					if p.Node == nil && p.Token >= 0 && p.Token < len(ctx.Tree.Tokens) && ctx.Tree.Tokens[p.Token].Text == "elseif" {
						c++
					}
				}
			case parser.NodeWhileStmt, parser.NodeShorthandWhileStmt, parser.NodeNumericForStmt,
				parser.NodeGenericForStmt, parser.NodeRepeatStmt:
				c++
			case parser.NodeBinaryExpr:
				for _, p := range x.Parts {
					if p.Node == nil && p.Token >= 0 && p.Token < len(ctx.Tree.Tokens) {
						t := ctx.Tree.Tokens[p.Token].Text
						if t == "and" || t == "or" {
							c++
						}
					}
				}
			}
			for _, p := range x.Parts {
				if p.Node != nil {
					visit(p.Node)
				}
			}
		}
		visit(n)
		return c
	}
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeFunctionStmt && n.Kind != parser.NodeLocalFunctionStmt && n.Kind != parser.NodeFunctionExpr {
			return
		}
		if !safeNode(ctx, n) {
			return
		}
		body := childBlock(n)
		if body == nil {
			return
		}
		complexity := 1 + count(body, true)
		if complexity <= max {
			return
		}
		name := functionName(ctx, n)
		msg := fmt.Sprintf("function %s has cyclomatic complexity %d (maximum %d)", name, complexity, max)
		span := n.Span
		if idx := firstTokenIndex(ctx, n); idx >= 0 {
			span = ctx.Tree.Tokens[idx].Span
		}
		out = append(out, rawDiag{code: "cyclomatic-complexity", message: msg, span: span})
	})
	return out
}

func functionName(ctx *Context, n *parser.Node) string {
	if n == nil {
		return "<anonymous>"
	}
	if n.Kind == parser.NodeFunctionStmt {
		var sb strings.Builder
		pendingSep := ""
		for _, p := range n.Parts {
			if p.Node != nil {
				if p.Node.Kind == parser.NodeFunctionParams || p.Node.Kind == parser.NodeBlock {
					break
				}
				if p.Node.Kind == parser.NodeNameExpr {
					sb.WriteString(pendingSep)
					sb.WriteString(trimSpanText(ctx, p.Node.Span))
					pendingSep = ""
				}
				continue
			}
			if p.Token >= 0 && p.Token < len(ctx.Tree.Tokens) {
				if sep := ctx.Tree.Tokens[p.Token].Text; sep == "." || sep == ":" {
					pendingSep = sep
				}
			}
		}
		if sb.Len() > 0 {
			return sb.String()
		}
	}
	for _, ch := range n.Children() {
		if ch.Kind == parser.NodeNameExpr {
			if t := trimSpanText(ctx, ch.Span); t != "" {
				return t
			}
		}
	}
	return "<anonymous>"
}

func ruleParentheseConditions(ctx *Context) []rawDiag {
	var out []rawDiag
	check := func(cond *parser.Node) {
		if cond == nil || cond.Kind != parser.NodeParenExpr {
			return
		}
		kids := cond.Children()
		if len(kids) != 1 {
			return
		}
		if nodeHasComment(ctx, cond) {
			return
		}
		out = append(out, rawDiag{code: "parenthese-conditions", message: "redundant parentheses around condition", span: cond.Span})
	}
	walkParent(ctx, func(n, parent *parser.Node) {
		if !safeNode(ctx, n) {
			return
		}
		switch n.Kind {
		case parser.NodeIfStmt:
			for _, br := range parseIfBranches(ctx, n) {
				check(br.cond)
			}
		case parser.NodeWhileStmt:
			check(firstConditionNode(n))
		case parser.NodeRepeatStmt:
			check(repeatConditionNode(n))
		}
	})
	return out
}

func lineOfOffset(ctx *Context, off int) int {
	if ctx == nil || ctx.Tree == nil {
		return -1
	}
	return ctx.Tree.Lines.Line(off)
}

func ruleMultipleStatements(ctx *Context) []rawDiag {
	var out []rawDiag
	mode := ctx.Config.Lint.MultipleStatementsOneLineIf
	if mode == "" {
		mode = "breakReturnOnly"
	}
	exemptLine := map[int]bool{}
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind == parser.NodePrintShorthandStmt {
			exemptLine[lineOfOffset(ctx, n.Span.Start)] = true
		}
	})
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeBlock || !safeNode(ctx, n) {
			return
		}
		// Shorthand bodies are line-bounded by grammar; exempt.
		if parent != nil && (parent.Kind == parser.NodeShorthandIfStmt || parent.Kind == parser.NodeShorthandWhileStmt) {
			return
		}
		stmts := blockStatements(n)
		seenLine := map[int]*parser.Node{}
		for _, st := range stmts {
			if st == nil || st.Kind == parser.NodeEmptyStmt {
				continue
			}
			if st.Kind == parser.NodeShorthandIfStmt || st.Kind == parser.NodeShorthandWhileStmt {
				exemptLine[lineOfOffset(ctx, st.Span.Start)] = true
				continue
			}
			if st.Kind == parser.NodeIfStmt {
				line := lineOfOffset(ctx, st.Span.Start)
				if line == lineOfOffset(ctx, maxInt(st.Span.End-1, st.Span.Start)) {
					allowed := false
					switch mode {
					case "allow":
						allowed = true
					case "breakReturnOnly":
						body := childBlock(st)
						if body != nil {
							bs := blockStatements(body)
							if len(bs) == 1 && (bs[0].Kind == parser.NodeReturnStmt || bs[0].Kind == parser.NodeBreakStmt) {
								allowed = true
							}
						}
					}
					if !allowed {
						out = append(out, rawDiag{code: "multiple-statements", message: "one-line if statement is not allowed by the configured oneLineIf policy", span: st.Span})
						exemptLine[line] = true
					}
					// An allowed one-line if is exempt only as a policy
					// violation; it still counts as a statement so trailing
					// statements on the same line are diagnosed.
				}
			}
			line := lineOfOffset(ctx, st.Span.Start)
			if exemptLine[line] {
				continue
			}
			if prev, ok := seenLine[line]; ok {
				out = append(out, rawDiag{
					code: "multiple-statements", message: "multiple statements on one line",
					span: st.Span, related: []rawRelated{{span: prev.Span, message: "previous statement is here"}},
				})
			} else {
				seenLine[line] = st
			}
		}
	})
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func ruleMixedTable(ctx *Context) []rawDiag {
	var out []rawDiag
	walkParent(ctx, func(n, parent *parser.Node) {
		if n.Kind != parser.NodeTableExpr || !safeNode(ctx, n) {
			return
		}
		hasArray, hasKeyed := false, false
		for _, ch := range n.Children() {
			if ch.Kind != parser.NodeTableField {
				continue
			}
			if len(directTokenIndices(ch)) > 0 {
				hasKeyed = true
			} else {
				hasArray = true
			}
		}
		if hasArray && hasKeyed {
			out = append(out, rawDiag{code: "mixed-table", message: "table mixes array entries and keyed fields", span: n.Span})
		}
	})
	return out
}

func ruleUnnecessaryStringEscape(ctx *Context) []rawDiag {
	var out []rawDiag
	for _, tok := range ctx.Tree.Tokens {
		if tok.Kind != lexer.TokenString || tok.Invalid || len(tok.Text) < 2 {
			continue
		}
		quote := tok.Text[0]
		if quote != '"' && quote != '\'' {
			continue
		}
		inner := tok.Text[1 : len(tok.Text)-1]
		for i := 0; i < len(inner); i++ {
			if inner[i] != '\\' {
				continue
			}
			if i+1 >= len(inner) {
				break
			}
			i++
			esc := inner[i]
			if (quote == '"' && esc == '\'') || (quote == '\'' && esc == '"') {
				out = append(out, rawDiag{code: "unnecessary-string-escape", message: "unnecessary escape of " + string(esc) + " in string literal", span: tok.Span})
				break
			}
		}
	}
	return out
}

// Keep imports used.
var _ = catalog.Default
