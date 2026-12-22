package lsp

import (
	"context"
	"os"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/refactor"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/workspace"
)

func fileOperationFilters() []protocol.FileOperationFilter {
	scheme := "file"
	glob := "**/*.{lua,p8}"
	return []protocol.FileOperationFilter{
		{
			Scheme: &scheme,
			Pattern: protocol.FileOperationPattern{
				Glob:    glob,
				Matches: protocol.FileOperationPatternKindFile,
			},
		},
	}
}

func (s *Server) codecForDocument(snap *workspace.Snapshot, uriStr string) *PositionCodec {
	if snap != nil {
		if text, ok := snap.OriginText(uriStr); ok {
			return NewPositionCodec(text, s.encoding)
		}
	}
	if p, ok := source.URIToPath(uriStr); ok {
		if data, err := os.ReadFile(p); err == nil {
			return NewPositionCodec(data, s.encoding)
		}
	}
	return NewPositionCodec(nil, s.encoding)
}

func (s *Server) positionAt(snap *workspace.Snapshot, docURI string, pos protocol.Position) (int, *PositionCodec, bool) {
	text, ok := snap.OriginText(docURI)
	if !ok {
		return 0, nil, false
	}
	codec := NewPositionCodec(text, s.encoding)
	if int(pos.Line) >= codec.LineCount() {
		return 0, codec, false
	}
	offset, ok := codec.PositionToOffset(pos)
	return offset, codec, ok
}

func requestCancelled() error {
	return jsonrpc2.NewError(jsonrpc2.Code(protocol.LSPErrorCodesRequestCancelled), "request cancelled")
}

func requestFailed(err error) error {
	if err == nil {
		return nil
	}
	return jsonrpc2.NewError(jsonrpc2.Code(protocol.LSPErrorCodesRequestFailed), err.Error())
}

func (s *Server) workspaceEditFromEdits(snap *workspace.Snapshot, edits map[string][]refactor.Edit) *protocol.WorkspaceEdit {
	if len(edits) == 0 {
		return nil
	}
	changes := make(map[uri.URI][]protocol.TextEdit, len(edits))
	for uriStr, list := range edits {
		codec := s.codecForDocument(snap, uriStr)
		out := make([]protocol.TextEdit, 0, len(list))
		for _, e := range list {
			out = append(out, protocol.TextEdit{
				Range:   codec.RangeForSpan(e.Span.Start, e.Span.End),
				NewText: e.Text,
			})
		}
		if len(out) > 0 {
			changes[uri.URI(uriStr)] = out
		}
	}
	if len(changes) == 0 {
		return nil
	}
	return &protocol.WorkspaceEdit{Changes: changes}
}

