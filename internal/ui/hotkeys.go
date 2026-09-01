package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deLiseLINO/antigravity-quota/internal/api"
)

func normalizeKey(key string) string {
	ruToEn := map[rune]rune{
		'й': 'q', 'ц': 'w', 'у': 'e', 'к': 'r', 'е': 't', 'н': 'y', 'г': 'u', 'ш': 'i', 'щ': 'o', 'з': 'p', 'х': '[', 'ъ': ']',
		'ф': 'a', 'ы': 's', 'в': 'd', 'а': 'f', 'п': 'g', 'р': 'h', 'о': 'j', 'л': 'k', 'д': 'l', 'ж': ';', 'э': '\'',
		'я': 'z', 'ч': 'x', 'с': 'c', 'м': 'v', 'и': 'b', 'т': 'n', 'ь': 'm', 'б': ',', 'ю': '.',
		'Й': 'Q', 'Ц': 'W', 'У': 'E', 'К': 'R', 'Е': 'T', 'Н': 'Y', 'Г': 'U', 'Ш': 'I', 'Щ': 'O', 'З': 'P', 'Х': '{', 'Ъ': '}',
		'Ф': 'A', 'Ы': 'S', 'В': 'D', 'А': 'F', 'П': 'G', 'Р': 'H', 'О': 'J', 'Л': 'K', 'Д': 'L', 'Ж': ':', 'Э': '"',
		'Я': 'Z', 'Ч': 'X', 'С': 'C', 'М': 'V', 'И': 'B', 'Т': 'N', 'Ь': 'M', 'Б': '<', 'Ю': '>',
	}

	if len(key) > 0 {
		runes := []rune(key)
		if len(runes) == 1 {
			if en, ok := ruToEn[runes[0]]; ok {
				return string(en)
			}
		}
	}
	return key
}

func normalizeHelpKey(rawKey, normalizedKey string) string {
	switch rawKey {
	case "?", "/", ".", ",":
		return "help"
	}
	switch normalizedKey {
	case "?", "/", ".", ",":
		return "help"
	}
	return normalizedKey
}

func (m Model) handleHelpOverlay(keyStr string) (tea.Model, tea.Cmd) {
	switch keyStr {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc", "help":
		m.resetHelpState()
		return m, nil
	}
	return m, nil
}

func (m Model) handleAddAccountLogin(keyStr string) (tea.Model, tea.Cmd) {
	switch keyStr {
	case "q", "ctrl+c":
		m.AddAccountLoginVisible = false
		m.AddAccountLoginURL = ""
		m.AddAccountBrowserFailed = false
		m.AddAccountLoginStatus = ""
		return m, tea.Batch(CancelAddAccountLoginCmd(), tea.Quit)
	case "esc":
		m.AddAccountLoginVisible = false
		m.AddAccountLoginURL = ""
		m.AddAccountBrowserFailed = false
		m.AddAccountLoginStatus = ""
		return m, CancelAddAccountLoginCmd()
	case "c":
		if strings.TrimSpace(m.AddAccountLoginURL) == "" {
			return m, nil
		}
		return m, CopyToClipboardCmd(m.AddAccountLoginURL)
	}
	return m, nil
}

func (m Model) handleActionMenu(keyStr string) (tea.Model, tea.Cmd) {
	items := m.actionMenuItems()
	if len(items) == 0 {
		m.resetActionMenuState()
		return m, nil
	}

	switch keyStr {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.resetActionMenuState()
		return m, nil
	case "up", "k":
		m.ActionMenuCursor = (m.ActionMenuCursor - 1 + len(items)) % len(items)
		return m, nil
	case "down", "j":
		m.ActionMenuCursor = (m.ActionMenuCursor + 1) % len(items)
		return m, nil
	case "enter":
		return m.confirmActionMenu()
	}

	for index, item := range items {
		if keyStr == item.Shortcut {
			m.ActionMenuCursor = index
			return m.confirmActionMenu()
		}
	}

	if len(keyStr) == 1 && keyStr[0] >= '1' && keyStr[0] <= '9' {
		index := int(keyStr[0] - '1')
		if index >= 0 && index < len(items) {
			m.ActionMenuCursor = index
			return m.confirmActionMenu()
		}
	}

	return m, nil
}

func (m Model) handleDeleteConfirm(keyStr string) (tea.Model, tea.Cmd) {
	switch keyStr {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.resetDeleteState()
		return m, nil
	case "enter":
		account := m.activeAccount()
		if account == nil {
			m.resetDeleteState()
			return m, nil
		}

		m.Loading = true
		m.Err = nil
		m.Notice = ""
		m.ShowInfo = false
		m.resetDeleteState()
		m.Data = api.AllModelsData{}
		m.Summary = api.QuotaSummaryData{}
		return m, DeleteAccountCmd(account, account.Key)
	}

	return m, nil
}
