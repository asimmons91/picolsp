package lsp

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/version"
	"github.com/asimmons91/picolsp/internal/workspace"
)

const budgetV1Capability = `{"picolsp":{"budget":{"versions":[1],"notifications":true}}}`

func (s *testSession) initializeBudget(root string, exp protocol.LSPAny, withConfig bool, settings []protocol.LSPAny) *protocol.InitializeResult {
	s.t.Helper()
	if settings != nil {
		s.client.setSettings(settings)
	}
	params := &protocol.InitializeParams{
		Capabilities: protocol.ClientCapabilities{
			Workspace: &protocol.WorkspaceClientCapabilities{
				Configuration: boolPtr(withConfig),
			},
			Experimental: exp,
		},
	}
	if root != "" {
		wf := []protocol.WorkspaceFolder{{URI: uri.File(root), Name: "root"}}
		params.WorkspaceFolders = protocol.NewNullable(wf)
	}
	res, err := s.srv.Initialize(s.ctx, params)
	if err != nil {
		s.t.Fatalf("Initialize: %v", err)
	}
	if err := s.srv.Initialized(s.ctx, &protocol.InitializedParams{}); err != nil {
		s.t.Fatalf("Initialized: %v", err)
	}
	return res
}

func decodeBudget(t *testing.T, raw json.RawMessage) BudgetSnapshot {
	t.Helper()
	var snap BudgetSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("decode budget notification %s: %v", raw, err)
	}
	return snap
}

func (s *testSession) waitBudget(what string, match func(BudgetSnapshot) bool) (BudgetSnapshot, json.RawMessage) {
	s.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case raw := <-s.client.budgetCh:
			snap := decodeBudget(s.t, raw)
			if match(snap) {
				return snap, raw
			}
		case <-deadline:
			s.t.Fatalf("timed out waiting for budget notification %s", what)
			return BudgetSnapshot{}, nil
		}
	}
}

func (s *testSession) assertNoBudget(wait time.Duration) {
	s.t.Helper()
	select {
	case raw := <-s.client.budgetCh:
		s.t.Fatalf("unexpected budget notification: %s", raw)
	case <-time.After(wait):
	}
}

func (s *testSession) drainBudget() {
	s.t.Helper()
	for {
		select {
		case <-s.client.budgetCh:
		default:
			return
		}
	}
}

func callGetBudget(s *testSession, args ...string) (GetBudgetResponse, error) {
	var lspArgs []protocol.LSPAny
	for _, a := range args {
		lspArgs = append(lspArgs, protocol.LSPAny(a))
	}
	res, err := s.srv.ExecuteCommand(s.ctx, &protocol.ExecuteCommandParams{
		Command: CommandGetBudget, Arguments: lspArgs,
	})
	if err != nil {
		return GetBudgetResponse{}, err
	}
	var out GetBudgetResponse
	if err := json.Unmarshal([]byte(res), &out); err != nil {
		return GetBudgetResponse{}, err
	}
	return out, nil
}

func capabilityVersionList(t *testing.T, res *protocol.InitializeResult) ([]int, bool) {
	t.Helper()
	if len(res.Capabilities.Experimental) == 0 {
		return nil, false
	}
	var obj struct {
		Picolsp struct {
			Budget struct {
				Versions      []int `json:"versions"`
				Notifications bool  `json:"notifications"`
			} `json:"budget"`
		} `json:"picolsp"`
	}
	if err := json.Unmarshal([]byte(res.Capabilities.Experimental), &obj); err != nil {
		t.Fatalf("bad server experimental capability %s: %v", res.Capabilities.Experimental, err)
	}
	return obj.Picolsp.Budget.Versions, obj.Picolsp.Budget.Notifications
}

func hasExecuteCommand(res *protocol.InitializeResult, command string) bool {
	for _, c := range res.Capabilities.ExecuteCommandProvider.Commands {
		if c == command {
			return true
		}
	}
	return false
}

