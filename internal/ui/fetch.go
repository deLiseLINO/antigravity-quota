package ui

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deLiseLINO/antigravity-quota/internal/api"
	"github.com/deLiseLINO/antigravity-quota/internal/auth"
	"github.com/deLiseLINO/antigravity-quota/internal/config"
)

func StartAddAccountLoginCmd() tea.Cmd {
	return func() tea.Msg {
		status, err := auth.StartLogin()
		if err != nil {
			return ErrMsg{Err: fmt.Errorf("login failed: %w", err)}
		}
		return AddAccountLoginStartedMsg{
			AuthURL:           status.AuthURL,
			BrowserOpenFailed: status.BrowserOpenFailed,
		}
	}
}

func PollAddAccountLoginCmd() tea.Cmd {
	return tea.Tick(300*time.Millisecond, func(_ time.Time) tea.Msg {
		token, done, err := auth.PollLogin()
		if !done {
			return AddAccountLoginPendingMsg{}
		}
		return AddAccountLoginFinishedMsg{Token: token, Err: err}
	})
}

func CancelAddAccountLoginCmd() tea.Cmd {
	return func() tea.Msg {
		_ = auth.CancelLogin()
		return nil
	}
}

func CopyToClipboardCmd(text string) tea.Cmd {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	return func() tea.Msg {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("pbcopy")
		case "windows":
			cmd = exec.Command("cmd", "/c", "clip")
		default:
			if _, err := exec.LookPath("wl-copy"); err == nil {
				cmd = exec.Command("wl-copy")
				break
			}
			if _, err := exec.LookPath("xclip"); err == nil {
				cmd = exec.Command("xclip", "-selection", "clipboard")
				break
			}
			if _, err := exec.LookPath("xsel"); err == nil {
				cmd = exec.Command("xsel", "--clipboard", "--input")
				break
			}
			return AddAccountLoginCopyResultMsg{Err: fmt.Errorf("no clipboard command found")}
		}

		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err != nil {
			return AddAccountLoginCopyResultMsg{Err: fmt.Errorf("failed to copy URL: %w", err)}
		}
		return AddAccountLoginCopyResultMsg{Text: "Copied URL to clipboard."}
	}
}

func OpenAddAccountLoginURLCmd(url string) tea.Cmd {
	url = strings.TrimSpace(url)
	if url == "" {
		return nil
	}

	return func() tea.Msg {
		if err := auth.OpenBrowserURL(url); err != nil {
			return AddAccountLoginCopyResultMsg{Err: fmt.Errorf("failed to open browser: %w", err)}
		}
		return AddAccountLoginCopyResultMsg{Text: "Opened authorization URL in browser."}
	}
}

func FinalizeAddAccountLoginCmd(token *config.TokenFile) tea.Cmd {
	tokenSnapshot := cloneToken(token)
	if tokenSnapshot == nil {
		return nil
	}

	return func() tea.Msg {
		accounts, err := config.LoadAllTokens()
		if err != nil {
			return ErrMsg{Err: fmt.Errorf("failed to reload accounts: %w", err)}
		}

		note := "account added"
		if tokenSnapshot.Email != "" {
			note = "account added: " + tokenSnapshot.Email
		}

		return AccountsMsg{
			ActiveKey: tokenSnapshot.Key,
			Accounts:  accounts,
			Notice:    note,
		}
	}
}

func DeleteAccountCmd(token *config.TokenFile, activeKey string) tea.Cmd {
	tokenSnapshot := cloneToken(token)
	if tokenSnapshot == nil {
		return nil
	}

	activeKeySnapshot := activeKey

	return func() tea.Msg {
		if err := os.Remove(tokenSnapshot.FilePath); err != nil {
			return ErrMsg{Err: fmt.Errorf("failed to delete account: %w", err)}
		}

		accounts, err := config.LoadAllTokens()
		if err != nil {
			return ErrMsg{Err: fmt.Errorf("failed to reload accounts: %w", err)}
		}

		note := "account deleted"
		if tokenSnapshot.Email != "" {
			note = "account deleted: " + tokenSnapshot.Email
		}

		return AccountsMsg{
			ActiveKey: activeKeySnapshot,
			Accounts:  accounts,
			Notice:    note,
		}
	}
}

