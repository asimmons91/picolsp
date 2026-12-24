package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/version"
	"github.com/asimmons91/picolsp/internal/workspace"
)

// Custom budget protocol names and constants (docs/PROTOCOL.md).
const (
	// MethodPicolspBudget is the server-to-client snapshot notification.
	MethodPicolspBudget = "picolsp/budget"
	// CommandGetBudget is the client-to-server pull command.
	CommandGetBudget = "picolsp.getBudget"

	budgetStateUpdated = "updated"
	budgetStateRemoved = "removed"
)

// BudgetUnit identifies the analyzed unit a snapshot belongs to.
type BudgetUnit struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// BudgetMetric reports one budget metric (tokens or characters).
type BudgetMetric struct {
	Used      int    `json:"used"`
	Limit     int    `json:"limit"`
	Remaining int    `json:"remaining"`
	Over      int    `json:"over"`
	Level     string `json:"level"`
}

// BudgetContributor is one tab/file contribution to a unit budget.
type BudgetContributor struct {
	Label       string `json:"label"`
	Kind        string `json:"kind"`
	URI         string `json:"uri"`
	Tab         *int   `json:"tab,omitempty"`
	Tokens      int    `json:"tokens"`
	Chars       int    `json:"chars"`
	Occurrences int    `json:"occurrences,omitempty"`
}

// BudgetSnapshot is the versioned snapshot payload for notifications and pull.
type BudgetSnapshot struct {
	ProtocolVersion  int                  `json:"protocolVersion"`
	State            string               `json:"state"`
	Unit             BudgetUnit           `json:"unit"`
	Tokens           *BudgetMetric        `json:"tokens,omitempty"`
	Characters       *BudgetMetric        `json:"characters,omitempty"`
	WarningThreshold *int                 `json:"warningThreshold,omitempty"`
	Contributors     *[]BudgetContributor `json:"contributors,omitempty"`
}

// GetBudgetResponse is the result of workspace/executeCommand picolsp.getBudget.
type GetBudgetResponse struct {
	ProtocolVersion int              `json:"protocolVersion"`
	Snapshots       []BudgetSnapshot `json:"snapshots"`
}

type sentBudget struct {
	serialized string
	unit       BudgetUnit
}

func invalidParams(message string) error {
	return jsonrpc2.NewError(jsonrpc2.ErrInvalidParams.Code, message)
}

// parseClientBudgetCapability parses capabilities.experimental.picolsp.budget.
// Invalid or absent capabilities return ok=false. Unknown JSON fields are
// ignored for forward compatibility.
func parseClientBudgetCapability(raw protocol.LSPAny) (versions []int, notifications bool, ok bool) {
	data := bytes.TrimSpace([]byte(raw))
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return nil, false, false
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil || root == nil {
		return nil, false, false
	}
	picoRaw, ok := root["picolsp"]
	if !ok {
		return nil, false, false
	}
	var pico map[string]json.RawMessage
	if err := json.Unmarshal(picoRaw, &pico); err != nil || pico == nil {
		return nil, false, false
	}
	budgetRaw, ok := pico["budget"]
	if !ok {
		return nil, false, false
	}
	var budget map[string]json.RawMessage
	if err := json.Unmarshal(budgetRaw, &budget); err != nil || budget == nil {
		return nil, false, false
	}
	versionsRaw, ok := budget["versions"]
	if !ok {
		return nil, false, false
	}
	if err := json.Unmarshal(versionsRaw, &versions); err != nil || len(versions) == 0 {
		return nil, false, false
	}
	if notifRaw, exists := budget["notifications"]; exists {
		if err := json.Unmarshal(notifRaw, &notifications); err != nil {
			return nil, false, false
		}
	}
	return versions, notifications, true
}