func TestBudgetNegotiationMatrix(t *testing.T) {
	cases := []struct {
		name          string
		capability    protocol.LSPAny
		rootConfig    string
		wantCustom    bool
		wantNotifying bool
	}{
		{"absent-capability", nil, "", false, false},
		{"wrong-shape", protocol.LSPAny(`{"picolsp":{"budget":{"versions":"1"}}}`), "", false, false},
		{"empty-versions", protocol.LSPAny(`{"picolsp":{"budget":{"versions":[]}}}`), "", false, false},
		{"bad-notifications-type", protocol.LSPAny(`{"picolsp":{"budget":{"versions":[1],"notifications":"yes"}}}`), "", false, false},
		{"no-common-version", protocol.LSPAny(`{"picolsp":{"budget":{"versions":[2],"notifications":true}}}`), "", false, false},
		{"common-v1-notifications-false", protocol.LSPAny(`{"picolsp":{"budget":{"versions":[2,1]}}}`), "", true, false},
		{"common-v1-notifications-true", protocol.LSPAny(budgetV1Capability), "", true, true},
		{"unknown-fields-compatible", protocol.LSPAny(`{"picolsp":{"future":1,"budget":{"versions":[1],"notifications":true,"extra":true}}}`), "", true, true},
		{"config-disables-protocol", protocol.LSPAny(budgetV1Capability), `{"experimental":{"budgetNotifications":false}}`, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.rootConfig != "" {
				writeTestFile(t, filepath.Join(root, ".picolsp.json"), tc.rootConfig)
			}
			s := startSession(t)
			res := s.initializeBudget(root, tc.capability, false, nil)
			gotCustom := hasExecuteCommand(res, CommandGetBudget)
			versions, notifications := capabilityVersionList(t, res)
			if gotCustom != tc.wantCustom {
				t.Fatalf("executeCommand command present = %v, want %v (capabilities=%+v)", gotCustom, tc.wantCustom, res.Capabilities)
			}
			if tc.wantCustom {
				if len(versions) != 1 || versions[0] != 1 || !notifications {
					t.Fatalf("server experimental capability versions=%v notifications=%v", versions, notifications)
				}
			} else if len(res.Capabilities.Experimental) != 0 {
				t.Fatalf("server experimental capability advertised unexpectedly: %s", res.Capabilities.Experimental)
			}
			if !tc.wantNotifying {
				s.drainBudget()
			}
			if tc.wantNotifying != tc.wantCustom {
				// notifications=false still advertises pull; no push on open.
				cartPath := filepath.Join(root, "game.p8")
				s.openCart(cartPath, 1, "a=1\n")
				_ = s.waitDiagVersion(source.FileURI(cartPath), 1)
				if tc.wantCustom && !tc.wantNotifying {
					s.assertNoBudget(150 * time.Millisecond)
					resp, err := callGetBudget(s, `{"uri":"`+source.FileURI(cartPath)+`"}`)
					if err != nil {
						t.Fatalf("pull with notifications=false: %v", err)
					}
					if len(resp.Snapshots) != 1 {
						t.Fatalf("pull snapshots = %+v", resp.Snapshots)
					}
				}
			}
			if !tc.wantCustom {
				_, err := callGetBudget(s, `{"uri":"file:///nonexistent.p8"}`)
				if err == nil {
					t.Fatal("pull succeeded without negotiation/config")
				}
			}
			if err := s.srv.Shutdown(s.ctx); err != nil {
				t.Fatal(err)
			}
			_ = s.srv.Exit(s.ctx)
		})
	}
}

func (s *testSession) openCart(path string, ver int32, code string) {
	s.t.Helper()
	u := source.FileURI(path)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(u), LanguageID: "pico8", Version: ver, Text: testCart(code),
	}}); err != nil {
		s.t.Fatal(err)
	}
}

