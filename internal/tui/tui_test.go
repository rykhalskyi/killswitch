package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/rykhalskyi/killswitch/internal/config"
	"github.com/rykhalskyi/killswitch/internal/engine"
	"github.com/rykhalskyi/killswitch/internal/flux"
	"github.com/rykhalskyi/killswitch/internal/journal"
)

type tuiFluxClient struct {
	observed map[string]bool
}

func (tuiFluxClient) DiscoverGVRs(context.Context) error { return nil }

func (tuiFluxClient) GetGVR(string) (schema.GroupVersionResource, error) {
	return schema.GroupVersionResource{}, nil
}

func (c tuiFluxClient) GetResource(_ context.Context, kind, namespace, name string) (*flux.ResourceInfo, error) {
	suspended := c.observed[kind+"/"+namespace+"/"+name]
	return &flux.ResourceInfo{Kind: kind, Namespace: namespace, Name: name, Suspended: suspended, Ready: "True"}, nil
}

func (tuiFluxClient) PatchSuspend(_ context.Context, kind, namespace, name string, suspend bool) (*flux.ResourceInfo, error) {
	return &flux.ResourceInfo{Kind: kind, Namespace: namespace, Name: name, Suspended: suspend, Ready: "True"}, nil
}

func sampleStatus(count int) *engine.StatusReport {
	orig := false
	res := make([]engine.ResourceStatusItem, 0, count)
	for i := 0; i < count; i++ {
		kind := "Kustomization"
		if i%2 == 1 {
			kind = "HelmRelease"
		}
		res = append(res, engine.ResourceStatusItem{
			Kind:              kind,
			Namespace:         "flux-system",
			Name:              fmt.Sprintf("resource-%02d", i),
			Exists:            true,
			OriginalSuspended: &orig,
			Ready:             "True",
		})
	}
	return &engine.StatusReport{
		GlobalStatus: engine.GlobalStatusRestored,
		Context:      "kind-homelab",
		Resources:    res,
	}
}

func samplePlan(count int) *engine.Plan {
	plan := &engine.Plan{Action: engine.ActionSuspend}
	for i := 0; i < count; i++ {
		plan.Items = append(plan.Items, engine.PlanItem{
			Resource: config.Resource{
				Kind:      "Kustomization",
				Namespace: "flux-system",
				Name:      fmt.Sprintf("resource-%02d", i),
			},
			Exists:          true,
			TargetSuspended: true,
		})
	}
	return plan
}

func sampleHistory(count int) []engine.HistoryItem {
	items := make([]engine.HistoryItem, 0, count)
	for i := 0; i < count; i++ {
		status := "success"
		if i%3 == 1 {
			status = "partial"
		} else if i%3 == 2 {
			status = "interrupted"
		}
		items = append(items, engine.HistoryItem{
			Op:         fmt.Sprintf("01TEST%02d", i),
			Action:     "suspend",
			Switch:     "media",
			SwitchName: "Media services",
			Workflow:   "media",
			Direction:  "off",
			StartedAt:  "2026-11-17T12:00:00Z",
			Status:     status,
			Targets:    15,
			OK:         14,
			Failed:     1,
			DurationMs: 4200,
			Steps: []engine.HistoryStep{
				{Step: "jellyfin", Action: "kubernetes.scale", Target: "Deployment/media/jellyfin", Status: "ok", Original: 3, Desired: 0, Observed: 0, DurationMs: 1200},
				{Step: "sonarr", Action: "kubernetes.scale", Target: "StatefulSet/media/sonarr", Status: "error", Error: "boom"},
			},
		})
	}
	return items
}

func checkDimensions(t *testing.T, m Model, label string) {
	t.Helper()
	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) != m.height {
		t.Fatalf("%s: got %d lines, want %d", label, len(lines), m.height)
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > m.width {
			t.Fatalf("%s: line %d width %d exceeds %d", label, i, w, m.width)
		}
	}
}

