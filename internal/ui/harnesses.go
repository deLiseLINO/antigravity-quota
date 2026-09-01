package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deLiseLINO/antigravity-quota/internal/config"
)

// beginApplyToHarnesses opens the target selector for the current account.
func (m Model) beginApplyToHarnesses() (tea.Model, tea.Cmd) {
	if m.activeAccount() == nil {
		return m, nil
	}

	m.resetHelpState()
	m.resetActionMenuState()
	m.resetDeleteState()
	m.resetHarnessTargetState()
	m.RestoreConfirm = false
	m.ShowInfo = false
	m.Notice = ""
	m.Err = nil
	m.HarnessTargetSelectVisible = true
	m.HarnessTargetCursor = 0
	m.HarnessTargetSelection = m.defaultHarnessTargetSelection()
	return m, nil
}

func (m Model) defaultHarnessTargetSelection() map[config.HarnessTarget]bool {
	selection := make(map[config.HarnessTarget]bool)
	for _, info := range config.DetectHarnessTargets() {
		selection[info.Target] = info.Available
	}
	if m.LastApplyTargets != nil {
		for target := range selection {
			selection[target] = false
		}
		for _, target := range config.NormalizeHarnessTargets(m.LastApplyTargets) {
			selection[target] = true
		}
	}
	return selection
}

func (m *Model) resetHarnessTargetState() {
	m.HarnessTargetSelectVisible = false
	m.HarnessApplyConfirm = false
	m.HarnessTargetCursor = 0
	m.HarnessTargetSelection = nil
}

func (m Model) selectedHarnessTargets() []config.HarnessTarget {
	targets := make([]config.HarnessTarget, 0, len(m.HarnessTargetSelection))
	for _, target := range config.SupportedHarnessTargets() {
		if m.HarnessTargetSelection[target] {
			targets = append(targets, target)
		}
	}
	return targets
}

func (m Model) handleHarnessTargetSelection(keyStr string) (tea.Model, tea.Cmd) {
	targets := config.SupportedHarnessTargets()
	if len(targets) == 0 {
		m.resetHarnessTargetState()
		return m, nil
	}
	if m.HarnessTargetCursor < 0 || m.HarnessTargetCursor >= len(targets) {
		m.HarnessTargetCursor = 0
	}

	switch keyStr {
	case "q", "ctrl+c":
		m.resetHarnessTargetState()
		return m, tea.Quit
	case "esc":
		m.resetHarnessTargetState()
		return m, nil
	case "up", "k":
		m.HarnessTargetCursor = (m.HarnessTargetCursor - 1 + len(targets)) % len(targets)
		return m, nil
	case "down", "j":
		m.HarnessTargetCursor = (m.HarnessTargetCursor + 1) % len(targets)
		return m, nil
	case " ", "space":
		target := targets[m.HarnessTargetCursor]
		m.HarnessTargetSelection[target] = !m.HarnessTargetSelection[target]
		return m, nil
	case "a":
		for _, target := range targets {
			m.HarnessTargetSelection[target] = true
		}
		return m, nil
	case "enter":
		return m.confirmHarnessTargetSelection()
	}

	index, err := strconv.Atoi(keyStr)
	if err == nil && index >= 1 && index <= len(targets) {
		m.HarnessTargetCursor = index - 1
		target := targets[m.HarnessTargetCursor]
		m.HarnessTargetSelection[target] = !m.HarnessTargetSelection[target]
		return m, nil
	}
	return m, nil
}

func (m Model) handleHarnessApplyConfirm(keyStr string) (tea.Model, tea.Cmd) {
	switch keyStr {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.resetHarnessTargetState()
		return m, nil
	case "enter":
		account := cloneToken(m.activeAccount())
		if account == nil {
			m.resetHarnessTargetState()
			return m, nil
		}

		m.LastApplyTargets = config.NormalizeHarnessTargets(m.selectedHarnessTargets())
		m.resetHarnessTargetState()
		m.ShowInfo = false
		m.Notice = "Applying account to selected harnesses..."
		m.Err = nil
		m.Loading = true
		if m.LoadingMap == nil {
			m.LoadingMap = make(map[string]bool)
		}
		m.LoadingMap[account.Key] = true
		state := m.uiStateSnapshot()
		state.LastApplyTargets = cloneHarnessTargets(m.LastApplyTargets)
		return m, ApplyAccountToTargetsCmd(account, m.LastApplyTargets, state)
	}
	return m, nil
}