func TestBudgetNotificationLifecycleAndPull(t *testing.T) {
	root := t.TempDir()
	s := startSession(t)
	res := s.initializeBudget(root, protocol.LSPAny(budgetV1Capability), false, nil)
	if !hasExecuteCommand(res, CommandGetBudget) {
		t.Fatal("expected picolsp.getBudget command")
	}
	cartPath := filepath.Join(root, "game.p8")
	cartURI := source.FileURI(cartPath)
	s.openCart(cartPath, 1, "a=1\nb=2\n")
	_ = s.waitDiagVersion(cartURI, 1)
	snap, raw := s.waitBudget("initial cart", func(b BudgetSnapshot) bool {
		return b.Unit.URI == cartURI && b.State == budgetStateUpdated
	})
	if snap.ProtocolVersion != 1 || snap.Unit.Name != "game.p8" || snap.Unit.Kind != "cart" {
		t.Fatalf("snapshot header = %+v", snap)
	}
	if snap.Tokens == nil || snap.Characters == nil || snap.WarningThreshold == nil {
		t.Fatalf("snapshot missing metric fields: %s", raw)
	}
	if snap.Tokens.Limit != counting.TokenLimit || snap.Characters.Limit != counting.CharLimit {
		t.Fatalf("limits = %d/%d", snap.Tokens.Limit, snap.Characters.Limit)
	}
	if snap.Tokens.Used <= 0 || snap.Characters.Used <= 0 || snap.Tokens.Remaining != snap.Tokens.Limit-snap.Tokens.Used {
		t.Fatalf("token metric = %+v / chars = %+v", snap.Tokens, snap.Characters)
	}
	if snap.Tokens.Over != 0 || snap.Tokens.Level != "ok" || *snap.WarningThreshold != 90 {
		t.Fatalf("initial token level/over/threshold = %+v %v", snap.Tokens, *snap.WarningThreshold)
	}
	if snap.Contributors == nil || len(*snap.Contributors) != 1 {
		t.Fatalf("contributors = %v", snap.Contributors)
	}
	c := (*snap.Contributors)[0]
	if c.Kind != "cart-tab" || c.URI != cartURI || c.Tab == nil || *c.Tab != 0 || c.Tokens <= 0 || c.Chars <= 0 || c.Occurrences != 1 {
		t.Fatalf("cart-tab contributor = %+v", c)
	}
	if c.Label != "Tab 1" {
		t.Fatalf("cart-tab label = %q", c.Label)
	}
	// Unchanged snapshot is skipped on edit with identical contents.
	_ = s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{
			&protocol.TextDocumentContentChangeWholeDocument{Text: testCart("a=1\nb=2\n")},
		},
	})
	_ = s.waitDiagVersion(cartURI, 2)
	s.assertNoBudget(150 * time.Millisecond)
	// Changed snapshot emits updated payload.
	_ = s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 3},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{
			&protocol.TextDocumentContentChangeWholeDocument{Text: testCart("a=1\nb=2\nc=3\nd=4\n")},
		},
	})
	_ = s.waitDiagVersion(cartURI, 3)
	changed, _ := s.waitBudget("changed cart", func(b BudgetSnapshot) bool {
		return b.Unit.URI == cartURI && b.State == budgetStateUpdated && b.Tokens != nil && b.Tokens.Used > snap.Tokens.Used
	})
	if changed.Tokens.Used <= snap.Tokens.Used {
		t.Fatalf("changed usage did not increase: %+v -> %+v", snap.Tokens, changed.Tokens)
	}
	// Pull returns the current snapshot.
	resp, err := callGetBudget(s, `{"uri":"`+cartURI+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.ProtocolVersion != 1 || len(resp.Snapshots) != 1 || resp.Snapshots[0].Unit.URI != cartURI ||
		resp.Snapshots[0].Tokens.Used != changed.Tokens.Used {
		t.Fatalf("pull response = %+v", resp)
	}
	// Removing a budget unit emits a minimal removed snapshot.
	lonePath := filepath.Join(root, "lone.lua")
	loneURI := source.FileURI(lonePath)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(loneURI), LanguageID: "pico8-lua", Version: 1, Text: "x=1\n",
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(loneURI, 1)
	s.waitBudget("standalone open", func(b BudgetSnapshot) bool {
		return b.Unit.URI == loneURI && b.State == budgetStateUpdated && b.Unit.Kind == "standalone"
	})
	standaloneResp, err := callGetBudget(s, `{"uri":"`+loneURI+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(standaloneResp.Snapshots) != 1 || standaloneResp.Snapshots[0].Unit.Kind != "standalone" ||
		standaloneResp.Snapshots[0].Unit.Name != "lone.lua" {
		t.Fatalf("standalone pull = %+v", standaloneResp)
	}
	if err := s.srv.DidClose(s.ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(loneURI)}}); err != nil {
		t.Fatal(err)
	}
	removed, removedRaw := s.waitBudget("standalone removed", func(b BudgetSnapshot) bool {
		return b.Unit.URI == loneURI && b.State == budgetStateRemoved
	})
	if removed.ProtocolVersion != 1 || removed.Unit.Name != "lone.lua" || removed.Unit.Kind != "standalone" {
		t.Fatalf("removed snapshot = %s", removedRaw)
	}
	var removedFields map[string]any
	if err := json.Unmarshal(removedRaw, &removedFields); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"tokens", "characters", "warningThreshold", "contributors"} {
		if _, ok := removedFields[forbidden]; ok {
			t.Fatalf("removed snapshot contains %q: %s", forbidden, removedRaw)
		}
	}
	// Standalone/unrelated pull cases.
	inertPath := filepath.Join(root, "inert.lua")
	inertURI := source.FileURI(inertPath)
	_ = s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: uri.URI(inertURI), LanguageID: "lua", Version: 1, Text: "y=2\n"}})
	_ = s.waitDiagVersion(inertURI, 1)
	inertResp, err := callGetBudget(s, `{"uri":"`+inertURI+`"}`)
	if err != nil || len(inertResp.Snapshots) != 0 {
		t.Fatalf("inert pull = %+v, %v", inertResp, err)
	}
	binPath := filepath.Join(root, "game.p8.png")
	binURI := source.FileURI(binPath)
	_ = s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: uri.URI(binURI), LanguageID: "pico8", Version: 1, Text: "\x89PNG"}})
	_ = s.waitDiagVersion(binURI, 1)
	binResp, err := callGetBudget(s, `{"uri":"`+binURI+`"}`)
	if err != nil || len(binResp.Snapshots) != 0 {
		t.Fatalf("binary pull = %+v, %v", binResp, err)
	}
	unknownResp, err := callGetBudget(s, `{"uri":"file:///does/not/exist.lua"}`)
	if err != nil || len(unknownResp.Snapshots) != 0 {
		t.Fatalf("unknown pull = %+v, %v", unknownResp, err)
	}
	// Invalid/missing arguments are InvalidParams.
	for _, args := range [][]string{
		{},
		{`null`},
		{`{}`},
		{`{"uri":123}`},
		{`{"uri":""}`},
		{`{"uri":"file:///x.p8"}`, `{"uri":"file:///y.p8"}`},
	} {
		if _, err := callGetBudget(s, args...); err == nil {
			t.Fatalf("pull args %v accepted", args)
		} else {
			var rpcErr *jsonrpc2.Error
			if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc2.ErrInvalidParams.Code {
				t.Fatalf("pull args %v error = %v, want InvalidParams", args, err)
			}
		}
	}
}