func TestViewDimensions(t *testing.T) {
	sizes := [][2]int{
		{80, 24},
		{100, 30},
		{120, 40},
		{60, 20},
		{40, 12},
		{24, 8},
	}

	for _, size := range sizes {
		w, h := size[0], size[1]

		m := NewModel(nil)
		m.width, m.height = w, h
		m.status = sampleStatus(15)
		checkDimensions(t, m, fmt.Sprintf("list %dx%d", w, h))

		m.view = viewDetail
		m.detailCursor = 12
		checkDimensions(t, m, fmt.Sprintf("detail %dx%d", w, h))

		m.pendingPlan = samplePlan(20)
		m.pendingAction = engine.ActionSuspend
		m.confirmOpen = true
		checkDimensions(t, m, fmt.Sprintf("confirm %dx%d", w, h))

		m.confirmOpen = false
		m.planning = true
		m.planSwitch = "pullini"
		m.planDir = engine.DirectionOff
		checkDimensions(t, m, fmt.Sprintf("planning %dx%d", w, h))

		m.planning = false
		m.executing = true
		m.execProgress = "[3/20] resource-03 (OK)"
		checkDimensions(t, m, fmt.Sprintf("progress %dx%d", w, h))

		m.executing = false
		m.view = viewHistory
		m.history = sampleHistory(20)
		m.historyCursor = 19
		checkDimensions(t, m, fmt.Sprintf("history %dx%d", w, h))
	}
}

func TestConfirmOverlayKeepsBackground(t *testing.T) {
	m := NewModel(nil)
	m.width, m.height = 100, 30
	m.status = sampleStatus(15)
	m.pendingPlan = samplePlan(3)
	m.pendingAction = engine.ActionSuspend
	m.confirmOpen = true

	view := m.View()
	if !strings.Contains(view, "CONFIRM SWITCH CHANGE") {
		t.Fatalf("expected confirm dialog, got:\n%s", view)
	}
	if !strings.Contains(view, "DESCRIPTION") {
		t.Fatalf("expected switch table to remain visible behind the dialog, got:\n%s", view)
	}
	if !strings.Contains(view, "Flux Reconciliation") {
		t.Fatalf("expected switch name in the background table, got:\n%s", view)
	}
	checkDimensions(t, m, "confirm overlay")
}

func TestPlanningOverlayShowsImmediately(t *testing.T) {
	m := NewModel(nil)
	m.width, m.height = 100, 30
	m.status = sampleStatus(15)
	m.cursor = 2
	m.planning = true
	m.planSwitch = "pullini"
	m.planDir = engine.DirectionOff

	view := m.View()
	if got := strings.Count(view, "BUILDING SWITCH PLAN"); got != 1 {
		t.Fatalf("expected one planning dialog, got %d:\n%s", got, view)
	}
	if !strings.Contains(view, "DESCRIPTION") {
		t.Fatalf("expected switch table to remain visible behind the dialog, got:\n%s", view)
	}
	checkDimensions(t, m, "planning overlay")
}

func TestProgressOverlayKeepsBackground(t *testing.T) {
	m := NewModel(nil)
	m.width, m.height = 100, 30
	m.status = sampleStatus(15)
	m.executing = true
	m.pendingAction = engine.ActionSuspend
	m.execStep = 3
	m.execTotal = 16
	m.execOK = 3
	m.execProgress = "[3/16] Kustomization/apps (OK)"

	view := m.View()
	if got := strings.Count(view, "EXECUTING MODIFIED"); got != 1 {
		t.Fatalf("expected one progress dialog, got %d:\n%s", got, view)
	}
	if !strings.Contains(view, "DESCRIPTION") {
		t.Fatalf("expected switch table to remain visible behind the dialog, got:\n%s", view)
	}
	checkDimensions(t, m, "progress overlay")
}

func TestProgressOverlayFooterStaysVisible(t *testing.T) {
	sizes := [][2]int{{80, 24}, {100, 30}, {120, 40}, {60, 20}}
	for _, size := range sizes {
		w, h := size[0], size[1]
		m := NewModel(nil)
		m.width, m.height = w, h
		m.status = sampleStatus(15)
		m.executing = true
		m.pendingAction = engine.ActionSuspend
		m.execStep, m.execTotal, m.execOK = 12, 30, 12
		m.execProgress = "[12/30] Node/control-plane-1 (OK)"
		for i := 0; i < 50; i++ {
			m.execLog = append(m.execLog, fmt.Sprintf("✓ step %02d completed", i))
		}
		// A single event carrying embedded newlines must be flattened so it
		// cannot blow the dialog past the terminal height.
		m.appendExecLog("multi\nline\r\noutput\there")

		view := m.View()
		if !strings.Contains(view, "[ctrl+c] quit") {
			t.Fatalf("%dx%d: progress dialog footer was cropped:\n%s", w, h, view)
		}
		checkDimensions(t, m, fmt.Sprintf("progress footer %dx%d", w, h))
	}
}

