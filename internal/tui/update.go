package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rykhalskyi/killswitch/internal/engine"
	"github.com/rykhalskyi/killswitch/internal/progress"
)

func (m Model) pendingTransition() (string, engine.Direction) {
	if m.pendingSwitch != "" {
		return m.pendingSwitch, m.pendingDir
	}
	sw := m.selectedSwitch()
	return sw.id, m.pendingDirection()
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case statusMsg:
		if msg.err != nil {
			m.errorMessage = fmt.Sprintf("Error fetching status: %v", msg.err)
		} else {
			m.status = msg.report
			m.errorMessage = ""
			if m.status != nil && m.detailCursor >= len(m.status.Resources) {
				m.detailCursor = len(m.status.Resources) - 1
				if m.detailCursor < 0 {
					m.detailCursor = 0
				}
			}
		}
		return m, nil

	case planMsg:
		m.planning = false
		if msg.err != nil {
			m.errorMessage = fmt.Sprintf("Error building plan: %v", msg.err)
			m.confirmOpen = false
			return m, nil
		}
		m.pendingPlan = msg.plan
		m.pendingAction = msg.action
		m.pendingSwitch = msg.switchID
		m.pendingDir = msg.direction
		m.pendingForce = false
		m.confirmOpen = true
		return m, nil

	case historyMsg:
		if msg.err != nil {
			m.errorMessage = fmt.Sprintf("Error loading history: %v", msg.err)
		} else {
			m.history = msg.items
			m.errorMessage = ""
			if m.historyCursor >= len(m.history) {
				m.historyCursor = len(m.history) - 1
				if m.historyCursor < 0 {
					m.historyCursor = 0
				}
			}
		}
		return m, nil

	case historyLogMsg:
		m.historyLogOp = msg.op
		m.historyLogScroll = 0
		if msg.err != nil {
			m.historyLogLines = nil
			m.errorMessage = fmt.Sprintf("Error loading journal: %v", msg.err)
		} else {
			m.historyLogLines = msg.lines
			m.errorMessage = ""
		}
		return m, nil

	case progressMsg:
		ev := msg.ev
		if ev.Total > 0 {
			m.execTotal = ev.Total
		}
		if ev.Step > 0 {
			m.execStep = ev.Step
		}
		switch ev.Kind {
		case progress.KindStart:
			m.execProgress = fmt.Sprintf("[%d/%d] %s", ev.Step, ev.Total, ev.Message)
			m.appendExecLog("→ " + ev.Message)
		case progress.KindLog:
			m.appendExecLog("  " + ev.Message)
		case progress.KindResult:
			if ev.Err != nil {
				m.execFailed++
				m.execProgress = fmt.Sprintf("[%d/%d] %s (FAILED: %v)", ev.Step, ev.Total, ev.Resource.Name, ev.Err)
				m.appendExecLog(fmt.Sprintf("✗ %s: %v", ev.Message, ev.Err))
			} else {
				m.execOK++
				m.execProgress = fmt.Sprintf("[%d/%d] %s (OK)", ev.Step, ev.Total, ev.Resource.Name)
				m.appendExecLog("✓ " + ev.Message)
			}
		}
		return m, waitForProgress(m.msgChan)

	case execDoneMsg:
		m.executing = false
		m.msgChan = nil
		m.confirmOpen = false
		m.pendingPlan = nil
		m.pendingForce = false
		m.planning = false
		m.execProgress = ""
		m.execLog = nil
		if msg.err != nil {
			m.errorMessage = fmt.Sprintf("Execution error: %v", msg.err)
			m.infoMessage = ""
		} else {
			m.infoMessage = fmt.Sprintf("Operation %s completed (%d ok, %d failed)", msg.report.Op, msg.report.OK, msg.report.Failed)
			m.errorMessage = ""
		}
		return m, tea.Batch(m.fetchStatusCmd(), m.fetchHistoryCmd())

	case tea.KeyMsg:
		if m.executing {
			if msg.String() == "ctrl+c" {
				return m, tea.Quit
			}
			return m, nil
		}

		if m.planning {
			// The plan request is already in flight; ignore further input so
			// repeated Ctrl+T presses cannot stack dialogs.
			if msg.String() == "ctrl+c" || msg.String() == "q" {
				return m, tea.Quit
			}
			return m, nil
		}

		if m.confirmOpen {
			switch msg.String() {
			case "y", "Y", "enter":
				m.confirmOpen = false
				switchID, dir := m.pendingTransition()
				return m, m.startExecution(switchID, dir, false)
			case "f", "F":
				if m.pendingPlan == nil || len(m.pendingPlan.Conflicts) == 0 {
					return m, nil
				}
				m.confirmOpen = false
				m.pendingForce = true
				switchID, dir := m.pendingTransition()
				return m, m.startExecution(switchID, dir, true)
			case "n", "N", "esc", "q":
				m.confirmOpen = false
				m.pendingPlan = nil
				m.pendingForce = false
				return m, nil
			}
			return m, nil
		}

		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit

		case "ctrl+t", "t", " ":
			if m.view == viewHistory || m.view == viewHistoryDetail || m.view == viewHistoryLog || m.view == viewYAML {
				return m, nil
			}
			switchID, dir, ok := m.nextTransition()
			if !ok {
				m.errorMessage = "Status not loaded yet"
				return m, nil
			}
			m.errorMessage = ""
			m.infoMessage = ""
			m.planning = true
			m.planSwitch = switchID
			m.planDir = dir
			return m, m.fetchPlanCmd(switchID, dir, engine.LegacyAction(dir))

		case "r", "u":
			if m.view == viewHistoryLog {
				return m, m.fetchHistoryLogCmd(m.historyLogOp)
			}
			if m.view == viewHistory || m.view == viewHistoryDetail {
				return m, tea.Batch(m.fetchStatusCmd(), m.fetchHistoryCmd())
			}
			return m, m.fetchStatusCmd()

		case "h":
			if m.view == viewHistory {
				return m, nil
			}
			if m.view == viewHistoryDetail || m.view == viewHistoryLog {
				m.view = viewHistory
				return m, nil
			}
			m.historyReturn = m.view
			m.view = viewHistory
			m.historyCursor = 0
			m.errorMessage = ""
			return m, m.fetchHistoryCmd()

		case "l", "L":
			if m.view != viewHistory && m.view != viewHistoryDetail {
				return m, nil
			}
			item := m.selectedHistory()
			if item == nil {
				return m, nil
			}
			m.historyLogReturn = m.view
			m.view = viewHistoryLog
			m.historyLogOp = item.Op
			m.historyLogLines = []string{"Loading journal…"}
			m.historyLogScroll = 0
			m.errorMessage = ""
			return m, m.fetchHistoryLogCmd(item.Op)

		case "y", "Y":
			if m.view == viewDetail {
				m.openSwitchYAML()
			}
			return m, nil

		case "up", "k":
			switch m.view {
			case viewHistory:
				if m.historyCursor > 0 {
					m.historyCursor--
				}
			case viewHistoryDetail:
				if m.historyDetailCursor > 0 {
					m.historyDetailCursor--
				}
			case viewHistoryLog:
				if m.historyLogScroll > 0 {
					m.historyLogScroll--
				}
			case viewDetail:
				if m.detailCursor > 0 {
					m.detailCursor--
				}
			case viewYAML:
				if m.yamlScroll > 0 {
					m.yamlScroll--
				}
			default:
				if m.cursor > 0 {
					m.cursor--
				}
			}
			return m, nil

		case "down", "j":
			switch m.view {
			case viewHistory:
				if m.historyCursor < len(m.history)-1 {
					m.historyCursor++
				}
			case viewHistoryDetail:
				if m.historyDetailCursor < len(m.historyDetailSteps())-1 {
					m.historyDetailCursor++
				}
			case viewHistoryLog:
				if m.historyLogScroll < len(m.historyLogLines)-1 {
					m.historyLogScroll++
				}
			case viewDetail:
				max := 0
				if m.status != nil {
					max = len(m.status.Resources) - 1
				}
				if m.detailCursor < max {
					m.detailCursor++
				}
			case viewYAML:
				if m.yamlScroll < len(m.yamlLines)-1 {
					m.yamlScroll++
				}
			default:
				if m.cursor < len(m.switchDefs())-1 {
					m.cursor++
				}
			}
			return m, nil

		case "g":
			if m.view == viewYAML {
				m.yamlScroll = 0
			}
			if m.view == viewHistoryLog {
				m.historyLogScroll = 0
			}
			return m, nil

		case "G":
			if m.view == viewYAML && len(m.yamlLines) > 0 {
				m.yamlScroll = len(m.yamlLines) - 1
			}
			if m.view == viewHistoryLog && len(m.historyLogLines) > 0 {
				m.historyLogScroll = len(m.historyLogLines) - 1
			}
			return m, nil

		case "pgup":
			if m.view == viewYAML {
				m.yamlScroll -= 10
				if m.yamlScroll < 0 {
					m.yamlScroll = 0
				}
			}
			if m.view == viewHistoryLog {
				m.historyLogScroll -= 10
				if m.historyLogScroll < 0 {
					m.historyLogScroll = 0
				}
			}
			return m, nil

		case "pgdown":
			if m.view == viewYAML {
				m.yamlScroll += 10
				if m.yamlScroll > len(m.yamlLines)-1 {
					m.yamlScroll = len(m.yamlLines) - 1
				}
				if m.yamlScroll < 0 {
					m.yamlScroll = 0
				}
			}
			if m.view == viewHistoryLog {
				m.historyLogScroll += 10
				if m.historyLogScroll > len(m.historyLogLines)-1 {
					m.historyLogScroll = len(m.historyLogLines) - 1
				}
				if m.historyLogScroll < 0 {
					m.historyLogScroll = 0
				}
			}
			return m, nil

		case "enter":
			if m.view == viewList {
				m.view = viewDetail
				m.detailCursor = 0
			} else if m.view == viewHistory && len(m.history) > 0 {
				m.view = viewHistoryDetail
				m.historyDetailCursor = 0
			}
			return m, nil

		case "esc":
			switch m.view {
			case viewHistory:
				m.view = m.historyReturn
			case viewHistoryDetail:
				m.view = viewHistory
			case viewHistoryLog:
				m.view = m.historyLogReturn
			case viewDetail:
				m.view = viewList
			case viewYAML:
				m.view = viewDetail
			}
			return m, nil
		}
	}

	return m, nil
}

// execLogLimit bounds the rolling execution log so a chatty command cannot grow
// memory without bound.
const execLogLimit = 500

// execLogReplacer flattens control whitespace so a command that emits carriage
// returns or embedded newlines cannot inflate the progress dialog's height.
var execLogReplacer = strings.NewReplacer(
	"\r\n", " ",
	"\r", " ",
	"\n", " ",
	"\t", " ",
)

func (m *Model) appendExecLog(line string) {
	line = execLogReplacer.Replace(line)
	if strings.TrimSpace(line) == "" {
		return
	}
	m.execLog = append(m.execLog, line)
	if len(m.execLog) > execLogLimit {
		m.execLog = m.execLog[len(m.execLog)-execLogLimit:]
	}
}