func TestIncludedLuaParentSnapshotsAndOccurrences(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "lib.lua"), "function helper()\n return 1\nend\n")
	writeTestFile(t, filepath.Join(root, "a.p8"), testCart("#include lib.lua\n#include lib.lua\na=helper()\n"))
	writeTestFile(t, filepath.Join(root, "z.p8"), testCart("#include lib.lua\nz=helper()\n"))
	writeTestFile(t, filepath.Join(root, "lonely.lua"), "q=1\n")
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"files":{"standaloneLuaGlobs":["lonely.lua"]}}`)
	s := startSession(t)
	res := s.initializeBudget(root, protocol.LSPAny(budgetV1Capability), false, nil)
	if !hasExecuteCommand(res, CommandGetBudget) {
		t.Fatal("expected custom protocol")
	}
	aURI := workspaceNormalize(pathURI(filepath.Join(root, "a.p8")))
	zURI := workspaceNormalize(pathURI(filepath.Join(root, "z.p8")))
	libURI := workspaceNormalize(pathURI(filepath.Join(root, "lib.lua")))
	// Wait for initial workspace notifications.
	aSnap, _ := s.waitBudget("a.p8 initial", func(b BudgetSnapshot) bool { return b.Unit.URI == aURI && b.State == budgetStateUpdated })
	_ = aSnap
	s.waitBudget("z.p8 initial", func(b BudgetSnapshot) bool { return b.Unit.URI == zURI && b.State == budgetStateUpdated })
	// Included .lua pull returns both parent carts sorted by URI, no standalone.
	resp, err := callGetBudget(s, `{"uri":"`+libURI+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Snapshots) != 2 || resp.Snapshots[0].Unit.URI != aURI || resp.Snapshots[1].Unit.URI != zURI {
		t.Fatalf("included lua parents = %+v", resp.Snapshots)
	}
	var libFound bool
	for _, c := range *resp.Snapshots[0].Contributors {
		if c.URI != libURI {
			continue
		}
		libFound = true
		if c.Kind != "file" || c.Occurrences != 2 || c.Tab != nil {
			t.Fatalf("repeated-include contributor = %+v", c)
		}
	}
	if !libFound {
		t.Fatalf("a.p8 contributors missing lib.lua: %+v", *resp.Snapshots[0].Contributors)
	}
	// Opening lib.lua as pico8-lua still remains cart-context only.
	_ = s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(libURI), LanguageID: "pico8-lua", Version: 1, Text: "function helper()\n return 1\nend\n",
	}})
	_ = s.waitDiagVersion(libURI, 1)
	resp, err = callGetBudget(s, `{"uri":"`+libURI+`"}`)
	if err != nil || len(resp.Snapshots) != 2 || resp.Snapshots[0].Unit.Kind != "cart" {
		t.Fatalf("included pico8-lua pull = %+v, %v", resp, err)
	}
	// Configured standalone pull returns its own snapshot.
	lonelyURI := workspaceNormalize(pathURI(filepath.Join(root, "lonely.lua")))
	loneResp, err := callGetBudget(s, `{"uri":"`+lonelyURI+`"}`)
	if err != nil || len(loneResp.Snapshots) != 1 || loneResp.Snapshots[0].Unit.Kind != "standalone" {
		t.Fatalf("configured standalone pull = %+v, %v", loneResp, err)
	}
}

