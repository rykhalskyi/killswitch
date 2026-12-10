package tui

import (
	"context"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rykhalskyi/killswitch/internal/engine"
	"github.com/rykhalskyi/killswitch/internal/progress"
)

type viewMode int

const (
	viewList viewMode = iota
	viewDetail
	viewHistory
	viewHistoryDetail
	viewHistoryLog
	viewYAML
)

// switchDef describes one top-level switch in the main table.
type switchDef struct {
	id            string
	name          string
	description   string
	icon          string
	workflow      string
	oneWay        bool
	defaultAlias  string
	modifiedAlias string
}

var defaultSwitchDefs = []switchDef{
	{
		id:          "flux",
		name:        "Flux Reconciliation",
		description: "Suspend / restore all configured Flux Kustomizations and HelmReleases",
		icon:        "⭐",
		workflow:    "flux",
	},
}

type statusMsg struct {
	report *engine.StatusReport
	err    error
}

type planMsg struct {
	action    engine.Action
	switchID  string
	direction engine.Direction
	plan      *engine.Plan
	err       error
}

type execDoneMsg struct {
	report *engine.ExecutionReport
	err    error
}

type historyMsg struct {
	items []engine.HistoryItem
	err   error
}

type historyLogMsg struct {
	op    string
	lines []string
	err   error
}

type progressMsg struct {
	ev progress.Event
}

type Model struct {
	eng      *engine.Engine
	status   *engine.StatusReport
	switches []switchDef

	// layout
	width  int
	height int

	// navigation
	view          viewMode
	historyReturn viewMode
	cursor        int
	detailCursor  int
	historyCursor int

	historyDetailCursor int

	historyLogLines  []string
	historyLogScroll int
	historyLogOp     string
	historyLogReturn viewMode

	// switch YAML
	yamlLines  []string
	yamlScroll int

	// history
	history []engine.HistoryItem

	// confirmation / execution
	pendingPlan   *engine.Plan
	pendingAction engine.Action
	pendingSwitch string
	pendingDir    engine.Direction
	pendingForce  bool
	confirmOpen   bool
	planning      bool
	planSwitch    string
	planDir       engine.Direction
	executing     bool
	execProgress  string
	execLog       []string
	execStep      int
	execTotal     int
	execOK        int
	execFailed    int
	msgChan       chan tea.Msg

	errorMessage string
	infoMessage  string
}

func NewModel(eng *engine.Engine) Model {
	m := Model{eng: eng}
	if eng != nil {
		for _, sw := range eng.Switches() {
			oneWay := false
			if cfg := eng.Config(); cfg != nil {
				if wf := cfg.WorkflowForSwitch(sw.ID); wf != nil {
					oneWay = wf.OneWay
				}
			}
			m.switches = append(m.switches, switchDef{
				id:            sw.ID,
				name:          sw.Name,
				description:   sw.Description,
				icon:          sw.Icon,
				workflow:      sw.Workflow,
				oneWay:        oneWay,
				defaultAlias:  sw.Aliases.Default,
				modifiedAlias: sw.Aliases.Modified,
			})
		}
	}
	m.switches = fluxFirst(m.switches, m.fluxSwitchID())
	return m
}

// fluxFirst pins the main reconciliation switch to the top of the table
// regardless of its declaration order in switches.yaml.
func fluxFirst(defs []switchDef, fluxID string) []switchDef {
	if fluxID == "" {
		return defs
	}
	for i, def := range defs {
		if def.id != fluxID {
			continue
		}
		if i == 0 {
			return defs
		}
		out := make([]switchDef, 0, len(defs))
		out = append(out, def)
		out = append(out, defs[:i]...)
		out = append(out, defs[i+1:]...)
		return out
	}
	return defs
}

// switchDefs returns configured switches, falling back to the Flux default.
func (m Model) switchDefs() []switchDef {
	if len(m.switches) > 0 {
		return m.switches
	}
	return defaultSwitchDefs
}

// pendingDirection returns the planned switch position, falling back to the
// legacy action when only one was provided (older tests and call sites).
func (m Model) pendingDirection() engine.Direction {
	if m.pendingDir != "" {
		return m.pendingDir
	}
	if m.pendingAction == engine.ActionSuspend {
		return engine.DirectionModified
	}
	return engine.DirectionDefault
}

// switchDefByID returns the configured switch with the given id.
func (m Model) switchDefByID(id string) switchDef {
	for _, def := range m.switchDefs() {
		if def.id == id {
			return def
		}
	}
	return m.selectedSwitch()
}

// selectedSwitch returns the switch at the cursor.
func (m Model) selectedSwitch() switchDef {
	defs := m.switchDefs()
	if len(defs) == 0 {
		return switchDef{}
	}
	idx := m.cursor
	if idx < 0 {
		idx = 0
	}
	if idx >= len(defs) {
		idx = len(defs) - 1
	}
	return defs[idx]
}

func (m Model) Init() tea.Cmd {
	return m.fetchStatusCmd()
}

func (m Model) fetchStatusCmd() tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		rep, err := m.eng.Status(ctx)
		return statusMsg{report: rep, err: err}
	}
}

func (m Model) fetchPlanCmd(switchID string, dir engine.Direction, action engine.Action) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		plan, err := m.eng.BuildSwitchPlan(ctx, switchID, dir)
		return planMsg{action: action, switchID: switchID, direction: dir, plan: plan, err: err}
	}
}

func (m Model) fetchHistoryCmd() tea.Cmd {
	return func() tea.Msg {
		items, err := m.eng.History(50)
		return historyMsg{items: items, err: err}
	}
}

func (m Model) fetchHistoryLogCmd(op string) tea.Cmd {
	return func() tea.Msg {
		if m.eng == nil {
			return historyLogMsg{op: op, err: fmt.Errorf("engine not available")}
		}
		lines, err := m.eng.OperationLog(op)
		return historyLogMsg{op: op, lines: lines, err: err}
	}
}

func waitForProgress(ch <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		if ch == nil {
			return nil
		}
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

func (m *Model) startExecution(switchID string, dir engine.Direction, force bool) tea.Cmd {
	ch := make(chan tea.Msg, 256)
	m.executing = true
	m.msgChan = ch
	m.execStep = 0
	m.execTotal = 0
	m.execOK = 0
	m.execFailed = 0
	m.execLog = nil
	m.execProgress = fmt.Sprintf("Starting %s %s...", switchID, dir)

	go func() {
		defer close(ch)
		ctx := context.Background()
		report, err := m.eng.ExecuteSwitch(ctx, switchID, dir, force, func(ev progress.Event) {
			if ev.Kind == progress.KindLog {
				// Never block a transition on a flood of output lines; drop
				// them if the UI cannot keep up.
				select {
				case ch <- progressMsg{ev: ev}:
				default:
				}
				return
			}
			ch <- progressMsg{ev: ev}
		})
		ch <- execDoneMsg{report: report, err: err}
	}()

	return waitForProgress(ch)
}