func FetchDataCmd(token *config.TokenFile) tea.Cmd {
	tokenSnapshot := cloneToken(token)
	if tokenSnapshot == nil {
		return nil
	}

	accountKey := tokenSnapshot.Key

	return func() tea.Msg {
		workingToken := *tokenSnapshot
		reloadAccounts := false

		if auth.IsExpired(workingToken.Expired) {
			if err := auth.RefreshToken(&workingToken); err != nil {
				return ErrMsg{AccountKey: accountKey, Err: fmt.Errorf("token refresh failed: %w", err)}
			}
			if err := config.RefreshActiveHarnesses(&workingToken); err != nil {
				return ErrMsg{AccountKey: accountKey, Err: fmt.Errorf("harness sync after token refresh failed: %w", err)}
			}
			reloadAccounts = true
		}

		summary, err := api.CallQuotaSummary(workingToken.AccessToken)
		if err != nil && api.IsUnauthorized(err) && workingToken.RefreshToken != "" {
			if refreshErr := auth.RefreshToken(&workingToken); refreshErr != nil {
				return ErrMsg{AccountKey: accountKey, Err: fmt.Errorf("token refresh failed: %w", refreshErr)}
			}
			if syncErr := config.RefreshActiveHarnesses(&workingToken); syncErr != nil {
				return ErrMsg{AccountKey: accountKey, Err: fmt.Errorf("harness sync after token refresh failed: %w", syncErr)}
			}
			reloadAccounts = true
			summary, err = api.CallQuotaSummary(workingToken.AccessToken)
		}
		if err != nil {
			return ErrMsg{AccountKey: accountKey, Err: err}
		}

		models, err := api.CallAPI(workingToken.AccessToken)
		if err != nil && api.IsUnauthorized(err) && workingToken.RefreshToken != "" {
			if refreshErr := auth.RefreshToken(&workingToken); refreshErr != nil {
				return ErrMsg{AccountKey: accountKey, Err: fmt.Errorf("token refresh failed: %w", refreshErr)}
			}
			if syncErr := config.RefreshActiveHarnesses(&workingToken); syncErr != nil {
				return ErrMsg{AccountKey: accountKey, Err: fmt.Errorf("harness sync after token refresh failed: %w", syncErr)}
			}
			reloadAccounts = true
			models, err = api.CallAPI(workingToken.AccessToken)
		}
		if err != nil {
			return ErrMsg{AccountKey: accountKey, Err: err}
		}

		if strings.TrimSpace(workingToken.Email) == "" {
			if fetchErr := auth.FetchUserEmail(&workingToken); fetchErr == nil && strings.TrimSpace(workingToken.Email) != "" {
				if saveErr := config.SaveToken(&workingToken); saveErr == nil {
					reloadAccounts = true
				}
			}
		}

		return DataMsg{
			AccountKey:      accountKey,
			Data:            api.AccountQuota{Summary: summary, Models: models},
			Token:           &workingToken,
			ReloadAccounts:  reloadAccounts,
			ReloadActiveKey: accountKey,
		}
	}
}

func ReloadAccountsCmd(activeKey string) tea.Cmd {
	return func() tea.Msg {
		accounts, err := config.LoadAllTokens()
		if err != nil {
			return ErrMsg{Err: fmt.Errorf("failed to reload accounts: %w", err)}
		}
		return AccountsMsg{
			ActiveKey: activeKey,
			Accounts:  accounts,
		}
	}
}

func scheduleNoticeClearCmd(seq int) tea.Cmd {
	return tea.Tick(1500*time.Millisecond, func(_ time.Time) tea.Msg {
		return NoticeTimeoutMsg{Seq: seq}
	})
}