func pathURI(p string) string { return source.FileURI(p) }

func workspaceNormalize(u string) string {
	return workspace.NormalizeURI(u)
}

func TestBudgetConfigChangesAndLevels(t *testing.T) {
	cfg := config.Default()
	cfg.Budget.WarningThreshold = 90
	u := &analysis.Unit{
		RootURI: "file:///work/game.p8", RootPath: "/work/game.p8", Kind: analysis.UnitCart,
		Name: "game.p8", HasBudget: true, Config: cfg, Chars: 40000,
		Breakdown: []analysis.BreakdownEntry{{Label: "Tab 1", Kind: "cart-tab", URI: "file:///work/game.p8", Tab: 0, Tokens: 100, Chars: 100, Occurrences: 1}},
	}
	u.Tokens.Total = counting.TokenLimit + 7
	snap := buildBudgetSnapshot(u)
	if snap.Tokens.Level != "limit" || snap.Tokens.Over != 7 || snap.Tokens.Remaining != 0 {
		t.Fatalf("over-limit metric = %+v", snap.Tokens)
	}
	if snap.Characters.Level != "ok" {
		t.Fatalf("warning check at 40000/65535 should be ok: %+v", snap.Characters)
	}
	u.Tokens.Total = (counting.TokenLimit*90 + 99) / 100
	u.Chars = (counting.CharLimit*90 + 99) / 100
	snap = buildBudgetSnapshot(u)
	if snap.Tokens.Level != "warning" || snap.Characters.Level != "warning" {
		t.Fatalf("warning metrics = %+v %+v", snap.Tokens, snap.Characters)
	}
	cfg.Budget.Warnings = false
	u.Config = cfg
	snap = buildBudgetSnapshot(u)
	if snap.Tokens.Level != "ok" || snap.Characters.Level != "ok" {
		t.Fatalf("warnings-disabled levels = %+v %+v", snap.Tokens, snap.Characters)
	}

	root := t.TempDir()
	cartPath := filepath.Join(root, "game.p8")
	cartURI := source.FileURI(cartPath)
	s := startSession(t)
	res := s.initializeBudget(root, protocol.LSPAny(budgetV1Capability), true, []protocol.LSPAny{protocol.LSPAny(`{"budget":{"warningThreshold":90}}`), protocol.LSPAny(`null`)})
	if !hasExecuteCommand(res, CommandGetBudget) {
		t.Fatal("expected custom protocol")
	}
	s.openCart(cartPath, 1, strings.Repeat("a=\"1234567890\"\n", 50))
	_ = s.waitDiagVersion(cartURI, 1)
	initial, _ := s.waitBudget("initial", func(b BudgetSnapshot) bool {
		return b.Unit.URI == cartURI && b.State == budgetStateUpdated && b.WarningThreshold != nil && *b.WarningThreshold == 90
	})
	if initial.Tokens.Level != "ok" {
		t.Fatalf("initial level = %+v", initial.Tokens)
	}
	// Config change via LSP settings updates snapshot level/threshold.
	s.client.setSettings([]protocol.LSPAny{protocol.LSPAny(`{"budget":{"warningThreshold":1}}`), protocol.LSPAny(`null`)})
	if err := s.srv.DidChangeConfiguration(s.ctx, &protocol.DidChangeConfigurationParams{}); err != nil {
		t.Fatal(err)
	}
	changed, _ := s.waitBudget("threshold change", func(b BudgetSnapshot) bool {
		return b.Unit.URI == cartURI && b.State == budgetStateUpdated && b.WarningThreshold != nil && *b.WarningThreshold == 1
	})
	if changed.Tokens.Level != "warning" || changed.Characters.Level != "warning" {
		t.Fatalf("warning-threshold levels = %+v %+v", changed.Tokens, changed.Characters)
	}
	// Runtime disable stops notifications and rejects pull.
	s.client.setSettings([]protocol.LSPAny{protocol.LSPAny(`{"experimental":{"budgetNotifications":false}}`), protocol.LSPAny(`null`)})
	if err := s.srv.DidChangeConfiguration(s.ctx, &protocol.DidChangeConfigurationParams{}); err != nil {
		t.Fatal(err)
	}
	// Pull waits for the rebuilt snapshot and returns the disabled error.
	if _, err := callGetBudget(s, `{"uri":"`+cartURI+`"}`); err == nil {
		t.Fatal("pull succeeded while disabled")
	} else {
		var rpcErr *jsonrpc2.Error
		if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc2.Code(protocol.LSPErrorCodesRequestFailed) ||
			!strings.Contains(rpcErr.Message, "disabled by configuration") {
			t.Fatalf("disabled pull error = %v", err)
		}
	}
	s.assertNoBudget(150 * time.Millisecond)
}