func (m Model) handleHarnessApplyFinished(msg HarnessApplyFinishedMsg) (tea.Model, tea.Cmd) {
	m.Loading = false
	if msg.Accounts == nil {
		m.Notice = msg.Notice
		m.Err = msg.Err
		return m, nil
	}
	nextModel, nextCmd := m.Update(AccountsMsg{
		ActiveKey: msg.ActiveKey,
		Accounts:  msg.Accounts,
		Notice:    msg.Notice,
	})
	next, ok := nextModel.(Model)
	if !ok {
		return m, nextCmd
	}
	next.Err = msg.Err
	return next, nextCmd
}

func (m Model) handleRestoreOMPFinished(msg RestoreOMPFinishedMsg) (tea.Model, tea.Cmd) {
	m.Loading = false
	if msg.Accounts == nil {
		m.Notice = msg.Notice
		m.Err = msg.Err
		return m, nil
	}
	nextModel, nextCmd := m.Update(AccountsMsg{
		ActiveKey: msg.ActiveKey,
		Accounts:  msg.Accounts,
		Notice:    msg.Notice,
	})
	next, ok := nextModel.(Model)
	if !ok {
		return m, nextCmd
	}
	next.Err = msg.Err
	return next, nextCmd
}

func (m Model) confirmHarnessTargetSelection() (tea.Model, tea.Cmd) {
	m.HarnessTargetSelectVisible = false
	m.HarnessApplyConfirm = true
	return m, nil
}

// ApplyAccountToTargetsCmd persists the target preference before applying the
// account, then reloads annotated canonical accounts for immediate badge use.
func ApplyAccountToTargetsCmd(account *config.TokenFile, targets []config.HarnessTarget, state config.UIState) tea.Cmd {
	accountSnapshot := cloneToken(account)
	targetSnapshot := config.NormalizeHarnessTargets(targets)
	state.LastApplyTargets = cloneHarnessTargets(targetSnapshot)
	return func() tea.Msg {
		var operationErrors []error
		if err := config.SaveUIState(state); err != nil {
			operationErrors = append(operationErrors, fmt.Errorf("save harness target preferences: %w", err))
		}

		results := config.ApplyAccountToTargets(accountSnapshot, targetSnapshot)
		notice, applyErr := harnessApplySummary(results)
		if applyErr != nil {
			operationErrors = append(operationErrors, applyErr)
		}

		accounts, err := config.LoadAllTokens()
		if err != nil {
			operationErrors = append(operationErrors, fmt.Errorf("reload accounts after harness apply: %w", err))
		}
		operationErr := errors.Join(operationErrors...)
		if operationErr != nil && notice != "" {
			operationErr = fmt.Errorf("%s: %w", notice, operationErr)
		}
		return HarnessApplyFinishedMsg{
			ActiveKey: accountSnapshotKey(accountSnapshot),
			Accounts:  accounts,
			Results:   results,
			Notice:    notice,
			Err:       operationErr,
		}
	}
}

func accountSnapshotKey(account *config.TokenFile) string {
	if account == nil {
		return ""
	}
	return account.Key
}

func cloneHarnessTargets(targets []config.HarnessTarget) []config.HarnessTarget {
	if targets == nil {
		return nil
	}
	return append([]config.HarnessTarget{}, targets...)
}

func harnessApplySummary(results []config.HarnessApplyResult) (string, error) {
	if len(results) == 0 {
		return "No harnesses selected.", nil
	}

	successes := make([]string, 0, len(results))
	failures := make([]string, 0, len(results))
	warnings := make([]string, 0, len(results))
	var errs []error
	for _, result := range results {
		label := config.HarnessTargetLabel(result.Target)
		if result.Err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", label, result.Err))
			errs = append(errs, fmt.Errorf("%s: %w", label, result.Err))
			continue
		}
		successes = append(successes, label)
		if strings.TrimSpace(result.Warning) != "" {
			warnings = append(warnings, HarnessTargetWarningStyle.Render("! "+strings.TrimSpace(result.Warning)))
		}
	}

	parts := make([]string, 0, 3)
	if len(successes) > 0 {
		parts = append(parts, "Applied to "+strings.Join(successes, ", ")+".")
	}
	if len(failures) > 0 {
		parts = append(parts, "Failed: "+strings.Join(failures, "; "))
	}
	if len(warnings) > 0 {
		parts = append(parts, strings.Join(warnings, "\n"))
	}
	return strings.Join(parts, " "), errors.Join(errs...)
}

func (m Model) beginRestoreFlow() (tea.Model, tea.Cmd) {
	m.resetHelpState()
	m.resetActionMenuState()
	m.resetDeleteState()
	m.resetHarnessTargetState()
	m.ShowInfo = false
	m.Notice = ""
	m.Err = nil
	m.RestoreConfirm = true
	return m, nil
}

