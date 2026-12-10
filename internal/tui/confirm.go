package tui

import (
	"fmt"
	"strings"

	"github.com/rykhalskyi/killswitch/internal/engine"
)

func (m Model) dialogWidth() int {
	modalWidth := m.width * 3 / 4
	if modalWidth > 84 {
		modalWidth = 84
	}
	if modalWidth < 44 {
		modalWidth = m.width - 2
	}
	if modalWidth > m.width {
		modalWidth = m.width
	}
	if modalWidth < 1 {
		modalWidth = 1
	}
	return modalWidth
}

func (m Model) dialogContentWidth(modalWidth int) int {
	contentW := modalWidth - 6
	if contentW > m.width-6 {
		contentW = m.width - 6
	}
	if contentW < 4 {
		contentW = 4
	}
	return contentW
}

func (m Model) renderPlanning(bodyHeight int) string {
	if bodyHeight < 6 {
		return truncateText("Building switch plan...", m.width)
	}
	modalWidth := m.dialogWidth()
	contentW := m.dialogContentWidth(modalWidth)

	target := m.selectedSwitch().name
	if m.planSwitch != "" {
		target = m.planSwitch
		for _, def := range m.switchDefs() {
			if def.id == m.planSwitch {
				target = def.name
				break
			}
		}
	}
	dir := strings.ToUpper(string(m.planDir))
	if dir == "" {
		dir = "SWITCH"
	}

	lines := []string{
		modalTitleStyle.Render(cell("BUILDING SWITCH PLAN", contentW)),
		"",
		cell(fmt.Sprintf("Preparing %s %s...", target, dir), contentW),
		cell("Observing live cluster state", contentW),
		"",
		cell("[ctrl+c] quit", contentW),
	}

	return modalBox.Render(strings.Join(lines, "\n"))
}

func (m Model) renderProgress(bodyHeight int) string {
	action := strings.ToUpper(string(m.pendingDirection()))
	if action == "" {
		action = "SWITCH"
	}
	if bodyHeight < 10 {
		return truncateText("Executing "+action+"...", m.width)
	}

	modalWidth := m.dialogWidth()
	contentW := m.dialogContentWidth(modalWidth)

	// modalBox adds a rounded border (2 rows) and vertical padding (2 rows).
	// Leave one row of breathing room on each side so the box never spans the
	// whole body and its footer (the quit hint) stays on screen.
	maxLines := bodyHeight - 6
	if maxLines < 4 {
		maxLines = 4
	}

	progress := m.execProgress
	if progress == "" {
		progress = "Starting..."
	}
	counter := fmt.Sprintf("Step %d/%d  ·  ok %d  ·  failed %d", m.execStep, m.execTotal, m.execOK, m.execFailed)

	header := []string{
		modalTitleStyle.Render(cell("EXECUTING "+action, contentW)),
		"",
		cell(progress, contentW),
	}
	footer := []string{
		"",
		cell(counter, contentW),
		cell("[ctrl+c] quit", contentW),
	}

	lines := header
	// Reserve the leading blank line, header and footer, then show as many
	// recent log lines as the body has room for.
	if room := maxLines - len(header) - len(footer) - 1; room > 0 && len(m.execLog) > 0 {
		start := len(m.execLog) - room
		if start < 0 {
			start = 0
		}
		lines = append(lines, "")
		for _, line := range m.execLog[start:] {
			lines = append(lines, cell(line, contentW))
		}
	}
	lines = append(lines, footer...)

	// Keep the modal within the height budget at all costs, preserving the
	// footer so the quit hint never gets cropped off the bottom.
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = cell("[ctrl+c] quit", contentW)
	}

	return modalBox.Render(strings.Join(lines, "\n"))
}

func (m Model) renderConfirm(bodyHeight int) string {
	plan := m.pendingPlan

	modalWidth := m.dialogWidth()
	contentW := m.dialogContentWidth(modalWidth)
	maxLines := bodyHeight - 4
	if maxLines < 1 {
		return truncateText("Confirm switch change? [y] yes / [n] no", m.width)
	}

	sw := m.selectedSwitch()
	if m.pendingSwitch != "" {
		sw = m.switchDefByID(m.pendingSwitch)
	}
	current := sw.positionText(engine.SwitchDefault)
	target := sw.positionText(engine.SwitchModified)
	dir := m.pendingDirection()
	if dir == engine.DirectionDefault {
		current, target = target, current
	}
	title := "CONFIRM SWITCH CHANGE"
	transition := sw.name + ": " + current + " → " + target
	actionLabel := string(dir)
	if sw.oneWay {
		title = "CONFIRM SHUTDOWN"
		transition = sw.name + ": press → SHUT DOWN"
		actionLabel = "shutdown"
	}

	lines := []string{
		modalTitleStyle.Render(title),
		"",
		cell(transition, contentW),
		cell(fmt.Sprintf("Action: %s · %d steps", actionLabel, len(plan.Items)), contentW),
		"",
	}

	// Reserve lines for the overflow notice, any conflict warnings, a blank
	// line, and the footer.
	noticeLines := 1
	if len(plan.Conflicts) > 0 {
		noticeLines += 2
	}
	available := maxLines - len(lines) - 2 - noticeLines
	if available < 1 {
		available = 1
	}
	show := len(plan.Items)
	if show > available {
		show = available
	}
	for i := 0; i < show; i++ {
		item := plan.Items[i]
		targetState := fmt.Sprintf("%v", item.DesiredValue)
		if item.Action == "flux.suspend" || item.Action == "flux.resume" || item.Action == "kubernetes.suspend" {
			targetState = "ACTIVE"
			if b, ok := item.DesiredValue.(bool); ok && b {
				targetState = "SUSPENDED"
			}
		}
		label := item.Resource.Kind + "/" + item.Resource.Name
		if item.Switch != "" && item.Switch != sw.id {
			label = item.Switch + " " + label
		}
		lines = append(lines, cell(fmt.Sprintf("%2d. %s → %s", i+1, label, targetState), contentW))
	}

	footer := "[y/enter] Confirm    [n/esc] Cancel"
	if len(plan.Conflicts) > 0 {
		footer = "[y/enter] Confirm    [f] Force override    [n/esc] Cancel"
	}

	if len(plan.Items) > show {
		lines = append(lines, cell(fmt.Sprintf("… and %d more", len(plan.Items)-show), contentW))
	}
	if len(plan.Conflicts) > 0 {
		reason := plan.Conflicts[0].ConflictReason
		if reason == "" {
			reason = "conflicts detected — execution may fail"
		}
		lines = append(lines, modalWarnStyle.Render(cell("⚠ "+reason, contentW)))
		if len(plan.Conflicts) > 1 {
			lines = append(lines, modalWarnStyle.Render(cell(fmt.Sprintf("⚠ and %d more conflicts", len(plan.Conflicts)-1), contentW)))
		}
	}

	lines = append(lines, "")
	lines = append(lines, cell(footer, contentW))

	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = cell(footer, contentW)
	}

	return modalBox.Render(strings.Join(lines, "\n"))
}