func TestNegotiationHighestVersionAndConfigRoots(t *testing.T) {
	if v := highestCommonBudgetVersion([]int{3, 2, 1}, []int{1}); v != 1 {
		t.Fatalf("highest common = %d", v)
	}
	if v := highestCommonBudgetVersion([]int{2, 3}, []int{1}); v != 0 {
		t.Fatalf("no common = %d", v)
	}
	// Mixed roots: one disables, another defaults enabled -> negotiated.
	rootA := t.TempDir()
	rootB := t.TempDir()
	writeTestFile(t, filepath.Join(rootA, ".picolsp.json"), `{"experimental":{"budgetNotifications":false}}`)
	params := &protocol.InitializeParams{
		Capabilities: protocol.ClientCapabilities{Experimental: protocol.LSPAny(budgetV1Capability)},
		WorkspaceFolders: protocol.NewNullable([]protocol.WorkspaceFolder{
			{URI: uri.File(rootA), Name: "a"}, {URI: uri.File(rootB), Name: "b"},
		}),
	}
	s := startSession(t)
	res, err := s.srv.Initialize(s.ctx, params)
	if err != nil {
		t.Fatal(err)
	}
	if !hasExecuteCommand(res, CommandGetBudget) {
		t.Fatal("mixed roots should negotiate custom protocol")
	}
	// All roots disabled -> not negotiated.
	rootC := t.TempDir()
	writeTestFile(t, filepath.Join(rootC, ".picolsp.json"), `{"experimental":{"budgetNotifications":false}}`)
	params2 := &protocol.InitializeParams{
		Capabilities: protocol.ClientCapabilities{Experimental: protocol.LSPAny(budgetV1Capability)},
		WorkspaceFolders: protocol.NewNullable([]protocol.WorkspaceFolder{
			{URI: uri.File(rootA), Name: "a"}, {URI: uri.File(rootC), Name: "c"},
		}),
	}
	s2 := startSession(t)
	res2, err := s2.srv.Initialize(s2.ctx, params2)
	if err != nil {
		t.Fatal(err)
	}
	if hasExecuteCommand(res2, CommandGetBudget) {
		t.Fatal("all-disabled roots should not negotiate custom protocol")
	}
}

