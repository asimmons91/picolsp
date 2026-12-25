package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/editing"
	"github.com/asimmons91/picolsp/internal/version"
	"github.com/asimmons91/picolsp/internal/workspace"
)

const (
	// MethodPicolspEnter is the optional smart-Enter helper request.
	MethodPicolspEnter = "picolsp/enter"

	enterStatusApply = "apply"
	enterStatusPass  = "pass"
)

// EnterTextDocument identifies the documented version for a helper request.
type EnterTextDocument struct {
	URI     string `json:"uri"`
	Version int    `json:"version"`
}

// EnterOptions controls the indentation inserted by the helper.
type EnterOptions struct {
	TabSize      int  `json:"tabSize"`
	InsertSpaces bool `json:"insertSpaces"`
}

// EnterParams is the picolsp/enter request payload.
type EnterParams struct {
	TextDocument EnterTextDocument `json:"textDocument"`
	Position     protocol.Position `json:"position"`
	Options      EnterOptions      `json:"options"`
}

// EnterResponse is the picolsp/enter result payload.
type EnterResponse struct {
	ProtocolVersion int                 `json:"protocolVersion"`
	Status          string              `json:"status"`
	Edits           []protocol.TextEdit `json:"edits,omitempty"`
	Cursor          *protocol.Position  `json:"cursor,omitempty"`
}

type enterWireParams struct {
	TextDocument *struct {
		URI     *string `json:"uri"`
		Version *int    `json:"version"`
	} `json:"textDocument"`
	Position *struct {
		Line      *int `json:"line"`
		Character *int `json:"character"`
	} `json:"position"`
	Options *struct {
		TabSize      *int  `json:"tabSize"`
		InsertSpaces *bool `json:"insertSpaces"`
	} `json:"options"`
}

func parseClientEditingCapability(raw protocol.LSPAny) (versions []int, ok bool) {
	data := bytes.TrimSpace([]byte(raw))
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return nil, false
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil || root == nil {
		return nil, false
	}
	picoRaw, ok := root["picolsp"]
	if !ok {
		return nil, false
	}
	var pico map[string]json.RawMessage
	if err := json.Unmarshal(picoRaw, &pico); err != nil || pico == nil {
		return nil, false
	}
	editingRaw, ok := pico["editing"]
	if !ok {
		return nil, false
	}
	var editingObj map[string]json.RawMessage
	if err := json.Unmarshal(editingRaw, &editingObj); err != nil || editingObj == nil {
		return nil, false
	}
	versionsRaw, ok := editingObj["versions"]
	if !ok {
		return nil, false
	}
	if err := json.Unmarshal(versionsRaw, &versions); err != nil || len(versions) == 0 {
		return nil, false
	}
	seen := make(map[int]bool, len(versions))
	for _, v := range versions {
		if v <= 0 || seen[v] {
			return nil, false
		}
		seen[v] = true
	}
	return versions, true
}

func highestCommonEditingVersion(clientVersions, serverVersions []int) int {
	best := 0
	for _, cv := range clientVersions {
		for _, sv := range serverVersions {
			if cv == sv && cv > best {
				best = cv
			}
		}
	}
	return best
}

func negotiateEditingProtocol(clientCap protocol.LSPAny) bool {
	versions, ok := parseClientEditingCapability(clientCap)
	if !ok {
		return false
	}
	return highestCommonEditingVersion(versions, version.EditingProtocolVersions()) > 0
}

func mergePicolspExperimentalCapability(capabilities *protocol.ServerCapabilities, key string, value any) {
	payload := map[string]any{}
	if len(capabilities.Experimental) > 0 {
		_ = json.Unmarshal(capabilities.Experimental, &payload)
	}
	pico, _ := payload["picolsp"].(map[string]any)
	if pico == nil {
		pico = map[string]any{}
	}
	pico[key] = value
	payload["picolsp"] = pico
	if raw, err := json.Marshal(payload); err == nil {
		capabilities.Experimental = protocol.LSPAny(raw)
	}
}

func addEditingCapabilities(capabilities *protocol.ServerCapabilities) {
	mergePicolspExperimentalCapability(capabilities, "editing", map[string]any{
		"versions": version.EditingProtocolVersions(),
	})
}

func rawCustomParams(params any) ([]byte, error) {
	switch p := params.(type) {
	case protocol.LSPAny:
		return bytes.TrimSpace([]byte(p)), nil
	case []byte:
		return bytes.TrimSpace(p), nil
	case nil:
		return nil, errors.New("missing params")
	default:
		raw, err := json.Marshal(p)
		return bytes.TrimSpace(raw), err
	}
}