func (m Model) handleRestoreConfirm(keyStr string) (tea.Model, tea.Cmd) {
	switch keyStr {
	case "q", "ctrl+c":
		m.RestoreConfirm = false
		return m, tea.Quit
	case "esc":
		m.RestoreConfirm = false
		return m, nil
	case "enter":
		activeKey := m.activeAccountKey()
		m.RestoreConfirm = false
		m.Loading = true
		m.Notice = ""
		m.Err = nil
		return m, RestoreAllAccountsToOMPCmd(activeKey)
	default:
		return m, nil
	}
}

// RestoreAllAccountsToOMPCmd mirrors canonical accounts into OMP, reloads
// annotations immediately, and carries the selected account key through the
// reload.
func RestoreAllAccountsToOMPCmd(activeKey string) tea.Cmd {
	return func() tea.Msg {
		accounts, err := config.LoadAllTokens()
		if err != nil {
			return RestoreOMPFinishedMsg{ActiveKey: activeKey, Err: fmt.Errorf("load accounts for OMP restore: %w", err)}
		}
		count, path, err := config.RestoreAccountsToOMP(accounts)
		if err != nil {
			return RestoreOMPFinishedMsg{ActiveKey: activeKey, Err: fmt.Errorf("restore accounts to OMP pool: %w", err)}
		}
		reloaded, err := config.LoadAllTokens()
		if err != nil {
			return RestoreOMPFinishedMsg{
				ActiveKey: activeKey,
				Count:     count,
				Path:      path,
				Err:       fmt.Errorf("reload accounts after OMP restore: %w", err),
			}
		}
		return RestoreOMPFinishedMsg{
			ActiveKey: activeKey,
			Accounts:  reloaded,
			Count:     count,
			Path:      path,
			Notice:    fmt.Sprintf("Restored %d account(s) to OMP pool.", count),
		}
	}
}

func (m Model) renderHarnessTargetModal() string {
	infos := config.DetectHarnessTargets()
	availability := make(map[config.HarnessTarget]bool, len(infos))
	for _, info := range infos {
		availability[info.Target] = info.Available
	}

	lines := []string{
		WarningStyle.Render("Apply account"),
		InfoValueStyle.Render("Select targets to apply:"),
	}

	for index, target := range config.SupportedHarnessTargets() {
		available := availability[target]
		selected := m.HarnessTargetSelection[target]
		cursor := " "
		if index == m.HarnessTargetCursor {
			cursor = HarnessTargetCursorStyle.Render(">")
		}
		number := HarnessTargetNumberStyle.Render(fmt.Sprintf("[%d]", index+1))
		mark := HarnessTargetNumberStyle.Render("[ ]")
		if selected {
			mark = HarnessTargetSelectedMarkStyle.Render("[x]")
		}
		labelText := config.HarnessTargetLabel(target)
		if !available {
			labelText += " (not installed)"
		}
		label := harnessTargetLabelStyle(target, selected, available).Render(labelText)
		lines = append(lines, fmt.Sprintf("%s %s %s %s", cursor, number, mark, label))
	}

	lines = append(lines, "")
	lines = append(lines, ActionMenuHintStyle.Render("[↑/↓] Move   [space] Toggle   [a] Select all   [enter] Next   [esc] Cancel"))
	return InfoBoxStyle.Copy().Width(actionMenuModalWidth(lines)).Render(strings.Join(lines, "\n"))
}

func (m Model) renderHarnessApplyConfirmModal() string {
	infos := config.DetectHarnessTargets()
	availability := make(map[config.HarnessTarget]bool, len(infos))
	for _, info := range infos {
		availability[info.Target] = info.Available
	}
	selected := m.selectedHarnessTargets()
	lines := []string{
		WarningStyle.Render("Apply account"),
		InfoValueStyle.Render("Apply this account to:"),
	}
	if len(selected) == 0 {
		lines = append(lines, HarnessTargetWarningStyle.Render("No harnesses selected."))
	} else {
		for _, target := range selected {
			labelText := config.HarnessTargetLabel(target)
			available := availability[target]
			if !available {
				labelText += " (not installed)"
			}
			label := harnessTargetLabelStyle(target, true, available).Render(labelText)
			lines = append(lines, HarnessTargetSelectedMarkStyle.Render("[x]")+" "+label)
		}
		for _, target := range selected {
			switch target {
			case config.HarnessTargetAGY:
				lines = append(lines, HarnessTargetWarningStyle.Render("! "+config.AGYApplyCloseWarning))
				lines = append(lines, HarnessTargetWarningStyle.Render("! Native AGY apply currently requires Linux Secret Service."))
			case config.HarnessTargetOMP:
				lines = append(lines, HarnessTargetWarningStyle.Render("! OMP replaces other google-antigravity rows until pool restore."))
			}
		}
	}
	lines = append(lines, "")
	lines = append(lines, ActionMenuHintStyle.Render("[enter] Confirm   [esc] Cancel"))
	return InfoBoxStyle.Copy().Width(actionMenuModalWidth(lines)).Render(strings.Join(lines, "\n"))
}