func TestVersionJSONConstants(t *testing.T) {
	if version.BudgetProtocolVersion != 1 || len(version.BudgetProtocolVersions()) != 1 {
		t.Fatalf("budget protocol versions = %v", version.BudgetProtocolVersions())
	}
	if _, _, ok := parseClientBudgetCapability(protocol.LSPAny(`{`)); ok {
		t.Fatal("malformed capability JSON accepted")
	}
	if _, _, ok := parseClientBudgetCapability(protocol.LSPAny(`[]`)); ok {
		t.Fatal("array capability accepted")
	}
	if _, _, ok := parseClientBudgetCapability(protocol.LSPAny(`{"picolsp":null}`)); ok {
		t.Fatal("null picolsp capability accepted")
	}
}

func TestBudgetPullUsesContributingContextConfigs(t *testing.T) {
	base := t.TempDir()
	folderA := filepath.Join(base, "a")
	folderB := filepath.Join(base, "b")
	writeTestFile(t, filepath.Join(folderA, ".picolsp.json"), `{"experimental":{"budgetNotifications":false}}`)
	libA := filepath.Join(folderA, "lib.lua")
	writeTestFile(t, libA, "shared=1\n")
	onlyLib := filepath.Join(folderB, "only.lua")
	writeTestFile(t, onlyLib, "only=1\n")
	cartB := filepath.Join(folderB, "game.p8")
	writeTestFile(t, cartB, testCart("#include ../a/lib.lua\n#include ../b/only.lua\nx=shared\n"))
	cartA := filepath.Join(folderA, "disabled.p8")
	writeTestFile(t, cartA, testCart("#include ../b/only.lua\na=1\n"))

	s := startSession(t)
	defer s.close()
	params := &protocol.InitializeParams{
		Capabilities: protocol.ClientCapabilities{Experimental: protocol.LSPAny(budgetV1Capability)},
		WorkspaceFolders: protocol.NewNullable([]protocol.WorkspaceFolder{
			{URI: uri.File(folderA), Name: "a"}, {URI: uri.File(folderB), Name: "b"},
		}),
	}
	res, err := s.srv.Initialize(s.ctx, params)
	if err != nil {
		t.Fatal(err)
	}
	if !hasExecuteCommand(res, CommandGetBudget) {
		t.Fatal("mixed roots should negotiate custom budget protocol")
	}
	if err := s.srv.Initialized(s.ctx, &protocol.InitializedParams{}); err != nil {
		t.Fatal(err)
	}
	libAURI := workspaceNormalize(source.FileURI(libA))
	cartBURI := workspaceNormalize(source.FileURI(cartB))
	// The document folder disables budgets, but its parent cart context is
	// enabled and must still be returned.
	resp, err := callGetBudget(s, `{"uri":"`+libAURI+`"}`)
	if err != nil {
		t.Fatalf("pull included lua in disabled folder: %v", err)
	}
	if len(resp.Snapshots) != 1 || resp.Snapshots[0].Unit.URI != cartBURI {
		t.Fatalf("disabled-folder included pull = %+v, want parent %s", resp.Snapshots, cartBURI)
	}
	// Mixed parent contexts return only the enabled parent.
	onlyURI := workspaceNormalize(source.FileURI(onlyLib))
	resp, err = callGetBudget(s, `{"uri":"`+onlyURI+`"}`)
	if err != nil {
		t.Fatalf("mixed-parent pull: %v", err)
	}
	if len(resp.Snapshots) != 1 || resp.Snapshots[0].Unit.URI != cartBURI {
		t.Fatalf("mixed-parent pull = %+v, want only enabled parent %s", resp.Snapshots, cartBURI)
	}
	// When every contributing parent context is disabled, only then is pull
	// rejected as disabled, even if the document's own folder enables budgets.
	disabledOnlyLib := filepath.Join(folderB, "disabled_only.lua")
	writeTestFile(t, disabledOnlyLib, "quiet=1\n")
	cartAOnly := filepath.Join(folderA, "quiet.p8")
	writeTestFile(t, cartAOnly, testCart("#include ../b/disabled_only.lua\nq=1\n"))
	if err := s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{}); err != nil {
		t.Fatal(err)
	}
	// Force a fresh snapshot after adding the new files.
	if err := s.srv.DidChangeConfiguration(s.ctx, &protocol.DidChangeConfigurationParams{}); err != nil {
		t.Fatal(err)
	}
	disabledOnlyURI := workspaceNormalize(source.FileURI(disabledOnlyLib))
	if _, err := callGetBudget(s, `{"uri":"`+disabledOnlyURI+`"}`); err == nil {
		t.Fatal("pull succeeded when all contributing parent contexts are disabled")
	} else {
		var rpcErr *jsonrpc2.Error
		if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc2.Code(protocol.LSPErrorCodesRequestFailed) ||
			!strings.Contains(rpcErr.Message, "disabled by configuration") {
			t.Fatalf("all-disabled parent pull error = %v", err)
		}
	}
}

