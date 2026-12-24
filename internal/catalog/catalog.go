// Package catalog loads, validates, and exposes the embedded PICO-8 0.2.7 API
// catalog. The catalog is authored as LuaCATS meta-definition files plus a
// validated JSON manifest; it has no LSP dependencies.
package catalog

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/parser"
)

//go:embed data/*.lua data/manifest.json
var embeddedFS embed.FS

// Kind classifies a catalog entry.
type Kind string

const (
	KindFunction Kind = "function"
	KindMethod   Kind = "method"
	KindCallback Kind = "callback"
	KindAlias    Kind = "alias"
	KindClass    Kind = "class"
	KindEnum     Kind = "enum"
)

// Param is one documented function parameter.
type Param struct {
	Name        string
	Optional    bool
	Vararg      bool
	TypeText    string
	Type        *luacats.TypeExpr
	Description string
}

// Return is one documented return value.
type Return struct {
	TypeText    string
	Type        *luacats.TypeExpr
	Variadic    bool
	Description string
}

// Signature is one callable signature (primary or @overload).
type Signature struct {
	Params     []Param
	Returns    []Return
	DocComment string
	SourceText string
	Overload   bool
}

// Entry is one catalog symbol.
type Entry struct {
	Name             string
	Kind             Kind
	Category         string
	Summary          string
	ManualURL        string
	Notes            string
	Deprecated       bool
	DeprecatedNote   string
	MustUse          bool
	Callback         bool
	VariadicReturns  bool
	StringMethod     bool
	Receiver         string
	AliasType        *luacats.TypeExpr
	AliasTypeText    string
	Signatures       []Signature
	Examples         []string
	Fields           []luacats.FieldAnnotation
	ClassParent      string
	Doc              *luacats.DocBlock
	definitionSource string
}

// Catalog is an immutable embedded API catalog.
type Catalog struct {
	Symbols       map[string]*Entry
	Ordered       []*Entry
	Callbacks     []*Entry
	Globals       []*Entry
	StringMethods map[string]*Entry
}

// CallbackNames is the fixed set of PICO-8 cartridge callbacks.
var CallbackNames = []string{"_init", "_update", "_update60", "_draw"}

var callbackNameSet = map[string]bool{
	"_init": true, "_update": true, "_update60": true, "_draw": true,
}

var validCategories = map[string]bool{
	"system": true, "graphics": true, "tables": true, "input": true,
	"audio": true, "map": true, "memory": true, "math": true,
	"menu": true, "strings": true, "cartdata": true, "gpio": true,
	"lua": true, "callbacks": true, "types": true,
}

type manifest struct {
	SchemaVersion int                      `json:"schemaVersion"`
	Pico8Version  string                   `json:"pico8Version"`
	Entries       map[string]manifestEntry `json:"entries"`
}

type manifestEntry struct {
	Category        string   `json:"category"`
	ManualURL       string   `json:"manualURL"`
	Callback        bool     `json:"callback"`
	VariadicReturns bool     `json:"variadicReturns"`
	StringMethod    bool     `json:"stringMethod"`
	Deprecated      bool     `json:"deprecated"`
	MustUse         bool     `json:"mustUse"`
	Notes           string   `json:"notes"`
	Examples        []string `json:"examples"`
}

var (
	loadOnce sync.Once
	loaded   *Catalog
	loadErr  error
)

// Load returns the embedded catalog, parsing and validating it once.
func Load() (*Catalog, error) {
	loadOnce.Do(func() {
		loaded, loadErr = loadFS(embeddedFS, "data")
	})
	return loaded, loadErr
}

// Default returns the embedded catalog, panicking if the embedded data is
// invalid (a build-time invariant enforced by tests).
func Default() *Catalog {
	c, err := Load()
	if err != nil {
		panic("invalid embedded PICO-8 catalog: " + err.Error())
	}
	return c
}

// LoadFS parses and validates catalog files from fsys (root containing
// *.lua and manifest.json). It is primarily useful for tests.
func LoadFS(fsys fs.FS) (*Catalog, error) { return loadFS(fsys, ".") }

func loadFS(fsys fs.FS, dir string) (*Catalog, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	manifestRaw, err := fs.ReadFile(fsys, path.Join(dir, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	defFiles := map[string][]byte{}
	var names []string
	for _, de := range entries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".lua") {
			continue
		}
		data, err := fs.ReadFile(fsys, path.Join(dir, de.Name()))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", de.Name(), err)
		}
		defFiles[de.Name()] = data
		names = append(names, de.Name())
	}
	sort.Strings(names)
	ordered := make([][]byte, 0, len(names))
	for _, name := range names {
		ordered = append(ordered, defFiles[name])
	}
	return buildCatalog(names, ordered, manifestRaw)
}

