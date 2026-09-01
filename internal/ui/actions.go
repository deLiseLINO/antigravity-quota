package ui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/deLiseLINO/antigravity-quota/internal/api"
	"github.com/deLiseLINO/antigravity-quota/internal/update"
)

func (m Model) confirmActionMenu() (tea.Model, tea.Cmd) {
	items := m.actionMenuItems()
	if len(items) == 0 {
		m.resetActionMenuState()
		return m, nil
	}
	if m.ActionMenuCursor < 0 || m.ActionMenuCursor >= len(items) {
		m.ActionMenuCursor = 0
	}

	selected := items[m.ActionMenuCursor]
	m.resetActionMenuState()

	switch selected.ID {
	case actionMenuRefresh:
		return m.beginRefreshActive()
	case actionMenuRefreshAll:
		return m.beginRefreshAll()
	case actionMenuInfo:
		m.ShowInfo = true
		m.Notice = ""
		m.Err = nil
		return m, nil
	case actionMenuAdd:
		return m.beginAddAccount()
	case actionMenuView:
		return m.toggleViewMode()
	case actionMenuDelete:
		return m.beginDeleteFlow()
	case actionMenuApplyHarness:
		return m.beginApplyToHarnesses()
	case actionMenuRestoreOMP:
		return m.beginRestoreFlow()
	case actionMenuUpdate:
		if !m.openUpdatePrompt() {
			return m, nil
		}
		return m, nil
	default:
		return m, nil
	}
}

func (m *Model) openHelpOverlay() {
	m.resetActionMenuState()
	m.resetDeleteState()
	m.ShowInfo = false
	m.Notice = ""
	m.Err = nil
	m.HelpVisible = true
}

func (m *Model) resetHelpState() {
	m.HelpVisible = false
}

func (m *Model) openActionMenu() {
	m.resetHelpState()
	m.resetDeleteState()
	m.ShowInfo = false
	m.Notice = ""
	m.Err = nil
	m.ActionMenuVisible = true
	m.ActionMenuCursor = 0
}

func (m *Model) resetActionMenuState() {
	m.ActionMenuVisible = false
	m.ActionMenuCursor = 0
}

func (m *Model) openUpdatePrompt() bool {
	if m.UpdatePromptVersion == "" || !update.SupportsAutoUpdate(m.UpdatePromptMethod) {
		return false
	}
	m.UpdatePromptVisible = true
	m.UpdatePromptCursor = 0
	m.resetHelpState()
	m.resetActionMenuState()
	m.ShowInfo = false
	m.Notice = ""
	m.Err = nil
	m.resetDeleteState()
	return true
}

func (m Model) beginDeleteFlow() (tea.Model, tea.Cmd) {
	if len(m.Accounts) == 0 {
		return m, nil
	}
	account := m.activeAccount()
	if account == nil {
		return m, nil
	}

	m.resetActionMenuState()
	m.resetHelpState()
	m.resetDeleteState()
	m.DeleteConfirm = true
	m.ShowInfo = false
	m.Err = nil
	m.Notice = ""
	return m, nil
}

func (m Model) beginRefreshActive() (tea.Model, tea.Cmd) {
	if m.activeAccount() == nil {
		return m, nil
	}
	m.Loading = true
	m.Err = nil
	m.resetHelpState()
	m.resetActionMenuState()
	m.resetDeleteState()
	m.Notice = ""

	if m.LoadingMap == nil {
		m.LoadingMap = make(map[string]bool)
	}
	delete(m.UsageData, m.activeAccountKey())
	delete(m.ErrorsMap, m.activeAccountKey())
	delete(m.compactBarAnimations, m.activeAccountKey())
	m.clearTabWindowAnimations()
	m.resetAutoRefreshTimer(m.activeAccountKey())
	return m, m.fetchNextCmd()
}

func (m Model) beginRefreshAll() (tea.Model, tea.Cmd) {
	m.Loading = true
	m.Err = nil
	m.resetHelpState()
	m.resetActionMenuState()
	m.resetDeleteState()
	m.Notice = ""

	m.UsageData = make(map[string]api.AccountQuota)
	m.ErrorsMap = make(map[string]error)
	m.LoadingMap = make(map[string]bool)
	m.compactBarAnimations = make(map[string]compactBarAnimation)
	m.tabWindowAnimations = make(map[string]tabWindowAnimation)
	m.animationTicking = false
	m.resetAutoRefreshTimers()

	return m, m.fetchNextCmd()
}

func (m Model) toggleViewMode() (tea.Model, tea.Cmd) {
	m.CompactMode = !m.CompactMode
	if m.CompactMode {
		m.clearTabWindowAnimations()
	} else {
		m.clearCompactBarAnimations()
	}
	m.resetHelpState()
	m.resetActionMenuState()
	m.resetDeleteState()
	m.Notice = ""
	return m, tea.Batch(m.fetchNextCmd(), m.ensureAnimationTickCmd(), SaveUIStateSnapshotCmd(m.uiStateSnapshot()))
}

func (m Model) beginAddAccount() (tea.Model, tea.Cmd) {
	if m.AddAccountLoginVisible {
		return m, nil
	}
	m.Loading = false
	m.Err = nil
	m.resetHelpState()
	m.resetActionMenuState()
	m.resetDeleteState()
	m.ShowInfo = false
	m.Notice = ""
	return m, StartAddAccountLoginCmd()
}

func (m *Model) resetDeleteState() {
	m.DeleteConfirm = false
}