func TestBudgetPushKeepsChainedIncludedStandaloneParent(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"files":{"standaloneLuaGlobs":["*.lua"]}}`)
	aPath := filepath.Join(root, "a.lua")
	bPath := filepath.Join(root, "b.lua")
	cPath := filepath.Join(root, "c.lua")
	writeTestFile(t, cPath, "c=3\n")
	writeTestFile(t, bPath, "#include c.lua\nb=2\n")
	writeTestFile(t, aPath, "#include b.lua\na=1\n")
	s := startSession(t)
	s.initializeBudget(root, protocol.LSPAny(budgetV1Capability), false, nil)
	aURI := workspaceNormalize(source.FileURI(aPath))
	bURI := workspaceNormalize(source.FileURI(bPath))
	cURI := workspaceNormalize(source.FileURI(cPath))
	seen := map[string]bool{}
	deadline := time.After(5 * time.Second)
	for !seen[aURI] || !seen[bURI] {
		select {
		case raw := <-s.client.budgetCh:
			note := decodeBudget(t, raw)
			if note.Unit.URI == cURI && note.State == budgetStateUpdated {
				t.Fatalf("included leaf c.lua received standalone push: %+v", note)
			}
			if note.State == budgetStateUpdated {
				seen[note.Unit.URI] = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for chained parent pushes: seen=%v", seen)
		}
	}
	s.assertNoBudget(150 * time.Millisecond)
	resp, err := callGetBudget(s, `{"uri":"`+cURI+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Snapshots) != 1 || resp.Snapshots[0].Unit.URI != bURI {
		t.Fatalf("chained included pull = %+v, want parent %s", resp.Snapshots, bURI)
	}
}

func TestBudgetPullIncludedStandaloneUsesParentContext(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"files":{"standaloneLuaGlobs":["*.lua"]}}`)
	parentPath := filepath.Join(root, "parent.lua")
	childPath := filepath.Join(root, "child.lua")
	writeTestFile(t, childPath, "y=2\n")
	writeTestFile(t, parentPath, "#include child.lua\nx=1\n")
	s := startSession(t)
	res := s.initializeBudget(root, protocol.LSPAny(budgetV1Capability), false, nil)
	if !hasExecuteCommand(res, CommandGetBudget) {
		t.Fatal("expected custom budget protocol")
	}
	parentURI := workspaceNormalize(source.FileURI(parentPath))
	childURI := workspaceNormalize(source.FileURI(childPath))
	deadline := time.After(5 * time.Second)
	sawParent := false
	for !sawParent {
		select {
		case raw := <-s.client.budgetCh:
			note := decodeBudget(t, raw)
			if note.Unit.URI == childURI {
				t.Fatalf("included standalone child received own push snapshot: %+v", note)
			}
			if note.Unit.URI == parentURI && note.State == budgetStateUpdated {
				sawParent = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for parent budget notification")
		}
	}
	s.assertNoBudget(150 * time.Millisecond)
	resp, err := callGetBudget(s, `{"uri":"`+childURI+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Snapshots) != 1 || resp.Snapshots[0].Unit.URI != parentURI || resp.Snapshots[0].Unit.Kind != "standalone" {
		t.Fatalf("included standalone pull = %+v, want parent %s", resp.Snapshots, parentURI)
	}
	// The parent itself still returns its own standalone snapshot.
	parentResp, err := callGetBudget(s, `{"uri":"`+parentURI+`"}`)
	if err != nil || len(parentResp.Snapshots) != 1 || parentResp.Snapshots[0].Unit.URI != parentURI {
		t.Fatalf("parent standalone pull = %+v, %v", parentResp, err)
	}
}