func checkDuplicateJSONKeys(raw []byte) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	return checkJSONValue(dec)
}

func checkJSONValue(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := keyTok.(string)
			if !ok {
				return fmt.Errorf("invalid object key")
			}
			lowerKey := strings.ToLower(key)
			if seen[lowerKey] {
				return fmt.Errorf("duplicate key %q", key)
			}
			seen[lowerKey] = true
			if err := checkJSONValue(dec); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	case '[':
		for dec.More() {
			if err := checkJSONValue(dec); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	}
	return nil
}

func buildCatalog(names []string, sources [][]byte, manifestRaw []byte) (*Catalog, error) {
	var man manifest
	dec := json.NewDecoder(strings.NewReader(string(manifestRaw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&man); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("manifest.json: trailing data")
	}
	if err := checkDuplicateJSONKeys(manifestRaw); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	if man.SchemaVersion != 1 {
		return nil, fmt.Errorf("manifest.json: unsupported schemaVersion %d (want 1)", man.SchemaVersion)
	}
	if man.Pico8Version != "0.2.7" {
		return nil, fmt.Errorf("manifest.json: pico8Version = %q (want 0.2.7)", man.Pico8Version)
	}
	if man.Entries == nil {
		return nil, fmt.Errorf("manifest.json: missing entries")
	}

	var allDefs []luacats.Definition
	for i, src := range sources {
		file, err := luacats.ParseDefinitionFile(names[i], src)
		if err != nil {
			return nil, err
		}
		if !file.Meta {
			return nil, fmt.Errorf("%s: missing ---@meta header", names[i])
		}
		allDefs = append(allDefs, file.Definitions...)
	}

	cat := &Catalog{
		Symbols:       map[string]*Entry{},
		StringMethods: map[string]*Entry{},
	}
	definedNames := map[string]bool{}
	type classFieldDef struct {
		className string
		field     luacats.FieldAnnotation
		doc       *luacats.DocBlock
	}
	var classFields []classFieldDef
	for _, def := range allDefs {
		switch def.Kind {
		case luacats.DefFunction, luacats.DefMethod:
			if err := validateLowerName(def.Name); err != nil {
				return nil, fmt.Errorf("definition %q: %w", def.Name, err)
			}
			if definedNames[def.Name] {
				return nil, fmt.Errorf("duplicate catalog definition %q", def.Name)
			}
			manifestKey := def.Name
			qualifiedKey := def.ClassName + ":" + def.Name
			m, ok := man.Entries[manifestKey]
			if !ok && def.Kind == luacats.DefMethod {
				if qm, qok := man.Entries[qualifiedKey]; qok {
					m, ok, manifestKey = qm, true, qualifiedKey
				}
			}
			if !ok {
				return nil, fmt.Errorf("catalog definition %q has no manifest entry", def.Name)
			}
			if manifestKey != def.Name {
				definedNames[manifestKey] = true
			}
			definedNames[def.Name] = true
			if def.Kind == luacats.DefMethod {
				if def.ClassName != "string" {
					return nil, fmt.Errorf("catalog method %q: only string methods are supported", def.Name)
				}
				if !m.StringMethod {
					return nil, fmt.Errorf("string method %q must set stringMethod: true in manifest", def.Name)
				}
				entry, err := buildFunctionEntry(def, m)
				if err != nil {
					return nil, fmt.Errorf("catalog %q: %w", def.Name, err)
				}
				entry.Kind = KindMethod
				entry.StringMethod = true
				entry.Receiver = "string"
				cat.StringMethods[def.Name] = entry
				if manifestKey != def.Name {
					// Account for the qualified manifest key whose entry is stored
					// under the canonical method name in StringMethods.
					definedNames[manifestKey] = true
				}
				continue
			}
			if m.StringMethod {
				return nil, fmt.Errorf("catalog function %q sets stringMethod but is not declared on the string class", def.Name)
			}
			entry, err := buildFunctionEntry(def, m)
			if err != nil {
				return nil, fmt.Errorf("catalog %q: %w", def.Name, err)
			}
			if err := addEntry(cat, entry); err != nil {
				return nil, err
			}
		case luacats.DefAlias:
			if err := validateLowerName(def.Name); err != nil {
				return nil, fmt.Errorf("alias %q: %w", def.Name, err)
			}
			if definedNames[def.Name] {
				return nil, fmt.Errorf("duplicate catalog definition %q", def.Name)
			}
			definedNames[def.Name] = true
			m, ok := man.Entries[def.Name]
			if !ok {
				return nil, fmt.Errorf("catalog alias %q has no manifest entry", def.Name)
			}
			entry := &Entry{
				Name: def.Name, Kind: KindAlias, Category: m.Category,
				Summary: def.Doc.Summary(), ManualURL: m.ManualURL, Notes: m.Notes,
				Deprecated: m.Deprecated, Examples: append([]string(nil), m.Examples...),
				Callback: m.Callback, StringMethod: m.StringMethod, Doc: def.Doc,
			}
			if def.Alias != nil {
				entry.AliasType = def.Alias.Type
				entry.AliasTypeText = def.Alias.TypeText
			}
			if err := addEntry(cat, entry); err != nil {
				return nil, err
			}
		case luacats.DefClass:
			if err := validateLowerName(def.Name); err != nil {
				return nil, fmt.Errorf("class %q: %w", def.Name, err)
			}
			if definedNames[def.Name] {
				return nil, fmt.Errorf("duplicate catalog definition %q", def.Name)
			}
			definedNames[def.Name] = true
			m, ok := man.Entries[def.Name]
			if !ok {
				return nil, fmt.Errorf("catalog class %q has no manifest entry", def.Name)
			}
			entry := &Entry{
				Name: def.Name, Kind: KindClass, Category: m.Category,
				Summary: def.Doc.Summary(), ManualURL: m.ManualURL, Notes: m.Notes,
				Deprecated: m.Deprecated, Examples: append([]string(nil), m.Examples...),
				Callback: m.Callback, StringMethod: m.StringMethod,
				Doc: def.Doc, Fields: append([]luacats.FieldAnnotation(nil), def.Fields...),
			}
			if def.Class != nil {
				entry.ClassParent = def.Class.Parent
			}
			if err := addEntry(cat, entry); err != nil {
				return nil, err
			}
			for _, field := range def.Fields {
				classFields = append(classFields, classFieldDef{className: def.Name, field: field, doc: def.Doc})
			}
		case luacats.DefEnum:
			if err := validateLowerName(def.Name); err != nil {
				return nil, fmt.Errorf("enum %q: %w", def.Name, err)
			}
			if definedNames[def.Name] {
				return nil, fmt.Errorf("duplicate catalog definition %q", def.Name)
			}
			definedNames[def.Name] = true
			m, ok := man.Entries[def.Name]
			if !ok {
				return nil, fmt.Errorf("catalog enum %q has no manifest entry", def.Name)
			}
			entry := &Entry{
				Name: def.Name, Kind: KindEnum, Category: m.Category,
				Summary: def.Doc.Summary(), ManualURL: m.ManualURL, Notes: m.Notes,
				Deprecated: m.Deprecated, Examples: append([]string(nil), m.Examples...),
				Callback: m.Callback, StringMethod: m.StringMethod,
				Doc: def.Doc, Fields: append([]luacats.FieldAnnotation(nil), def.Fields...),
			}
			if err := addEntry(cat, entry); err != nil {
				return nil, err
			}
		}
	}

	// String-class fields become string-method entries (probe API-001 shows no
	// methods in PICO-8 0.2.7, but the loader path is covered by tests).
	for _, cf := range classFields {
		if cf.className != "string" {
			continue
		}
		if err := validateLowerName(cf.field.Name); err != nil {
			return nil, fmt.Errorf("string method %q: %w", cf.field.Name, err)
		}
		m, ok := man.Entries[cf.field.Name]
		if !ok {
			return nil, fmt.Errorf("string method %q has no manifest entry", cf.field.Name)
		}
		if !m.StringMethod {
			return nil, fmt.Errorf("string method %q manifest entry must set stringMethod: true", cf.field.Name)
		}
		entry, err := buildStringMethodEntry(cf.field, m, cf.doc)
		if err != nil {
			return nil, fmt.Errorf("string method %q: %w", cf.field.Name, err)
		}
		if definedNames[entry.Name] {
			return nil, fmt.Errorf("duplicate catalog definition %q", entry.Name)
		}
		definedNames[entry.Name] = true
		// String methods are not in Symbols/global entries; they remain
		// available through StringMethods. They still participate in the
		// manifest-definition bijection check below.
		cat.StringMethods[entry.Name] = entry
	}

	for name, m := range man.Entries {
		if !definedNames[name] {
			return nil, fmt.Errorf("manifest entry %q has no catalog definition", name)
		}
		if m.StringMethod && cat.StringMethods[name] == nil && cat.StringMethods[strings.TrimPrefix(name, "string:")] == nil {
			return nil, fmt.Errorf("manifest entry %q marks stringMethod but no string method definition exists", name)
		}
	}
	if len(cat.StringMethods) > 0 {
		// Keep manifest bijection accounting for method keys.
		for name := range cat.StringMethods {
			definedNames[name] = true
		}
	}
	for name := range man.Entries {
		if !definedNames[name] {
			return nil, fmt.Errorf("manifest entry %q has no catalog definition", name)
		}
	}

	// Validate every entry and type reference.
	for _, e := range cat.Ordered {
		if err := validateEntry(cat, e); err != nil {
			return nil, fmt.Errorf("catalog %q: %w", e.Name, err)
		}
	}
	for _, e := range cat.StringMethods {
		if err := validateEntry(cat, e); err != nil {
			return nil, fmt.Errorf("catalog string method %q: %w", e.Name, err)
		}
	}
	// Callback set must be exactly the fixed set.
	seenCallbacks := map[string]bool{}
	for _, e := range cat.Callbacks {
		if !callbackNameSet[e.Name] {
			return nil, fmt.Errorf("callback %q is not in the fixed callback set", e.Name)
		}
		seenCallbacks[e.Name] = true
	}
	for _, name := range CallbackNames {
		if !seenCallbacks[name] {
			return nil, fmt.Errorf("missing callback catalog entry %q", name)
		}
	}
	// Deterministic ordering.
	sort.SliceStable(cat.Ordered, func(i, j int) bool { return cat.Ordered[i].Name < cat.Ordered[j].Name })
	cat.Callbacks = append([]*Entry(nil), cat.Callbacks...)
	sort.SliceStable(cat.Callbacks, func(i, j int) bool { return cat.Callbacks[i].Name < cat.Callbacks[j].Name })
	sort.SliceStable(cat.Globals, func(i, j int) bool { return cat.Globals[i].Name < cat.Globals[j].Name })
	return cat, nil
}

func validateLowerName(name string) error {
	if name == "" {
		return fmt.Errorf("empty name")
	}
	if strings.ToLower(name) != name {
		return fmt.Errorf("catalog names must be canonical lowercase, got %q", name)
	}
	return nil
}

func addEntry(cat *Catalog, e *Entry) error {
	if _, exists := cat.Symbols[e.Name]; exists {
		return fmt.Errorf("duplicate catalog entry %q", e.Name)
	}
	cat.Symbols[e.Name] = e
	cat.Ordered = append(cat.Ordered, e)
	switch e.Kind {
	case KindFunction, KindCallback:
		cat.Globals = append(cat.Globals, e)
		if e.Kind == KindCallback {
			cat.Callbacks = append(cat.Callbacks, e)
		}
	}
	return nil
}

func buildFunctionEntry(def luacats.Definition, m manifestEntry) (*Entry, error) {
	doc := def.Doc
	summary := doc.Summary()
	if summary == "" {
		return nil, fmt.Errorf("missing summary doc comment")
	}
	paramTags := map[string]luacats.ParamAnnotation{}
	for _, tag := range doc.TagsNamed("param") {
		pa, err := luacats.ParseParamTag(tag)
		if err != nil {
			return nil, err
		}
		if _, dup := paramTags[pa.Name]; dup {
			return nil, fmt.Errorf("duplicate @param %q", pa.Name)
		}
		paramTags[pa.Name] = pa
	}
	params := make([]Param, 0, len(def.Params))
	for _, name := range def.Params {
		pa, ok := paramTags[name]
		if !ok {
			return nil, fmt.Errorf("missing @param annotation for %q", name)
		}
		delete(paramTags, name)
		params = append(params, Param{
			Name: name, Optional: pa.Optional, Vararg: pa.Vararg || name == "...",
			TypeText: pa.TypeText, Type: pa.Type, Description: pa.Description,
		})
	}
	if len(paramTags) > 0 {
		var extra []string
		for name := range paramTags {
			extra = append(extra, name)
		}
		sort.Strings(extra)
		return nil, fmt.Errorf("@param annotation(s) not in declaration: %s", strings.Join(extra, ", "))
	}
	returns := make([]Return, 0)
	for _, tag := range doc.TagsNamed("return") {
		ra, err := luacats.ParseReturnTag(tag)
		if err != nil {
			return nil, err
		}
		returns = append(returns, Return{
			TypeText: ra.TypeText, Type: ra.Type, Variadic: ra.Variadic, Description: ra.Description,
		})
	}
	primary := Signature{
		Params: params, Returns: returns, DocComment: summary, SourceText: strings.TrimSpace(def.Source),
	}
	sigs := []Signature{primary}
	for _, tag := range doc.TagsNamed("overload") {
		ft, err := luacats.ParseOverloadTag(tag)
		if err != nil {
			return nil, err
		}
		sig, err := signatureFromFuncType(ft)
		if err != nil {
			return nil, fmt.Errorf("@overload: %w", err)
		}
		sig.DocComment = summary
		sig.Overload = true
		sigs = append(sigs, sig)
	}
	if err := validateSignatureShapes(sigs); err != nil {
		return nil, err
	}
	// Reuse primary parameter documentation for overload parameters with the
	// same name when the function type itself carries no prose.
	primaryParamDocs := map[string]string{}
	for _, p := range primary.Params {
		if p.Description != "" {
			primaryParamDocs[p.Name] = p.Description
		}
	}
	for si := range sigs {
		if si == 0 {
			continue
		}
		for pi := range sigs[si].Params {
			if sigs[si].Params[pi].Description == "" {
				if d := primaryParamDocs[sigs[si].Params[pi].Name]; d != "" {
					sigs[si].Params[pi].Description = d
				}
			}
		}
	}
	depTag, hasDep := doc.Tag("deprecated")
	entry := &Entry{
		Name: def.Name, Category: m.Category, Summary: summary,
		ManualURL: m.ManualURL, Notes: m.Notes,
		Deprecated: m.Deprecated || hasDep, DeprecatedNote: strings.TrimSpace(depTag.Args),
		MustUse:  m.MustUse,
		Callback: m.Callback, VariadicReturns: m.VariadicReturns, StringMethod: m.StringMethod,
		Signatures: sigs, Examples: append([]string(nil), m.Examples...), Doc: doc,
		definitionSource: def.Source,
	}
	entry.Kind = KindFunction
	if def.Kind == luacats.DefMethod || m.StringMethod {
		entry.Kind = KindMethod
	}
	if m.Callback {
		if !callbackNameSet[def.Name] {
			return nil, fmt.Errorf("manifest marks callback on non-callback name")
		}
		entry.Kind = KindCallback
		entry.Callback = true
	}
	if callbackNameSet[def.Name] && !m.Callback {
		return nil, fmt.Errorf("callback %q must set callback: true in manifest", def.Name)
	}
	// String methods require a string receiver marker; global methods are not
	// supported by this catalog.
	if entry.StringMethod && !m.Callback {
		entry.Receiver = "string"
	}
	return entry, nil
}

func buildStringMethodEntry(field luacats.FieldAnnotation, m manifestEntry, doc *luacats.DocBlock) (*Entry, error) {
	if field.Type == nil || field.Type.Kind != luacats.TypeFunction {
		return nil, fmt.Errorf("string method field must use a function type")
	}
	sig, err := signatureFromFuncType(field.Type)
	if err != nil {
		return nil, err
	}
	summary := strings.TrimSpace(field.Description)
	if summary == "" && doc != nil {
		summary = doc.Summary()
	}
	if summary == "" {
		return nil, fmt.Errorf("missing summary")
	}
	sig.DocComment = summary
	if len(sig.Params) > 0 && sig.Params[0].Name == "self" {
		sig.Params = sig.Params[1:]
	}
	if err := validateSignatureShapes([]Signature{sig}); err != nil {
		return nil, err
	}
	return &Entry{
		Name: field.Name, Kind: KindMethod, Category: m.Category, Summary: summary,
		ManualURL: m.ManualURL, Notes: m.Notes, Deprecated: m.Deprecated,
		MustUse:  m.MustUse,
		Callback: m.Callback, VariadicReturns: m.VariadicReturns,
		StringMethod: true, Receiver: "string", Signatures: []Signature{sig},
		Examples: append([]string(nil), m.Examples...), Doc: doc,
	}, nil
}

func signatureFromFuncType(ft *luacats.TypeExpr) (Signature, error) {
	if ft == nil || ft.Kind != luacats.TypeFunction {
		return Signature{}, fmt.Errorf("expected function type")
	}
	var params []Param
	for _, p := range ft.Params {
		pt := p.Type
		if pt == nil {
			pt = &luacats.TypeExpr{Kind: luacats.TypeNamed, Name: "any", Raw: "any"}
		}
		params = append(params, Param{
			Name: p.Name, Optional: p.Optional, Vararg: p.Vararg,
			TypeText: pt.Raw, Type: pt,
		})
	}
	var returns []Return
	for _, r := range ft.Returns {
		returns = append(returns, Return{TypeText: r.Raw, Type: r})
	}
	return Signature{Params: params, Returns: returns, SourceText: ft.Raw}, nil
}

func validateSignatureShapes(sigs []Signature) error {
	seen := map[string]bool{}
	for si, sig := range sigs {
		seenParams := map[string]bool{}
		var shape []string
		for pi, p := range sig.Params {
			if p.Name == "" {
				return fmt.Errorf("signature %d parameter %d has empty name", si, pi)
			}
			if seenParams[p.Name] && p.Name != "..." {
				return fmt.Errorf("signature %d has duplicate parameter %q", si, p.Name)
			}
			seenParams[p.Name] = true
			if p.Vararg && pi != len(sig.Params)-1 {
				return fmt.Errorf("signature %d vararg must be last", si)
			}
			if p.Name == "..." && !p.Vararg {
				return fmt.Errorf("signature %d '...' must be vararg", si)
			}
			if p.Type == nil {
				return fmt.Errorf("signature %d parameter %q has no parsed type", si, p.Name)
			}
			shape = append(shape, fmt.Sprintf("%t:%t:%s", p.Optional, p.Vararg, p.TypeText))
		}
		for _, r := range sig.Returns {
			if r.Type == nil {
				return fmt.Errorf("signature %d return has no parsed type", si)
			}
		}
		key := strings.Join(shape, ",")
		if seen[key] {
			return fmt.Errorf("duplicate overload with identical parameter shape %q", key)
		}
		seen[key] = true
	}
	return nil
}

func validateEntry(cat *Catalog, e *Entry) error {
	if e.Name == "" || e.Summary == "" {
		return fmt.Errorf("missing name or summary")
	}
	if !validCategories[e.Category] {
		return fmt.Errorf("invalid category %q", e.Category)
	}
	if err := validateManualURL(e.ManualURL); err != nil {
		return err
	}
	if e.Kind != KindCallback && e.Callback {
		return fmt.Errorf("callback marker is only valid on callback entries")
	}
	if e.Kind != KindMethod && e.StringMethod {
		return fmt.Errorf("stringMethod marker is only valid on method entries")
	}
	if e.MustUse && e.Kind != KindFunction {
		return fmt.Errorf("mustUse marker is only valid on function entries")
	}
	if e.Kind == KindClass && e.ClassParent != "" {
		if err := validateNamedType(cat, e.ClassParent); err != nil {
			return fmt.Errorf("class parent: %w", err)
		}
	}
	if e.Kind == KindAlias {
		if e.AliasType == nil {
			return fmt.Errorf("alias missing type")
		}
		if err := validateTypeRefs(cat, e.AliasType); err != nil {
			return err
		}
	}
	for _, sig := range e.Signatures {
		for _, p := range sig.Params {
			if err := validateTypeRefs(cat, p.Type); err != nil {
				return fmt.Errorf("param %q: %w", p.Name, err)
			}
		}
		for _, r := range sig.Returns {
			if err := validateTypeRefs(cat, r.Type); err != nil {
				return fmt.Errorf("return: %w", err)
			}
		}
	}
	for _, field := range e.Fields {
		if field.Type == nil {
			return fmt.Errorf("field %q has no parsed type", field.Name)
		}
		if err := validateTypeRefs(cat, field.Type); err != nil {
			return fmt.Errorf("field %q: %w", field.Name, err)
		}
	}
	for _, ex := range e.Examples {
		if strings.TrimSpace(ex) == "" {
			return fmt.Errorf("empty example snippet")
		}
		if tree := parser.Parse([]byte(ex)); len(tree.Diagnostics) != 0 {
			return fmt.Errorf("example snippet has syntax errors: %q", ex)
		}
	}
	return nil
}

func validateManualURL(raw string) error {
	if raw == "" {
		return fmt.Errorf("missing manualURL")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid manualURL %q: %w", raw, err)
	}
	if u.Scheme != "https" || u.Host == "" || u.Fragment == "" || !strings.Contains(u.Path, "pico-8_manual.html") {
		return fmt.Errorf("manualURL %q must be an absolute manual URL with a section anchor", raw)
	}
	return nil
}

func validateTypeRefs(cat *Catalog, expr *luacats.TypeExpr) error {
	if expr == nil {
		return nil
	}
	for _, name := range expr.NamedTypes() {
		if err := validateNamedType(cat, name); err != nil {
			return err
		}
	}
	return nil
}

func validateNamedType(cat *Catalog, name string) error {
	if luacats.IsPrimitiveType(name) {
		return nil
	}
	if entry, ok := cat.Symbols[name]; ok &&
		(entry.Kind == KindAlias || entry.Kind == KindClass || entry.Kind == KindEnum) {
		return nil
	}
	return fmt.Errorf("unresolved type reference %q", name)
}

// Lookup returns the catalog entry for the exact canonical name (case-sensitive
// per PICO-8 identifier rules ID-001/ID-002), or nil.
func (c *Catalog) Lookup(name string) *Entry {
	if c == nil {
		return nil
	}
	return c.Symbols[name]
}

// LookupStringMethod returns the string method entry for an exact name.
func (c *Catalog) LookupStringMethod(name string) *Entry {
	if c == nil {
		return nil
	}
	return c.StringMethods[name]
}

// RuntimeEntries returns global functions and callbacks in canonical order.
// Type-only aliases/classes are excluded.
func (c *Catalog) RuntimeEntries() []*Entry {
	if c == nil {
		return nil
	}
	return c.Globals
}

// SignatureLabel formats a canonical signature label for completion/hover and
// signature help. The optional variadicReturns flag appends "..." to the final
// return type.
func SignatureLabel(name string, sig Signature, variadicReturns bool) string {
	parts := make([]string, 0, len(sig.Params))
	for _, p := range sig.Params {
		switch {
		case p.Vararg || p.Name == "...":
			parts = append(parts, "...")
		case p.Optional:
			parts = append(parts, "["+p.Name+"]")
		default:
			parts = append(parts, p.Name)
		}
	}
	label := name + "(" + strings.Join(parts, ", ") + ")"
	if len(sig.Returns) > 0 {
		rets := make([]string, 0, len(sig.Returns))
		for i, r := range sig.Returns {
			t := r.TypeText
			if t == "" && r.Type != nil {
				t = r.Type.Raw
			}
			if t == "" {
				t = "any"
			}
			if r.Variadic || (variadicReturns && i == len(sig.Returns)-1) {
				t += "..."
			}
			rets = append(rets, t)
		}
		label += " → " + strings.Join(rets, ", ")
	}
	return label
}

// ParamLabels returns the exact parameter substrings used in SignatureLabel in
// declaration order.
func ParamLabels(sig Signature) []string {
	out := make([]string, 0, len(sig.Params))
	for _, p := range sig.Params {
		switch {
		case p.Vararg || p.Name == "...":
			out = append(out, "...")
		case p.Optional:
			out = append(out, "["+p.Name+"]")
		default:
			out = append(out, p.Name)
		}
	}
	return out
}

// PrimaryDetail returns the canonical primary signature label for completion
// item detail strings.
func (e *Entry) PrimaryDetail() string {
	if e == nil || len(e.Signatures) == 0 {
		if e != nil && e.Kind == KindAlias {
			return "alias " + e.AliasTypeText
		}
		return ""
	}
	return SignatureLabel(e.Name, e.Signatures[0], e.VariadicReturns)
}

// SummaryMarkdown returns completion documentation: summary, optional
// deprecation note, and manual link.
func (e *Entry) SummaryMarkdown() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(strings.TrimSpace(e.Summary))
	if e.Deprecated {
		b.WriteString("\n\n**Deprecated.**")
		if strings.TrimSpace(e.DeprecatedNote) != "" {
			b.WriteString(" " + strings.TrimSpace(e.DeprecatedNote))
		}
	}
	if e.ManualURL != "" {
		b.WriteString("\n\n[PICO-8 manual](" + e.ManualURL + ")")
	}
	return b.String()
}