func decodeEnterParams(params any) (EnterParams, error) {
	raw, err := rawCustomParams(params)
	if err != nil || len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		if err == nil {
			err = errors.New("missing params")
		}
		return EnterParams{}, err
	}
	var wire enterWireParams
	if err := json.Unmarshal(raw, &wire); err != nil {
		return EnterParams{}, err
	}
	if wire.TextDocument == nil || wire.TextDocument.URI == nil || *wire.TextDocument.URI == "" {
		return EnterParams{}, errors.New("textDocument.uri must be a non-empty string")
	}
	if wire.TextDocument.Version == nil {
		return EnterParams{}, errors.New("textDocument.version is required")
	}
	if wire.Position == nil || wire.Position.Line == nil || wire.Position.Character == nil {
		return EnterParams{}, errors.New("position line and character are required")
	}
	if *wire.Position.Line < 0 || *wire.Position.Character < 0 {
		return EnterParams{}, errors.New("position line and character must be non-negative")
	}
	tabSize := 0
	insertSpaces := true
	if wire.Options != nil {
		if wire.Options.TabSize != nil {
			if *wire.Options.TabSize < 0 {
				return EnterParams{}, errors.New("options.tabSize must be non-negative")
			}
			tabSize = *wire.Options.TabSize
		}
		if wire.Options.InsertSpaces != nil {
			insertSpaces = *wire.Options.InsertSpaces
		}
	}
	return EnterParams{
		TextDocument: EnterTextDocument{URI: *wire.TextDocument.URI, Version: *wire.TextDocument.Version},
		Position: protocol.Position{
			Line:      uint32(*wire.Position.Line),
			Character: uint32(*wire.Position.Character),
		},
		Options: EnterOptions{TabSize: tabSize, InsertSpaces: insertSpaces},
	}, nil
}

func applyEditingEdits(text []byte, edits []editing.Edit) ([]byte, error) {
	out := make([]byte, 0, len(text))
	pos := 0
	for _, e := range edits {
		if e.Span.Start < pos || e.Span.End < e.Span.Start || e.Span.End > len(text) {
			return nil, errors.New("invalid editing edit range")
		}
		out = append(out, text[pos:e.Span.Start]...)
		out = append(out, e.NewText...)
		pos = e.Span.End
	}
	out = append(out, text[pos:]...)
	return out, nil
}

func enterResponse(resp EnterResponse) (protocol.LSPAny, error) {
	raw, err := json.Marshal(resp)
	if err != nil {
		return nil, err
	}
	return protocol.LSPAny(raw), nil
}

// Request routes non-standard LSP requests supported by this server.
func (s *Server) Request(ctx context.Context, method string, params any) (any, error) {
	if method != MethodPicolspEnter {
		return nil, jsonrpc2.ErrMethodNotFound
	}
	s.mu.Lock()
	negotiated := s.editingNegotiated
	s.mu.Unlock()
	if !negotiated {
		return nil, requestFailed(errors.New("picolsp/enter unavailable: custom editing protocol not negotiated"))
	}
	req, err := decodeEnterParams(params)
	if err != nil {
		return nil, invalidParams(err.Error())
	}
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return nil, requestFailed(errors.New("workspace snapshot unavailable"))
	}
	docURI := workspace.NormalizeURI(req.TextDocument.URI)
	doc, ok := snap.OpenDocument(docURI)
	if !ok {
		return nil, requestFailed(errors.New("document is not open"))
	}
	if doc.Version != req.TextDocument.Version {
		return nil, protocol.ErrContentModified
	}
	if unsupportedEditorDocument(snap, docURI) {
		return enterResponse(EnterResponse{ProtocolVersion: version.EditingProtocolVersion, Status: enterStatusPass})
	}
	text := doc.Text
	codec := NewPositionCodec(text, s.encoding)
	offset, ok := codec.PositionToOffset(req.Position)
	if !ok {
		return nil, invalidParams("position is out of range")
	}
	plan := editing.PlanEnter(text, analysis.DocumentIsCart(docURI), offset, editing.Options{
		TabSize: req.Options.TabSize, InsertSpaces: req.Options.InsertSpaces,
	})
	if !plan.Apply {
		return enterResponse(EnterResponse{ProtocolVersion: version.EditingProtocolVersion, Status: enterStatusPass})
	}
	if len(plan.Edits) == 0 {
		return nil, requestFailed(errors.New("editing plan has no edits"))
	}
	post, err := applyEditingEdits(text, plan.Edits)
	if err != nil {
		return nil, requestFailed(err)
	}
	if plan.Cursor < 0 || plan.Cursor > len(post) {
		return nil, requestFailed(errors.New("editing plan cursor is out of range"))
	}
	edits := make([]protocol.TextEdit, 0, len(plan.Edits))
	for _, e := range plan.Edits {
		edits = append(edits, protocol.TextEdit{
			Range: codec.RangeForSpan(e.Span.Start, e.Span.End), NewText: e.NewText,
		})
	}
	sort.SliceStable(edits, func(i, j int) bool {
		a, b := edits[i].Range.Start, edits[j].Range.Start
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Character < b.Character
	})
	cursor := NewPositionCodec(post, s.encoding).OffsetToPosition(plan.Cursor)
	resp := EnterResponse{
		ProtocolVersion: version.EditingProtocolVersion,
		Status:          enterStatusApply,
		Edits:           edits,
		Cursor:          &cursor,
	}
	raw, err := enterResponse(resp)
	if err != nil {
		return nil, requestFailed(fmt.Errorf("encode picolsp/enter response: %w", err))
	}
	return raw, nil
}