func (s *Server) References(ctx context.Context, params *protocol.ReferenceParams) ([]protocol.Location, error) {
	if err := ctx.Err(); err != nil {
		return []protocol.Location{}, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if err := ctx.Err(); err != nil {
		return []protocol.Location{}, requestCancelled()
	}
	if snap == nil || snap.Index == nil {
		return []protocol.Location{}, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	offset, _, ok := s.positionAt(snap, docURI, params.Position)
	if !ok {
		return []protocol.Location{}, nil
	}
	locs := snap.Index.References(docURI, offset, params.Context.IncludeDeclaration)
	out := make([]protocol.Location, 0, len(locs))
	codecs := map[string]*PositionCodec{}
	for _, loc := range locs {
		codec := codecs[loc.URI]
		if codec == nil {
			codec = s.codecForDocument(snap, loc.URI)
			codecs[loc.URI] = codec
		}
		out = append(out, protocol.Location{
			URI:   uri.URI(loc.URI),
			Range: codec.RangeForSpan(loc.Span.Start, loc.Span.End),
		})
	}
	return out, nil
}

func (s *Server) PrepareRename(ctx context.Context, params *protocol.PrepareRenameParams) (protocol.PrepareRenameResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	if snap == nil || snap.Index == nil {
		return nil, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	offset, codec, ok := s.positionAt(snap, docURI, params.Position)
	if !ok {
		return nil, nil
	}
	res, err := refactor.PrepareRename(snap.Index, docURI, offset)
	if err != nil {
		return nil, requestFailed(err)
	}
	if res == nil {
		return nil, nil
	}
	return &protocol.PrepareRenamePlaceholder{
		Range:       codec.RangeForSpan(res.Range.Start, res.Range.End),
		Placeholder: res.Placeholder,
	}, nil
}

func (s *Server) Rename(ctx context.Context, params *protocol.RenameParams) (*protocol.WorkspaceEdit, error) {
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	if snap == nil || snap.Index == nil {
		return nil, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	offset, _, ok := s.positionAt(snap, docURI, params.Position)
	if !ok {
		return nil, nil
	}
	edits, err := refactor.PlanRename(snap.Index, docURI, offset, params.NewName)
	if err != nil {
		return nil, requestFailed(err)
	}
	return s.workspaceEditFromEdits(snap, edits), nil
}

func (s *Server) Symbols(ctx context.Context, params *protocol.WorkspaceSymbolParams) (protocol.WorkspaceSymbolResult, error) {
	if err := ctx.Err(); err != nil {
		return protocol.WorkspaceSymbolSlice{}, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if err := ctx.Err(); err != nil {
		return protocol.WorkspaceSymbolSlice{}, requestCancelled()
	}
	if snap == nil || snap.Index == nil {
		return protocol.WorkspaceSymbolSlice{}, nil
	}
	syms := snap.Index.WorkspaceSymbols(params.Query)
	out := make(protocol.WorkspaceSymbolSlice, 0, len(syms))
	codecs := map[string]*PositionCodec{}
	for _, sym := range syms {
		codec := codecs[sym.URI]
		if codec == nil {
			codec = s.codecForDocument(snap, sym.URI)
			codecs[sym.URI] = codec
		}
		container := sym.ContainerName
		out = append(out, protocol.WorkspaceSymbol{
			BaseSymbolInformation: protocol.BaseSymbolInformation{
				Name:          sym.Name,
				Kind:          symbolKind(sym.Kind),
				ContainerName: &container,
			},
			Location: &protocol.Location{
				URI:   uri.URI(sym.URI),
				Range: codec.RangeForSpan(sym.Span.Start, sym.Span.End),
			},
		})
	}
	return out, nil
}

func isDirectoryFileURI(uriStr string) bool {
	p, ok := source.URIToPath(uriStr)
	if !ok || p == "" {
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func (s *Server) WillRenameFiles(ctx context.Context, params *protocol.RenameFilesParams) (*protocol.WorkspaceEdit, error) {
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	if snap == nil || snap.Index == nil || params == nil {
		return nil, nil
	}
	var renames []refactor.IncludeRename
	for _, f := range params.Files {
		renames = append(renames, refactor.IncludeRename{
			OldURI: workspace.NormalizeURI(f.OldURI),
			NewURI: workspace.NormalizeURI(f.NewURI),
		})
	}
	plan := refactor.PlanIncludeRewrites(snap.Index, renames, refactor.IncludePlanOptions{IsDirectory: isDirectoryFileURI})
	for _, w := range plan.Warnings {
		s.logWarn("%s", w)
	}
	return s.workspaceEditFromEdits(snap, plan.Edits), nil
}

func (s *Server) DidRenameFiles(ctx context.Context, params *protocol.RenameFilesParams) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.flushPendingWatchedLocked(ctx)
	if params != nil {
		for _, f := range params.Files {
			s.wm.DidRenameFile(f.OldURI, f.NewURI)
		}
	}
	s.refreshLockedNoLock(ctx)
	return nil
}

func (s *Server) DidDeleteFiles(ctx context.Context, params *protocol.DeleteFilesParams) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.flushPendingWatchedLocked(ctx)
	if params != nil {
		for _, f := range params.Files {
			s.wm.DidDeleteFile(f.URI)
		}
	}
	s.refreshLockedNoLock(ctx)
	return nil
}