func TestToggleShowsPlanDialogImmediately(t *testing.T) {
	m := NewModel(nil)
	m.width, m.height = 100, 30
	m.status = statusFromStates(false, false)

	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	m = next.(Model)
	if cmd == nil || !m.planning || m.confirmOpen {
		t.Fatalf("toggle should start planning, got cmd=%v planning=%v confirm=%v", cmd != nil, m.planning, m.confirmOpen)
	}
	if view := m.View(); !strings.Contains(view, "BUILDING SWITCH PLAN") {
		t.Fatalf("planning dialog should appear before the plan arrives:\n%s", view)
	}

	next, _ = m.Update(planMsg{
		action: engine.ActionSuspend, switchID: "flux",
		direction: engine.DirectionOff, plan: samplePlan(2),
	})
	m = next.(Model)
	if m.planning || !m.confirmOpen {
		t.Fatalf("plan should replace planning with the confirm dialog, got planning=%v confirm=%v", m.planning, m.confirmOpen)
	}
}

func TestSwitchYAMLView(t *testing.T) {
	cfg := &config.Config{
		Switches: []config.Switch{{
			ID: "navidrome", Name: "Navidrome", Description: "Music server", Icon: "♪", Workflow: "navidrome",
		}},
		Workflows: map[string]*config.Workflow{
			"navidrome": {
				ID:       "navidrome",
				Name:     "Navidrome",
				Requires: config.Requires{Flux: config.RequiresSuspended},
				Steps: []config.Step{{
					ID:     "navidrome",
					Action: config.ActionKubeScale,
					Target: config.Resource{Kind: config.KindDeployment, Namespace: "navidrome", Name: "navidrome"},
					States: config.StepStates{
						Off: config.StateValues{"replicas": 0},
						On:  config.StateValues{"restore": "previous", "default": 1},
					},
				}},
			},
		},
	}
	eng := engine.New(cfg, nil, t.TempDir(), "test", nil)
	m := NewModel(eng)
	m.width, m.height = 100, 30
	m.status = statusFromStates(false, false)
	m.view = viewDetail

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = next.(Model)
	if m.view != viewYAML {
		t.Fatalf("y should open the YAML view, got view=%v", m.view)
	}
	view := m.View()
	for _, want := range []string{"   1  id: navidrome", "icon: ♪", "flux: suspended", "kind: Deployment"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected YAML view to contain %q:\n%s", want, view)
		}
	}
	if !strings.Contains(view, "YAML") {
		t.Fatalf("expected YAML breadcrumb, got:\n%s", view)
	}
	checkDimensions(t, m, "switch yaml")

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = next.(Model)
	if m.yamlScroll != 1 {
		t.Fatalf("j should scroll the YAML view, got %d", m.yamlScroll)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	m = next.(Model)
	if m.yamlScroll != len(m.yamlLines)-1 {
		t.Fatalf("G should jump to the end, got %d of %d", m.yamlScroll, len(m.yamlLines))
	}
	if view := m.View(); !strings.Contains(view, "replicas: 0") {
		t.Fatalf("expected the end of the YAML to be reachable:\n%s", view)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.view != viewDetail {
		t.Fatalf("esc should return to properties, got view=%v", m.view)
	}
}

func TestHistoryView(t *testing.T) {
	m := NewModel(nil)
	m.width, m.height = 100, 24
	m.view = viewHistory
	m.history = sampleHistory(3)

	view := m.View()
	if !strings.Contains(view, "Operation History") {
		t.Fatalf("expected history breadcrumb, got:\n%s", view)
	}
	if !strings.Contains(view, "SUCCESS") {
		t.Fatalf("expected operation status in history, got:\n%s", view)
	}
	if !strings.Contains(view, "4.2s") {
		t.Fatalf("expected formatted duration in history, got:\n%s", view)
	}
	if !strings.Contains(view, "Media services") {
		t.Fatalf("expected switch name in history, got:\n%s", view)
	}
	if !strings.Contains(view, "14/15") {
		t.Fatalf("expected completed/target step count in history, got:\n%s", view)
	}
	if !strings.Contains(view, "MODIFIED") {
		t.Fatalf("expected switch direction in history, got:\n%s", view)
	}
}

func TestHistoryJournalLogView(t *testing.T) {
	dir := t.TempDir()
	j, err := journal.Open(filepath.Join(dir, "journal.jsonl"))
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	_ = j.Append(&journal.Event{Op: "01LOG", Event: journal.EventOpStart, Action: "suspend", Switch: "cluster-shutdown", Direction: "off", Targets: 1})
	_ = j.Append(&journal.Event{Op: "01OTHER", Event: journal.EventOpStart, Action: "restore", Switch: "media"})
	_ = j.Close()

	m := NewModel(engine.New(nil, nil, dir, "test", nil))
	m.width, m.height = 100, 24
	m.view = viewHistory
	m.history = []engine.HistoryItem{{
		Op: "01LOG", SwitchName: "Cluster Shutdown", Direction: "off", OneWay: true,
		Status: "success", Targets: 1, OK: 1,
	}}

	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	m = next.(Model)
	if m.view != viewHistoryLog || cmd == nil {
		t.Fatalf("l should open the journal log, got view=%v cmd=%v", m.view, cmd)
	}
	next, _ = m.Update(cmd())
	m = next.(Model)

	view := m.View()
	if !strings.Contains(view, "op.start") {
		t.Fatalf("expected journal events in the log view:\n%s", view)
	}
	if strings.Contains(view, "01OTHER") {
		t.Fatalf("log view must only include the selected operation:\n%s", view)
	}

	m.historyLogLines = make([]string, 40)
	for i := range m.historyLogLines {
		m.historyLogLines[i] = fmt.Sprintf("line-%d", i)
	}
	m.historyLogScroll = 0
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = next.(Model)
	if m.historyLogScroll != 1 {
		t.Fatalf("j should scroll the journal log, got %d", m.historyLogScroll)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	m = next.(Model)
	if m.historyLogScroll != len(m.historyLogLines)-1 {
		t.Fatalf("G should jump to the end, got %d", m.historyLogScroll)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.view != viewHistory {
		t.Fatalf("esc should return to history, got view=%v", m.view)
	}
}

func TestHistoryDirectionLabel(t *testing.T) {
	cases := []struct {
		item engine.HistoryItem
		want string
	}{
		{engine.HistoryItem{Direction: "off"}, "MODIFIED"},
		{engine.HistoryItem{Direction: "on"}, "DEFAULT"},
		{engine.HistoryItem{Direction: "modified"}, "MODIFIED"},
		{engine.HistoryItem{Direction: "default"}, "DEFAULT"},
		{engine.HistoryItem{Action: "suspend"}, "MODIFIED"},
		{engine.HistoryItem{Action: "restore"}, "DEFAULT"},
		{engine.HistoryItem{Direction: "off", OneWay: true}, "ONE-WAY"},
	}
	for _, tc := range cases {
		if got := historyDirectionLabel(tc.item); got != tc.want {
			t.Errorf("historyDirectionLabel(%+v) = %q, want %q", tc.item, got, tc.want)
		}
	}
}

func TestHistoryDetailView(t *testing.T) {
	m := NewModel(nil)
	m.width, m.height = 100, 24
	m.view = viewHistory
	m.history = sampleHistory(2)

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.view != viewHistoryDetail {
		t.Fatalf("enter should open history details, got view=%v", m.view)
	}
	view := m.View()
	for _, want := range []string{"jellyfin", "kubernetes.scale", "want=0"} {
		if !strings.Contains(view, want) {
			t.Fatalf("history detail missing %q:\n%s", want, view)
		}
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	if m.historyDetailCursor != 1 {
		t.Fatalf("down should move history detail cursor, got %d", m.historyDetailCursor)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.view != viewHistory {
		t.Fatalf("esc should return to history, got view=%v", m.view)
	}
}

func TestBreadcrumb(t *testing.T) {
	m := NewModel(nil)
	m.width, m.height = 120, 40

	if got := m.breadcrumb(); got != "Flux Controls" {
		t.Fatalf("list breadcrumb = %q", got)
	}

	m.view = viewDetail
	if got := m.breadcrumb(); got != "Flux Controls › Flux Reconciliation › Properties" {
		t.Fatalf("detail breadcrumb = %q", got)
	}
	if view := m.View(); !strings.Contains(view, "Flux Controls › Flux Reconciliation › Properties") {
		t.Fatalf("detail view missing breadcrumb:\n%s", view)
	}

	m.view = viewHistory
	m.historyReturn = viewList
	if got := m.breadcrumb(); got != "Flux Controls › Operation History" {
		t.Fatalf("history breadcrumb = %q", got)
	}

	m.historyReturn = viewDetail
	if got := m.breadcrumb(); got != "Flux Controls › Flux Reconciliation › Operation History" {
		t.Fatalf("history-from-detail breadcrumb = %q", got)
	}
}

func TestHistoryNavigation(t *testing.T) {
	m := NewModel(nil)
	m.width, m.height = 100, 24
	m.view = viewDetail

	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = next.(Model)
	if m.view != viewHistory || m.historyReturn != viewDetail {
		t.Fatalf("h should open history from detail, got view=%v return=%v", m.view, m.historyReturn)
	}

	m.status = sampleStatus(4)
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m = next.(Model)
	if cmd != nil || m.confirmOpen || m.view != viewHistory {
		t.Fatalf("toggle must not run from history, got cmd=%v confirm=%v view=%v", cmd != nil, m.confirmOpen, m.view)
	}

	m.history = sampleHistory(3)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = next.(Model)
	if m.historyCursor != 1 {
		t.Fatalf("down should move history cursor, got %d", m.historyCursor)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.view != viewDetail {
		t.Fatalf("esc should return to detail, got view=%v", m.view)
	}
}

func TestTUIForceOverride(t *testing.T) {
	cfg := &config.Config{Flux: config.FluxConfig{
		Resources: []config.Resource{{Kind: config.KindKustomization, Namespace: "flux-system", Name: "apps"}},
	}}

	stateDir := t.TempDir()
	j, err := journal.Open(filepath.Join(stateDir, "journal.jsonl"))
	if err != nil {
		t.Fatalf("opening seed journal: %v", err)
	}
	from, to := false, true
	events := []journal.Event{
		{Op: "01SEED", Event: journal.EventOpStart, Action: journal.ActionSuspend, Context: "test", Targets: 1},
		{Op: "01SEED", Event: journal.EventResourceIntent, Action: journal.ActionSuspend, Kind: config.KindKustomization, Namespace: "flux-system", Name: "apps", From: &from, To: &to},
		{Op: "01SEED", Event: journal.EventResourceResult, Kind: config.KindKustomization, Namespace: "flux-system", Name: "apps", Status: journal.StatusOk, Observed: &to},
		{Op: "01SEED", Event: journal.EventOpEnd, Status: journal.StatusSuccess, OK: 1},
		{Op: "01RESTORE", Event: journal.EventOpStart, Action: journal.ActionRestore, Context: "test", Targets: 1},
		{Op: "01RESTORE", Event: journal.EventOpEnd, Status: journal.StatusSuccess, OK: 1},
	}
	for i := range events {
		if err := j.Append(&events[i]); err != nil {
			_ = j.Close()
			t.Fatalf("appending seed event: %v", err)
		}
	}
	if err := j.Close(); err != nil {
		t.Fatalf("closing seed journal: %v", err)
	}

	// External suspend after a clean restore: expected false, observed true.
	client := tuiFluxClient{observed: map[string]bool{"Kustomization/flux-system/apps": true}}
	eng := engine.New(cfg, client, stateDir, "test", nil)
	ctx := context.Background()
	if err := eng.Init(ctx); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer eng.Close()

	if _, err := eng.Execute(ctx, engine.ActionSuspend, false, nil); err != engine.ErrConflict {
		t.Fatalf("expected a real conflict without force, got %v", err)
	}

	m := NewModel(eng)
	m.pendingPlan = samplePlan(1)
	m.pendingPlan.Conflicts = []engine.PlanItem{m.pendingPlan.Items[0]}
	m.pendingAction = engine.ActionSuspend
	m.confirmOpen = true

	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	m = next.(Model)
	if cmd == nil || !m.pendingForce || !m.executing || m.confirmOpen {
		t.Fatalf("f should confirm a forced execution, got force=%v executing=%v confirm=%v", m.pendingForce, m.executing, m.confirmOpen)
	}

	done := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-m.msgChan:
			if !ok {
				report, err := eng.History(1)
				if err != nil || len(report) == 0 || report[0].Status != "success" {
					t.Fatalf("forced execution was not journaled: %v %+v", err, report)
				}
				if report[0].Action != string(engine.ActionSuspend) {
					t.Fatalf("forced execution journaled wrong action: %s", report[0].Action)
				}
				return
			}
		case <-done:
			t.Fatal("timed out waiting for forced execution")
		}
	}
}

func TestDetailScrolling(t *testing.T) {
	m := NewModel(nil)
	m.width, m.height = 100, 24
	m.status = sampleStatus(50)
	m.view = viewDetail
	m.detailCursor = 49

	view := m.View()
	if !strings.Contains(view, "of 50") {
		t.Fatalf("expected scroll range indicator, got:\n%s", view)
	}
	if !strings.Contains(view, "resource-49") {
		t.Fatalf("expected selected resource to be visible")
	}
}

func statusFromStates(states ...bool) *engine.StatusReport {
	orig := false
	res := make([]engine.ResourceStatusItem, 0, len(states))
	for i, suspended := range states {
		res = append(res, engine.ResourceStatusItem{
			Kind:              "Kustomization",
			Namespace:         "flux-system",
			Name:              fmt.Sprintf("resource-%02d", i),
			Exists:            true,
			CurrentSuspended:  suspended,
			OriginalSuspended: &orig,
			Ready:             "True",
		})
	}
	return &engine.StatusReport{Resources: res}
}

func TestNextAction(t *testing.T) {
	m := NewModel(nil)
	if _, ok := m.nextAction(); ok {
		t.Fatal("expected no action without status")
	}

	m.status = statusFromStates(false, false)
	if action, ok := m.nextAction(); !ok || action != engine.ActionSuspend {
		t.Fatalf("switch ON should suspend, got %q ok=%v", action, ok)
	}

	m.status = statusFromStates(true, true)
	if action, ok := m.nextAction(); !ok || action != engine.ActionRestore {
		t.Fatalf("switch OFF should restore, got %q ok=%v", action, ok)
	}

	// A partially frozen cluster still leaves reconciliation active somewhere,
	// so the switch is ON and toggling turns it fully OFF.
	m.status = statusFromStates(true, false)
	if action, ok := m.nextAction(); !ok || action != engine.ActionSuspend {
		t.Fatalf("mixed cluster should suspend, got %q ok=%v", action, ok)
	}
}

func TestFluxSwitchPinnedFirst(t *testing.T) {
	cfg := &config.Config{
		Switches: []config.Switch{
			{ID: "navidrome", Name: "Navidrome", Workflow: "navidrome"},
			{ID: "flux", Name: "Flux Reconciliation", Icon: "⭐", Workflow: "flux"},
		},
		Workflows: map[string]*config.Workflow{
			"flux":      {ID: "flux", Name: "Flux"},
			"navidrome": {ID: "navidrome", Name: "Navidrome"},
		},
	}
	eng := engine.New(cfg, nil, t.TempDir(), "test", nil)
	m := NewModel(eng)
	m.width, m.height = 100, 30
	m.status = statusFromStates(false, false)

	defs := m.switchDefs()
	if len(defs) != 2 || defs[0].id != "flux" {
		t.Fatalf("flux switch should be pinned first, got %+v", defs)
	}
	view := m.View()
	if !strings.Contains(view, "⭐ Flux Reconciliation") {
		t.Fatalf("expected the configured flux icon, got:\n%s", view)
	}
	checkDimensions(t, m, "pinned flux")
}

func TestSwitchIconSlotAlignment(t *testing.T) {
	withIcon := switchNameText("  ", "⭐", "Navidrome")
	withoutIcon := switchNameText("  ", "", "Navidrome")
	if lipgloss.Width(withIcon) != lipgloss.Width(withoutIcon) {
		t.Fatalf("icon slot must keep names aligned: %q vs %q", withIcon, withoutIcon)
	}
	if strings.Contains(withoutIcon, "⭐") {
		t.Fatalf("unset icon must leave a blank slot, got %q", withoutIcon)
	}
}

func TestSwitchPosition(t *testing.T) {
	def := switchDef{id: "flux"}
	m := NewModel(nil)
	if got := m.switchState(def); got.label != "… LOADING" || got.known {
		t.Fatalf("nil status switch = %+v", got)
	}

	m.status = statusFromStates(false, false)
	if got := m.switchState(def); !got.known || got.modified || got.label != "● DEFAULT" {
		t.Fatalf("all active switch = %+v", got)
	}

	m.status = statusFromStates(true, true)
	if got := m.switchState(def); !got.known || !got.modified || got.label != "○ MODIFIED" {
		t.Fatalf("all suspended switch = %+v", got)
	}

	m.status = statusFromStates(true, false)
	if got := m.switchState(def); !got.known || got.modified || got.label != "● DEFAULT" {
		t.Fatalf("mixed cluster switch should stay DEFAULT, got %+v", got)
	}
}

func TestSwitchAliasesDriveTUIDisplay(t *testing.T) {
	def := switchDef{id: "navidrome", defaultAlias: "on", modifiedAlias: "off"}
	if got := mapSwitchState(engine.SwitchDefault, def); got.label != "● on" || got.modified {
		t.Fatalf("default alias = %+v", got)
	} else if got.style.GetForeground() != defaultStyle.GetForeground() {
		t.Fatalf("default position must be green, got %v", got.style.GetForeground())
	}
	if got := mapSwitchState(engine.SwitchModified, def); got.label != "○ off" || !got.modified {
		t.Fatalf("modified alias = %+v", got)
	} else if got.style.GetForeground() != modifiedStyle.GetForeground() {
		t.Fatalf("modified position must be orange, got %v", got.style.GetForeground())
	}
	if got := mapSwitchState(engine.SwitchDefault, switchDef{id: "plain"}); got.label != "● DEFAULT" {
		t.Fatalf("fallback default label = %+v", got)
	}
	if got := mapSwitchState(engine.SwitchModified, switchDef{id: "plain"}); got.label != "○ MODIFIED" {
		t.Fatalf("fallback modified label = %+v", got)
	}
}

func TestClusterState(t *testing.T) {
	m := NewModel(nil)
	if label, _ := m.clusterState(); label != "… LOADING" {
		t.Fatalf("nil status cluster = %q", label)
	}

	cases := []struct {
		name   string
		status *engine.StatusReport
		want   string
	}{
		{"all active", statusFromStates(false, false), "RESTORED"},
		{"all suspended", statusFromStates(true, true), "SUSPENDED"},
		{"mixed", statusFromStates(true, false), "MIXED"},
		{
			"missing",
			&engine.StatusReport{Resources: []engine.ResourceStatusItem{{Kind: "Kustomization", Exists: false}}},
			"MISSING",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m.status = tc.status
			if got, _ := m.clusterState(); got != tc.want {
				t.Fatalf("cluster state = %q, want %q", got, tc.want)
			}
		})
	}

	// Everything is active, but it no longer matches the recorded baseline.
	orig := true
	m.status = &engine.StatusReport{Resources: []engine.ResourceStatusItem{{
		Kind: "Kustomization", Exists: true, CurrentSuspended: false, OriginalSuspended: &orig,
	}}}
	if got, _ := m.clusterState(); got != "DRIFT" {
		t.Fatalf("cluster state = %q, want DRIFT", got)
	}
}

func TestOneWaySwitchActsAsButton(t *testing.T) {
	m := NewModel(nil)
	m.switches = []switchDef{{id: "cluster-shutdown", name: "Cluster Shutdown", oneWay: true}}
	m.status = &engine.StatusReport{Switches: []engine.SwitchStatus{{
		ID: "cluster-shutdown", State: engine.SwitchReady, OneWay: true,
	}}}

	id, dir, ok := m.nextTransition()
	if !ok || id != "cluster-shutdown" || dir != engine.DirectionOff {
		t.Fatalf("one-way transition = %q %q %v, want cluster-shutdown off", id, dir, ok)
	}

	if got := m.switchStateAt(0).label; got != "▶ SHUTDOWN" {
		t.Fatalf("one-way state = %q, want SHUTDOWN", got)
	}

	m.status.Switches[0].State = engine.SwitchDown
	if got := m.switchStateAt(0).label; got != "○ DOWN" {
		t.Fatalf("one-way state = %q, want DOWN", got)
	}

	if _, _, ok := m.nextTransition(); !ok {
		t.Fatal("button must stay usable after the targets are down")
	}
}