func highestCommonBudgetVersion(clientVersions, serverVersions []int) int {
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

// initialBudgetProtocolEnabled loads workspace-root .picolsp.json files before
// LSP settings are pulled. Defaults are enabled; with multiple roots the
// protocol is advertised if at least one root leaves it enabled (mixed roots
// are gated per unit at runtime). With no roots the default is enabled.
func initialBudgetProtocolEnabled(folders []workspace.Folder) bool {
	if len(folders) == 0 {
		return config.Default().Experimental.BudgetNotifications
	}
	for _, folder := range folders {
		cfg := config.Default()
		if folder.Path != "" {
			if layer, err := config.LoadFile(filepath.Join(folder.Path, config.DefaultPath)); err == nil {
				cfg, _ = config.Effective(layer)
			}
		}
		if cfg.Experimental.BudgetNotifications {
			return true
		}
	}
	return false
}

func negotiateBudgetProtocol(clientCap protocol.LSPAny, folders []workspace.Folder) (negotiated, notifications bool) {
	versions, wantNotifications, ok := parseClientBudgetCapability(clientCap)
	if !ok || !initialBudgetProtocolEnabled(folders) {
		return false, false
	}
	if highestCommonBudgetVersion(versions, version.BudgetProtocolVersions()) == 0 {
		return false, false
	}
	return true, wantNotifications
}

func addBudgetCapabilities(capabilities *protocol.ServerCapabilities) {
	capabilities.ExecuteCommandProvider.Commands = append(capabilities.ExecuteCommandProvider.Commands, CommandGetBudget)
	payload := map[string]any{
		"picolsp": map[string]any{
			"budget": map[string]any{
				"versions":      version.BudgetProtocolVersions(),
				"notifications": true,
			},
		},
	}
	if raw, err := json.Marshal(payload); err == nil {
		capabilities.Experimental = protocol.LSPAny(raw)
	}
}

func metricFor(used, limit, warningThreshold int, warningsEnabled bool) *BudgetMetric {
	level := "ok"
	if used > limit {
		level = "limit"
	} else if warningsEnabled && used*100 >= limit*warningThreshold {
		level = "warning"
	}
	remaining := limit - used
	if remaining < 0 {
		remaining = 0
	}
	over := used - limit
	if over < 0 {
		over = 0
	}
	return &BudgetMetric{
		Used: used, Limit: limit, Remaining: remaining, Over: over, Level: level,
	}
}

func buildBudgetSnapshot(u *analysis.Unit) BudgetSnapshot {
	threshold := u.Config.Budget.WarningThreshold
	contributors := make([]BudgetContributor, 0, len(u.Breakdown))
	for _, e := range u.Breakdown {
		if e.Tokens == 0 && e.Chars == 0 {
			continue
		}
		occ := e.Occurrences
		if occ < 1 {
			occ = 1
		}
		c := BudgetContributor{
			Label: e.Label, Kind: e.Kind, URI: e.URI,
			Tokens: e.Tokens, Chars: e.Chars, Occurrences: occ,
		}
		if e.Kind == "cart-tab" || e.HasTab {
			tab := e.Tab
			c.Tab = &tab
		}
		contributors = append(contributors, c)
	}
	return BudgetSnapshot{
		ProtocolVersion:  version.BudgetProtocolVersion,
		State:            budgetStateUpdated,
		Unit:             BudgetUnit{URI: u.RootURI, Name: u.Name, Kind: string(u.Kind)},
		Tokens:           metricFor(u.Tokens.Total, counting.TokenLimit, threshold, u.Config.Budget.Warnings),
		Characters:       metricFor(u.Chars, counting.CharLimit, threshold, u.Config.Budget.Warnings),
		WarningThreshold: &threshold,
		Contributors:     &contributors,
	}
}

func budgetUnitEnabled(snap *workspace.Snapshot, uri string) bool {
	return snap.ConfigForURI(uri).Experimental.BudgetNotifications
}

func unitHasBudgetSnapshot(u *analysis.Unit) bool {
	return u != nil && u.HasBudget && (u.Kind == analysis.UnitCart || u.Kind == analysis.UnitStandalone)
}

func budgetContextUnits(snap *workspace.Snapshot, curi string) []*analysis.Unit {
	if snap == nil {
		return nil
	}
	root := snap.RootUnits[curi]
	if root != nil {
		switch root.Kind {
		case analysis.UnitUnsupported:
			return nil
		case analysis.UnitCart:
			// A cart document selects its own snapshot.
			return []*analysis.Unit{root}
		case analysis.UnitStandalone:
			if len(snap.IncludedParents[curi]) == 0 {
				return []*analysis.Unit{root}
			}
			// An included .lua uses its parent contexts, not its own standalone
			// unit.
		}
	}
	parents := append([]*analysis.Unit(nil), snap.IncludedParents[curi]...)
	sort.SliceStable(parents, func(i, j int) bool {
		if parents[i] == nil || parents[j] == nil {
			return false
		}
		return parents[i].RootURI < parents[j].RootURI
	})
	return parents
}

func budgetContextSnapshots(snap *workspace.Snapshot, rawURI string) (snapshots []BudgetSnapshot, hasContext, hasEnabled bool) {
	if snap == nil {
		return []BudgetSnapshot{}, false, false
	}
	curi := workspace.NormalizeURI(rawURI)
	units := budgetContextUnits(snap, curi)
	out := make([]BudgetSnapshot, 0, len(units))
	seen := make(map[string]bool, len(units))
	for _, u := range units {
		if u == nil || !unitHasBudgetSnapshot(u) {
			continue
		}
		hasContext = true
		if !u.Config.Experimental.BudgetNotifications {
			continue
		}
		hasEnabled = true
		if seen[u.RootURI] {
			continue
		}
		seen[u.RootURI] = true
		out = append(out, buildBudgetSnapshot(u))
	}
	return out, hasContext, hasEnabled
}

// publishBudgetsLockedNoLock emits one coalesced pass of budget notifications
// for units whose serialized snapshot changed, plus removals for units that
// ceased to have a budget context. It is called at the end of a snapshot
// publish while opMu is held.
func (s *Server) publishBudgetsLockedNoLock(ctx context.Context, snap *workspace.Snapshot) {
	s.mu.Lock()
	enabled := s.budgetNegotiated && s.budgetNotifications
	prev := s.budgetSent
	s.mu.Unlock()
	if !enabled || snap == nil {
		return
	}
	conn := sessionConnFromContext(ctx)
	if conn == nil {
		return
	}
	if prev == nil {
		prev = make(map[string]sentBudget)
	}
	current := make(map[string]sentBudget, len(prev))
	parentRoots := map[string]bool{}
	for _, parents := range snap.IncludedParents {
		for _, p := range parents {
			if p != nil {
				parentRoots[p.RootURI] = true
			}
		}
	}
	uris := make([]string, 0, len(snap.RootUnits))
	for uri := range snap.RootUnits {
		uris = append(uris, uri)
	}
	sort.Strings(uris)
	for _, uri := range uris {
		u := snap.RootUnits[uri]
		if u != nil && u.Kind == analysis.UnitStandalone && len(snap.IncludedParents[uri]) > 0 && !parentRoots[u.RootURI] {
			// An included leaf .lua is represented by its parent contexts,
			// matching picolsp.getBudget; keep standalone units that are also
			// parents of another included file in chained includes.
			continue
		}
		if !unitHasBudgetSnapshot(u) || !u.Config.Experimental.BudgetNotifications {
			continue
		}
		payload := buildBudgetSnapshot(u)
		raw, err := json.Marshal(payload)
		if err != nil {
			s.logWarn("marshal budget snapshot for %s: %v", uri, err)
			continue
		}
		serialized := string(raw)
		if old, ok := prev[uri]; ok && old.serialized == serialized {
			current[uri] = old
			continue
		}
		if err := conn.Notify(ctx, MethodPicolspBudget, payload); err != nil {
			s.logWarn("budget notification failed for %s: %v", uri, err)
			if old, ok := prev[uri]; ok {
				current[uri] = old
			}
			continue
		}
		current[uri] = sentBudget{serialized: serialized, unit: payload.Unit}
	}
	if len(prev) > 0 {
		prevURIs := make([]string, 0, len(prev))
		for uri := range prev {
			prevURIs = append(prevURIs, uri)
		}
		sort.Strings(prevURIs)
		for _, uri := range prevURIs {
			if _, ok := current[uri]; ok {
				continue
			}
			if !budgetUnitEnabled(snap, uri) {
				// Disabled configuration suppresses custom messages; drop
				// tracking so re-enabling later emits a fresh snapshot.
				continue
			}
			removed := BudgetSnapshot{
				ProtocolVersion: version.BudgetProtocolVersion,
				State:           budgetStateRemoved,
				Unit:            prev[uri].unit,
			}
			if err := conn.Notify(ctx, MethodPicolspBudget, removed); err != nil {
				s.logWarn("budget removal notification failed for %s: %v", uri, err)
				current[uri] = prev[uri]
			}
		}
	}
	s.mu.Lock()
	s.budgetSent = current
	s.mu.Unlock()
}

// ExecuteCommand handles workspace/executeCommand, currently only the
// picolsp.getBudget pull command.
func (s *Server) ExecuteCommand(ctx context.Context, params *protocol.ExecuteCommandParams) (protocol.LSPAny, error) {
	if params == nil || params.Command != CommandGetBudget {
		return nil, invalidParams("unknown command")
	}
	if len(params.Arguments) != 1 {
		return nil, invalidParams(`picolsp.getBudget expects one argument: {"uri":"<document URI>"}`)
	}
	argRaw := bytes.TrimSpace([]byte(params.Arguments[0]))
	if len(argRaw) == 0 {
		return nil, invalidParams("picolsp.getBudget expects an object argument with a string uri")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(argRaw, &obj); err != nil || obj == nil {
		return nil, invalidParams("picolsp.getBudget argument must be an object with a string uri")
	}
	uriRaw, ok := obj["uri"]
	if !ok {
		return nil, invalidParams("picolsp.getBudget argument missing string uri")
	}
	var uriStr string
	if err := json.Unmarshal(uriRaw, &uriStr); err != nil || strings.TrimSpace(uriStr) == "" {
		return nil, invalidParams("picolsp.getBudget argument uri must be a non-empty string")
	}
	s.mu.Lock()
	negotiated := s.budgetNegotiated
	s.mu.Unlock()
	if !negotiated {
		return nil, requestFailed(errors.New("picolsp.getBudget unavailable: custom budget protocol not negotiated"))
	}
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return budgetResponse(GetBudgetResponse{ProtocolVersion: version.BudgetProtocolVersion, Snapshots: []BudgetSnapshot{}}), nil
	}
	snapshots, hasContext, hasEnabled := budgetContextSnapshots(snap, uriStr)
	if hasContext && !hasEnabled {
		return nil, requestFailed(errors.New("picolsp.getBudget disabled by configuration (experimental.budgetNotifications=false)"))
	}
	resp := GetBudgetResponse{
		ProtocolVersion: version.BudgetProtocolVersion,
		Snapshots:       snapshots,
	}
	return budgetResponse(resp), nil
}

func budgetResponse(resp GetBudgetResponse) protocol.LSPAny {
	if resp.Snapshots == nil {
		resp.Snapshots = []BudgetSnapshot{}
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		return nil
	}
	return protocol.LSPAny(raw)
}