// HoverMarkdown formats the Phase 3 API symbol hover.
func (c *Catalog) HoverMarkdown(e *Entry) string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	if e.Kind == KindAlias || e.Kind == KindClass || e.Kind == KindEnum {
		b.WriteString("```lua\n")
		switch e.Kind {
		case KindAlias:
			b.WriteString("---@alias " + e.Name + " " + e.AliasTypeText)
		case KindClass:
			b.WriteString("---@class " + e.Name)
			if e.ClassParent != "" {
				b.WriteString(" : " + e.ClassParent)
			}
		case KindEnum:
			b.WriteString("---@enum " + e.Name)
		}
		b.WriteString("\n```\n\n")
		b.WriteString(strings.TrimSpace(e.Summary))
		if e.Deprecated {
			b.WriteString("\n\n**Deprecated.**")
			if strings.TrimSpace(e.DeprecatedNote) != "" {
				b.WriteString(" " + strings.TrimSpace(e.DeprecatedNote))
			}
		}
		if strings.TrimSpace(e.Notes) != "" {
			b.WriteString("\n\n" + strings.TrimSpace(e.Notes))
		}
		if e.ManualURL != "" {
			b.WriteString("\n\n[PICO-8 manual](" + e.ManualURL + ")")
		}
		return b.String()
	}
	b.WriteString("```lua\n")
	for i, sig := range e.Signatures {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(SignatureLabel(e.Name, sig, e.VariadicReturns))
	}
	b.WriteString("\n```\n\n")
	b.WriteString(strings.TrimSpace(e.Summary))
	if e.Deprecated {
		b.WriteString("\n\n**Deprecated.**")
		if strings.TrimSpace(e.DeprecatedNote) != "" {
			b.WriteString(" " + strings.TrimSpace(e.DeprecatedNote))
		}
	}
	if len(e.Signatures) > 0 && len(e.Signatures[0].Params) > 0 {
		hasDesc := false
		for _, p := range e.Signatures[0].Params {
			if strings.TrimSpace(p.Description) != "" {
				hasDesc = true
				break
			}
		}
		if hasDesc {
			b.WriteString("\n\n**Parameters**\n")
			for _, p := range e.Signatures[0].Params {
				if strings.TrimSpace(p.Description) == "" {
					continue
				}
				b.WriteString("- `" + p.Name + "` (`" + p.TypeText + "`): " + strings.TrimSpace(p.Description) + "\n")
			}
			// Remove the extra trailing newline for a compact block.
			s := b.String()
			s = strings.TrimSuffix(s, "\n")
			b.Reset()
			b.WriteString(s)
		}
	}
	if len(e.Signatures) > 0 && len(e.Signatures[0].Returns) > 0 {
		hasDesc := false
		for _, r := range e.Signatures[0].Returns {
			if strings.TrimSpace(r.Description) != "" {
				hasDesc = true
				break
			}
		}
		if hasDesc {
			b.WriteString("\n\n**Returns**\n")
			for _, r := range e.Signatures[0].Returns {
				if strings.TrimSpace(r.Description) == "" {
					continue
				}
				b.WriteString("- `" + r.TypeText + "`: " + strings.TrimSpace(r.Description) + "\n")
			}
			s := b.String()
			s = strings.TrimSuffix(s, "\n")
			b.Reset()
			b.WriteString(s)
		}
	}
	if strings.TrimSpace(e.Notes) != "" {
		b.WriteString("\n\n" + strings.TrimSpace(e.Notes))
	}
	// Include referenced pseudo-enum code notes.
	var aliasNotes []string
	seenAlias := map[string]bool{}
	for _, sig := range e.Signatures {
		for _, p := range sig.Params {
			if p.Type == nil {
				continue
			}
			for _, name := range p.Type.NamedTypes() {
				if seenAlias[name] || name == e.Name {
					continue
				}
				if ae := c.Lookup(name); ae != nil && ae.Kind == KindAlias && strings.TrimSpace(ae.Notes) != "" {
					seenAlias[name] = true
					aliasNotes = append(aliasNotes, ae.Notes)
				}
			}
		}
		for _, r := range sig.Returns {
			if r.Type == nil {
				continue
			}
			for _, name := range r.Type.NamedTypes() {
				if seenAlias[name] || name == e.Name {
					continue
				}
				if ae := c.Lookup(name); ae != nil && ae.Kind == KindAlias && strings.TrimSpace(ae.Notes) != "" {
					seenAlias[name] = true
					aliasNotes = append(aliasNotes, ae.Notes)
				}
			}
		}
	}
	for _, note := range aliasNotes {
		b.WriteString("\n\n" + note)
	}
	if e.ManualURL != "" {
		b.WriteString("\n\n[PICO-8 manual](" + e.ManualURL + ")")
	}
	return b.String()
}