func harnessTargetLabelStyle(target config.HarnessTarget, selected, available bool) lipgloss.Style {
	if !available {
		if selected {
			return HarnessTargetUnavailableSelectedStyle
		}
		return HarnessTargetUnavailableStyle
	}
	if selected {
		switch target {
		case config.HarnessTargetAGY:
			return HarnessTargetAGYSelectedStyle
		case config.HarnessTargetOMP:
			return HarnessTargetOMPSelectedStyle
		}
	}
	switch target {
	case config.HarnessTargetAGY:
		return HarnessTargetAGYStyle
	case config.HarnessTargetOMP:
		return HarnessTargetOMPStyle
	default:
		return InfoValueStyle
	}
}

func (m Model) renderRestoreConfirmModal() string {
	lines := []string{
		WarningStyle.Render("Restore all accounts to OMP pool"),
		InfoValueStyle.Render("This replaces the current google-antigravity pool with all canonical accounts."),
		InfoValueStyle.Render("Continue?"),
		InfoValueStyle.Render("[enter] Confirm   [esc] Cancel"),
	}
	return InfoBoxStyle.Copy().Width(actionMenuModalWidth(lines)).Render(strings.Join(lines, "\n"))
}

// harnessBadgeText returns the compact, non-secret account provenance badges.
func harnessBadgeText(account *config.TokenFile) string {
	if account == nil {
		return ""
	}
	badges := make([]string, 0, 2)
	if config.HasActiveHarness(account, config.HarnessTargetAGY) {
		badges = append(badges, "A")
	}
	if config.HasActiveHarness(account, config.HarnessTargetOMP) {
		badges = append(badges, "O")
	}
	if len(badges) == 0 {
		return ""
	}
	return "[" + strings.Join(badges, "•") + "]"
}

func renderHarnessBadgeText(account *config.TokenFile, active bool) string {
	raw := harnessBadgeText(account)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	for _, char := range raw {
		switch char {
		case '[', ']':
			b.WriteString(HarnessBadgeBracketStyle.Render(string(char)))
		case '•':
			b.WriteString(HarnessBadgeSeparatorStyle.Render(string(char)))
		case 'A':
			style := HarnessAGYBadgeMutedStyle
			if active {
				style = HarnessAGYBadgeActiveStyle
			}
			b.WriteString(style.Render("A"))
		case 'O':
			style := HarnessOMPBadgeMutedStyle
			if active {
				style = HarnessOMPBadgeActiveStyle
			}
			b.WriteString(style.Render("O"))
		}
	}
	return b.String()
}

func activeHarnessSummary(account *config.TokenFile) string {
	if account == nil {
		return "none"
	}
	parts := make([]string, 0, 2)
	if config.HasActiveHarness(account, config.HarnessTargetAGY) {
		parts = append(parts, "A (AGY)")
	}
	if config.HasActiveHarness(account, config.HarnessTargetOMP) {
		parts = append(parts, "O (OMP)")
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

func renderActiveHarnessSummary(account *config.TokenFile) string {
	if account == nil || len(account.ActiveHarnesses) == 0 {
		return InfoValueStyle.Render("none")
	}
	parts := make([]string, 0, 2)
	if config.HasActiveHarness(account, config.HarnessTargetAGY) {
		parts = append(parts, HarnessAGYBadgeActiveStyle.Render("A (AGY)"))
	}
	if config.HasActiveHarness(account, config.HarnessTargetOMP) {
		parts = append(parts, HarnessOMPBadgeActiveStyle.Render("O (OMP)"))
	}
	if len(parts) == 0 {
		return InfoValueStyle.Render("none")
	}
	return strings.Join(parts, InfoKeyStyle.Render(", "))
}

func accountName(account *config.TokenFile) string {
	if account != nil && strings.TrimSpace(account.Email) != "" {
		return strings.TrimSpace(account.Email)
	}
	return "Unknown"
}
