package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const (
	messageModalMinWidth = 64
	messageModalMaxWidth = 104
	messageModalInset    = 6
)

func (m Model) currentOverlayModal() string {
	if m.UpdatePromptVisible {
		return m.renderUpdatePromptModal()
	}

	if m.SettingsVisible {
		return m.renderSettingsModal()
	}

	if m.HelpVisible {
		return m.renderHelpModal()
	}

	if m.AddAccountLoginVisible {
		return m.renderAddAccountLoginModal()
	}
	if m.HarnessTargetSelectVisible {
		return m.renderHarnessTargetModal()
	}
	if m.HarnessApplyConfirm {
		return m.renderHarnessApplyConfirmModal()
	}

	if m.RestoreConfirm {
		return m.renderRestoreConfirmModal()
	}

	if m.ActionMenuVisible {
		return m.renderActionMenuModal()
	}

	if m.ShowInfo {
		return m.renderInfoModal()
	}

	if m.DeleteConfirm {
		return m.renderDeleteConfirmModal()
	}

	if m.Err != nil {
		return m.renderErrorModal()
	}

	if m.Notice != "" {
		return renderMessageModal("Notice", m.Notice, NoticeStyle, m.Width)
	}

	if m.activeAccount() == nil {
		return renderMessageModal("No accounts", "No accounts loaded.\nPress n to add account.", WarningStyle, m.Width)
	}

	return ""
}

func (m Model) renderErrorModal() string {
	message := strings.TrimSpace(m.Err.Error())
	if message == "" {
		message = "Unknown error"
	}
	hint := "[enter/esc] Close"
	width := messageModalWidth("Error", message+"\n"+hint, m.Width)
	bodyWidth := width - 2
	if bodyWidth < 1 {
		bodyWidth = 1
	}
	wrappedMessage := lipgloss.NewStyle().Width(bodyWidth).Render(message)
	content := strings.Join([]string{
		ErrorStyle.Render("Error"),
		InfoValueStyle.Render(wrappedMessage),
		ActionMenuHintStyle.Render(hint),
	}, "\n\n")
	return InfoBoxStyle.Copy().Width(width).Render(content)
}

func (m Model) renderDeleteConfirmModal() string {
	account := m.activeAccount()
	label := "this account"
	if account != nil {
		if strings.TrimSpace(account.Email) != "" {
			label = account.Email
		} else if strings.TrimSpace(account.FilePath) != "" {
			label = account.FilePath
		}
	}

	lines := []string{
		WarningStyle.Render("Delete account"),
		InfoValueStyle.Render(fmt.Sprintf("Delete %s?", label)),
		InfoValueStyle.Render("[enter] Confirm   [esc] Cancel"),
	}

	content := strings.Join(lines, "\n")
	return InfoBoxStyle.Copy().Width(68).Render(content)
}

func (m Model) renderInfoModal() string {
	account := m.activeAccount()

	email := "n/a"
	tokenFile := "n/a"
	if account != nil {
		if account.Email != "" {
			email = account.Email
		}
		if account.FilePath != "" {
			tokenFile = account.FilePath
		}
	}

	models := "n/a"
	groups := "n/a"
	if len(m.Data.All) > 0 {
		models = fmt.Sprintf("%d", len(m.Data.All))
	}
	if len(m.Summary.Groups) > 0 {
		groups = fmt.Sprintf("%d", len(m.Summary.Groups))
	}

	lines := []string{
		InfoTitleStyle.Render("Additional info"),
		fmt.Sprintf("%s %s", InfoKeyStyle.Render("email:"), InfoValueStyle.Render(email)),
		fmt.Sprintf("%s %s", InfoKeyStyle.Render("token_file:"), InfoValueStyle.Render(tokenFile)),
		fmt.Sprintf("%s %s", InfoKeyStyle.Render("active_harnesses:"), renderActiveHarnessSummary(account)),
		fmt.Sprintf("%s %s", InfoKeyStyle.Render("models:"), InfoValueStyle.Render(models)),
		fmt.Sprintf("%s %s", InfoKeyStyle.Render("quota_groups:"), InfoValueStyle.Render(groups)),
	}

	content := strings.Join(lines, "\n")
	return InfoBoxStyle.Copy().Width(60).Render(content)
}

func (m Model) renderHelpModal() string {
	primaryMove := "←/→"
	if m.CompactMode {
		primaryMove = "↑/↓"
	}

	lines := []string{
		InfoTitleStyle.Render("Keyboard help"),
		"",
		HelpSectionStyle.Render("Account Actions"),
		renderHelpLine("Enter", "Open account menu"),
		renderHelpLine("r", "Refresh active account"),
		renderHelpLine("R", "Refresh all accounts"),
		renderHelpLine("n", "Add account"),
		renderHelpLine("x", "Delete account"),
		renderHelpLine("i", "Account info"),
		renderHelpLine("o", "Apply account to harnesses"),
		"",
		HelpSectionStyle.Render("Other"),
		renderHelpLine(primaryMove, "Move between accounts"),
		renderHelpLine("v / c", "Toggle view mode"),
		renderHelpLine("tab / m", "Toggle Groups / All"),
		renderHelpLine("p", "Restore all accounts to OMP pool"),
		renderHelpLine("u", "Check for updates"),
		renderHelpLine("s", "Settings"),
		renderHelpLine("?", "Open or close this help"),
		renderHelpLine("q", "Quit"),
		"",
	}
	return InfoBoxStyle.Copy().Width(56).Render(strings.Join(lines, "\n"))
}