func animationTickCmd() tea.Cmd {
	return tea.Tick(animationFrameInterval, func(now time.Time) tea.Msg {
		return AnimationFrameMsg{Now: now}
	})
}

func SaveUIStateCmd(compact bool) tea.Cmd {
	return SaveUIStateSnapshotCmd(config.UIState{CompactMode: compact})
}

func SaveUIStateSnapshotCmd(state config.UIState) tea.Cmd {
	return func() tea.Msg {
		_ = config.SaveUIState(state)
		return nil
	}
}

func SaveSettingsCmd(settings config.Settings) tea.Cmd {
	return func() tea.Msg {
		_ = config.SaveSettings(settings)
		return nil
	}
}

func DismissUpdateVersionCmd(version string) tea.Cmd {
	return func() tea.Msg {
		_ = config.SetDismissedUpdateVersion(version)
		return nil
	}
}

func cloneToken(token *config.TokenFile) *config.TokenFile {
	if token == nil {
		return nil
	}

	cloned := *token
	return &cloned
}

func (m Model) findAccountByKey(accountKey string) *config.TokenFile {
	if accountKey == "" {
		return nil
	}
	for _, account := range m.Accounts {
		if account == nil {
			continue
		}
		if account.Key == accountKey {
			return account
		}
	}
	return nil
}

func (m *Model) applyAccountSnapshot(accountKey string, snapshot *config.TokenFile) {
	if snapshot == nil || accountKey == "" {
		return
	}

	for _, account := range m.Accounts {
		if account == nil || account.Key != accountKey {
			continue
		}

		account.AccessToken = snapshot.AccessToken
		account.RefreshToken = snapshot.RefreshToken
		account.Expired = snapshot.Expired
		account.ExpiresIn = snapshot.ExpiresIn
		if snapshot.Email != "" {
			account.Email = snapshot.Email
		}
		if snapshot.FilePath != "" {
			account.FilePath = snapshot.FilePath
		}

		return
	}
}

func (m *Model) fetchNextCmd() tea.Cmd {
	if m.UsageData == nil {
		m.UsageData = make(map[string]api.AccountQuota)
	}
	if m.LoadingMap == nil {
		m.LoadingMap = make(map[string]bool)
	}
	if m.ErrorsMap == nil {
		m.ErrorsMap = make(map[string]error)
	}

	const maxConcurrentLoads = 3
	currentlyLoading := 0
	for _, isLoading := range m.LoadingMap {
		if isLoading {
			currentlyLoading++
		}
	}
	if currentlyLoading >= maxConcurrentLoads {
		return nil
	}
	availableSlots := maxConcurrentLoads - currentlyLoading

	checkAccount := func(acc *config.TokenFile) tea.Cmd {
		if acc == nil || acc.Key == "" {
			return nil
		}
		if m.LoadingMap[acc.Key] {
			return nil
		}
		_, hasData := m.UsageData[acc.Key]
		_, hasErr := m.ErrorsMap[acc.Key]

		scheduled := m.refreshScheduled[acc.Key]
		if scheduled {
			delete(m.refreshScheduled, acc.Key)
			m.LoadingMap[acc.Key] = true
			m.silentRefresh[acc.Key] = true
			return FetchDataCmd(acc)
		}
		if !hasData && !hasErr {
			m.LoadingMap[acc.Key] = true
			return FetchDataCmd(acc)
		}
		return nil
	}

	cmds := make([]tea.Cmd, 0, availableSlots)
	orderedAccounts := m.Accounts
	if m.CompactMode {
		orderedAccounts = make([]*config.TokenFile, 0, len(m.Accounts))
		for _, idx := range m.compactVisualOrderIndices() {
			if idx < 0 || idx >= len(m.Accounts) {
				continue
			}
			orderedAccounts = append(orderedAccounts, m.Accounts[idx])
		}
	}

	for _, acc := range orderedAccounts {
		if cmd := checkAccount(acc); cmd != nil {
			cmds = append(cmds, cmd)
			availableSlots--
			if availableSlots == 0 {
				return tea.Batch(cmds...)
			}
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}