func (m Model) renderAddAccountLoginModal() string {
	layout := m.addAccountLoginModalLayout()
	return InfoBoxStyle.Copy().Width(layout.Width).Render(strings.Join(layout.Lines, "\n"))
}

type addAccountLoginModalLayout struct {
	Lines        []string
	Width        int
	URLStartLine int
	URLEndLine   int
}

func (m Model) addAccountLoginModalLayout() addAccountLoginModalLayout {
	lines := []string{
		InfoTitleStyle.Render("Connect Google account"),
		"",
		InfoValueStyle.Render("Complete authorization in your browser. This window will close automatically after login."),
		"",
		InfoValueStyle.Render("If your browser did not open, open this URL manually:"),
	}

	bodyWidth := 78
	if m.Width > 0 && m.Width < 96 {
		bodyWidth = m.Width - 18
	}
	if bodyWidth < 24 {
		bodyWidth = 24
	}
	renderedURL := lipgloss.NewStyle().
		Width(bodyWidth).
		Foreground(lipgloss.Color("39")).
		Render(displayAuthURL(m.AddAccountLoginURL))
	urlStartLine := len(lines)
	lines = append(lines, renderedURL)
	urlEndLine := urlStartLine + lipgloss.Height(renderedURL) - 1
	lines = append(lines, "")
	if m.AddAccountBrowserFailed {
		lines = append(lines, NoticeStyle.Render("Browser did not open automatically."))
		lines = append(lines, "")
	}
	lines = append(lines, InfoValueStyle.Render("Waiting for authorization..."))
	if strings.TrimSpace(m.AddAccountLoginStatus) != "" {
		lines = append(lines, NoticeStyle.Render(m.AddAccountLoginStatus))
	}
	lines = append(lines, "")
	lines = append(lines, ActionMenuHintStyle.Render("[c] Copy   [esc] Cancel"))

	width := 84
	for _, line := range lines {
		if w := lipgloss.Width(line) + 2; w > width {
			width = w
		}
	}
	if width > 96 {
		width = 96
	}
	return addAccountLoginModalLayout{
		Lines:        lines,
		Width:        width,
		URLStartLine: urlStartLine,
		URLEndLine:   urlEndLine,
	}
}

func (m Model) addAccountLoginURLContainsPoint(x, y int) bool {
	if !m.AddAccountLoginVisible || strings.TrimSpace(m.AddAccountLoginURL) == "" || m.Width <= 0 || m.Height <= 0 {
		return false
	}

	layout := m.addAccountLoginModalLayout()
	modalHeight := lipgloss.Height(InfoBoxStyle.Copy().Width(layout.Width).Render(strings.Join(layout.Lines, "\n")))
	footerHeight := lipgloss.Height(HelpStyle.Render("\n" + m.renderFooter()))
	bodyHeight := m.Height - footerHeight
	if bodyHeight < modalHeight+2 {
		bodyHeight = modalHeight + 2
	}
	startX := (m.Width - layout.Width) / 2
	if startX < 0 {
		startX = 0
	}
	startY := (bodyHeight - modalHeight) / 2
	if startY < 0 {
		startY = 0
	}

	// InfoBoxStyle uses a border plus left padding of one cell, so URL text starts at +2.
	urlTextX := startX + 2
	urlTextY := startY + 1 + layout.URLStartLine
	urlTextWidth := layout.Width - 2
	urlTextHeight := layout.URLEndLine - layout.URLStartLine + 1

	return x >= urlTextX && x < urlTextX+urlTextWidth && y >= urlTextY && y < urlTextY+urlTextHeight
}

func renderHelpLine(key, description string) string {
	return fmt.Sprintf("%s %s", HelpKeyStyle.Render(fmt.Sprintf("%-10s", key)), InfoValueStyle.Render(description))
}

func (m Model) renderActionMenuModal() string {
	sections := m.actionMenuSections()
	lines := []string{
		ActionMenuTitleStyle.Render("Account actions"),
	}

	if account := m.activeAccount(); account != nil {
		label := account.Email
		if strings.TrimSpace(label) == "" {
			label = "Unknown"
		}
		lines = append(lines, InfoValueStyle.Render(truncateLabel(label, 44)))
	}
	lines = append(lines, "")

	labelWidth := actionMenuLabelWidth(sections)
	index := 0
	for sectionIx, section := range sections {
		if strings.TrimSpace(section.Title) != "" {
			lines = append(lines, HelpSectionStyle.Render(section.Title))
		}
		for _, item := range section.Items {
			cursor := " "
			style := ActionMenuItemStyle
			if index == m.ActionMenuCursor {
				cursor = ">"
				style = ActionMenuSelectedStyle
			}
			line := fmt.Sprintf("%s %d. %-*s %s", cursor, index+1, labelWidth, item.Label, item.Shortcut)
			lines = append(lines, style.Render(line))
			index++
		}
		if sectionIx < len(sections)-1 {
			lines = append(lines, "")
		}
	}

	lines = append(lines, "")
	lines = append(lines, ActionMenuHintStyle.Render("[↑/↓] Move   [enter] Select   [esc] Close"))

	return InfoBoxStyle.Copy().Width(actionMenuModalWidth(lines)).Render(strings.Join(lines, "\n"))
}

func displayAuthURL(value string) string {
	replacer := strings.NewReplacer(
		"://", ":\u200b//",
		"/", "/\u200b",
		"?", "?\u200b",
		"&", "&\u200b",
		"=", "=\u200b",
	)
	return replacer.Replace(strings.TrimSpace(value))
}
