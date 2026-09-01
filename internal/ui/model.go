package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/deLiseLINO/antigravity-quota/internal/api"
	"github.com/deLiseLINO/antigravity-quota/internal/config"
	"github.com/deLiseLINO/antigravity-quota/internal/update"
)

type Model struct {
	defaultProgress            progress.Model
	shortProgress              progress.Model
	Data                       api.AllModelsData
	Summary                    api.QuotaSummaryData
	Loading                    bool
	Mode                       ViewMode
	DeleteConfirm              bool
	RestoreConfirm             bool
	HarnessTargetSelectVisible bool
	HarnessApplyConfirm        bool
	HarnessTargetCursor        int
	HarnessTargetSelection     map[config.HarnessTarget]bool
	HelpVisible                bool
	ActionMenuVisible          bool
	ActionMenuCursor           int
	SettingsVisible            bool
	Settings                   config.Settings
	settingsCursor             int
	settingsDraft              int
	settingsDraftActive        bool
	AddAccountLoginVisible     bool
	AddAccountLoginURL         string
	AddAccountBrowserFailed    bool
	AddAccountLoginStatus      string
	ShowInfo                   bool
	Notice                     string
	noticeSeq                  int
	Err                        error
	Width                      int
	Height                     int
	CompactMode                bool
	UsageData                  map[string]api.AccountQuota
	LoadingMap                 map[string]bool
	ErrorsMap                  map[string]error
	ExhaustedSticky            map[string]bool
	lastRefresh                map[string]time.Time
	refreshScheduled           map[string]bool
	silentRefresh              map[string]bool
	Accounts                   []*config.TokenFile
	ActiveAccountIx            int
	LastApplyTargets           []config.HarnessTarget
	compactBarAnimations       map[string]compactBarAnimation
	tabWindowAnimations        map[string]tabWindowAnimation
	animationTicking           bool
	UpdatePromptVisible        bool
	UpdatePromptVersion        string
	UpdatePromptMethod         update.Method
	UpdatePromptCursor         int
	UpdateAvailableHint        string
	pendingUpdateMethod        update.Method
	hasPendingUpdateMethod     bool
}

type StartupUpdatePrompt struct {
	Version string
	Method  update.Method
}

func InitialModel(accounts []*config.TokenFile, initialCompactMode bool) Model {
	return InitialModelWithStartupUpdate(
		accounts,
		config.UIState{CompactMode: initialCompactMode},
		nil,
	)
}

func InitialModelWithUIState(accounts []*config.TokenFile, uiState config.UIState) Model {
	return InitialModelWithStartupUpdate(accounts, uiState, nil)
}

func InitialModelWithStartupUpdate(
	accounts []*config.TokenFile,
	uiState config.UIState,
	startupUpdate *StartupUpdatePrompt,
) Model {
	return InitialModelWithSettingsAndStartupUpdate(
		accounts,
		uiState,
		config.DefaultSettings(),
		startupUpdate,
	)
}

func InitialModelWithSettingsAndStartupUpdate(
	accounts []*config.TokenFile,
	uiState config.UIState,
	settings config.Settings,
	startupUpdate *StartupUpdatePrompt,
) Model {
	defaultProgress := progress.New(
		progress.WithDefaultGradient(),
		progress.WithoutPercentage(),
	)
	shortProgress := progress.New(
		progress.WithGradient("#4285F4", "#34A853"),
		progress.WithoutPercentage(),
	)

	m := Model{
		defaultProgress:      defaultProgress,
		shortProgress:        shortProgress,
		Loading:              len(accounts) > 0,
		Mode:                 ModeGroups,
		ActiveAccountIx:      0,
		CompactMode:          uiState.CompactMode,
		UsageData:            make(map[string]api.AccountQuota),
		LoadingMap:           make(map[string]bool),
		ErrorsMap:            make(map[string]error),
		ExhaustedSticky:      make(map[string]bool),
		lastRefresh:          make(map[string]time.Time),
		refreshScheduled:     make(map[string]bool),
		silentRefresh:        make(map[string]bool),
		compactBarAnimations: make(map[string]compactBarAnimation),
		tabWindowAnimations:  make(map[string]tabWindowAnimation),
		UpdatePromptCursor:   0,
		Settings:             settings,
	}
	m.Accounts = accounts
	m.LastApplyTargets = config.NormalizeHarnessTargets(uiState.LastApplyTargets)
	if startupUpdate != nil {
		version := strings.TrimSpace(startupUpdate.Version)
		if version != "" && update.SupportsAutoUpdate(startupUpdate.Method) {
			m.UpdatePromptVersion = version
			m.UpdatePromptMethod = startupUpdate.Method
			m.UpdatePromptVisible = true
		}
	}

	for _, key := range uiState.ExhaustedAccountKeys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		m.ExhaustedSticky[key] = true
	}
	m.pruneExhaustedSticky()
	m.normalizeActiveAccountForView(uiState.ActiveAccountKey)

	if account := m.activeAccount(); account != nil {
		m.LoadingMap[account.Key] = true
	}

	return m
}

func (m Model) Init() tea.Cmd {
	titleCmd := tea.SetWindowTitle("🚀 Antigravity Quota")
	cmds := []tea.Cmd{titleCmd, autoRefreshTickCmd()}
	if account := m.activeAccount(); account != nil {
		cmds = append(cmds, FetchDataCmd(account), m.fetchNextCmd())
	}
	return tea.Batch(cmds...)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.MouseMsg:
		if m.AddAccountLoginVisible && msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			if m.addAccountLoginURLContainsPoint(msg.X, msg.Y) {
				return m, OpenAddAccountLoginURLCmd(m.AddAccountLoginURL)
			}
		}

	case tea.KeyMsg:
		rawKey := msg.String()
		keyStr := normalizeHelpKey(rawKey, normalizeKey(rawKey))

		if m.UpdatePromptVisible {
			return m.handleUpdatePrompt(msg, keyStr)
		}
		if m.SettingsVisible {
			return m.handleSettingsOverlay(keyStr)
		}
		if m.HelpVisible {
			return m.handleHelpOverlay(keyStr)
		}
		if m.AddAccountLoginVisible {
			return m.handleAddAccountLogin(keyStr)
		}
		if m.HarnessTargetSelectVisible {
			return m.handleHarnessTargetSelection(keyStr)
		}
		if m.HarnessApplyConfirm {
			return m.handleHarnessApplyConfirm(keyStr)
		}
		if m.RestoreConfirm {
			return m.handleRestoreConfirm(keyStr)
		}
		if m.ActionMenuVisible {
			return m.handleActionMenu(keyStr)
		}
		if m.DeleteConfirm {
			return m.handleDeleteConfirm(keyStr)
		}

		switch keyStr {
		case "u":
			if !m.openUpdatePrompt() {
				return m, nil
			}
			return m, nil

		case "help":
			m.openHelpOverlay()
			return m, nil

		case "s":
			m.openSettingsOverlay()
			return m, nil

		case "o":
			return m.beginApplyToHarnesses()

		case "p":
			return m.beginRestoreFlow()

		case "enter":
			if m.Err != nil {
				m.Err = nil
				return m, nil
			}
			if m.activeAccount() == nil {
				return m, nil
			}
			m.openActionMenu()
			return m, nil

		case "x", "delete":
			return m.beginDeleteFlow()

		case "esc":
			if m.ShowInfo {
				m.ShowInfo = false
				return m, nil
			}
			if m.Err != nil {
				m.Err = nil
				return m, nil
			}
			if m.Notice != "" {
				m.Notice = ""
				return m, nil
			}
			return m, tea.Quit

		case "q", "ctrl+c":
			return m, tea.Quit

		case "r":
			return m.beginRefreshActive()

		case "R":
			return m.beginRefreshAll()

		case "i":
			m.resetHelpState()
			m.resetActionMenuState()
			m.ShowInfo = !m.ShowInfo
			m.resetDeleteState()
			m.Notice = ""
			return m, nil

		case "v", "c":
			return m.toggleViewMode()

		case "tab", "m":
			if m.CompactMode {
				return m, nil
			}
			if m.Mode == ModeGroups {
				m.Mode = ModeAll
			} else {
				m.Mode = ModeGroups
			}
			return m, nil

		case "n":
			return m.beginAddAccount()

		case "right", "l", "down", "j":
			if len(m.Accounts) > 1 {
				if m.CompactMode {
					m.moveActiveAccountCompact(1)
				} else {
					m.ActiveAccountIx = (m.ActiveAccountIx + 1) % len(m.Accounts)
				}
				m.syncActiveAccount()
				return m, tea.Batch(m.fetchNextCmd(), m.ensureAnimationTickCmd(), SaveUIStateSnapshotCmd(m.uiStateSnapshot()))
			}

		case "left", "h", "up", "k":
			if len(m.Accounts) > 1 {
				if m.CompactMode {
					m.moveActiveAccountCompact(-1)
				} else {
					m.ActiveAccountIx = (m.ActiveAccountIx - 1 + len(m.Accounts)) % len(m.Accounts)
				}
				m.syncActiveAccount()
				return m, tea.Batch(m.fetchNextCmd(), m.ensureAnimationTickCmd(), SaveUIStateSnapshotCmd(m.uiStateSnapshot()))
			}
		}

	case tea.WindowSizeMsg:
		m.Width = msg.Width
		m.Height = msg.Height

		barWidth := msg.Width - 72
		if barWidth < 20 {
			barWidth = 20
		}
		if barWidth > 50 {
			barWidth = 50
		}
		m.defaultProgress.Width = barWidth
		m.shortProgress.Width = barWidth

	case AccountsMsg:
		m.Accounts = msg.Accounts
		m.ActiveAccountIx = 0
		m.Data = api.AllModelsData{}
		m.Summary = api.QuotaSummaryData{}
		m.pruneCompactBarAnimations()
		m.pruneAutoRefreshTimers()
		stickyPruned := m.pruneExhaustedSticky()
		m.clearTabWindowAnimations()
		m.resetDeleteState()

		if len(m.Accounts) == 0 {
			m.Loading = false
			m.Err = fmt.Errorf("no accounts found; press n to add account")
			m.Notice = ""
			if stickyPruned {
				return m, SaveUIStateSnapshotCmd(m.uiStateSnapshot())
			}
			return m, nil
		}

		m.normalizeActiveAccountForView(msg.ActiveKey)

		m.Loading = true
		m.Err = nil
		m.Notice = msg.Notice

		if m.LoadingMap == nil {
			m.LoadingMap = make(map[string]bool)
		}

		var fetchCmd tea.Cmd
		if m.activeAccount() != nil {
			m.LoadingMap[m.activeAccountKey()] = true
			fetchCmd = FetchDataCmd(m.activeAccount())
		}

		cmds := []tea.Cmd{fetchCmd, m.fetchNextCmd()}
		if stickyPruned {
			cmds = append(cmds, SaveUIStateSnapshotCmd(m.uiStateSnapshot()))
		}
		if msg.Notice != "" {
			m.noticeSeq++
			cmds = append(cmds, scheduleNoticeClearCmd(m.noticeSeq))
		}
		return m, tea.Batch(cmds...)
	case HarnessApplyFinishedMsg:
		return m.handleHarnessApplyFinished(msg)

	case RestoreOMPFinishedMsg:
		return m.handleRestoreOMPFinished(msg)

	case DataMsg:
		prevSnapshot := cloneToken(m.findAccountByKey(msg.AccountKey))
		m.applyAccountSnapshot(msg.AccountKey, msg.Token)

		if m.UsageData == nil {
			m.UsageData = make(map[string]api.AccountQuota)
			m.LoadingMap = make(map[string]bool)
			m.ErrorsMap = make(map[string]error)
		}
		if m.ExhaustedSticky == nil {
			m.ExhaustedSticky = make(map[string]bool)
		}

		var (
			prevData    api.AccountQuota
			hadPrevData bool
			wasLoading  bool
		)
		stateChanged := false
		if msg.AccountKey != "" {
			prevData, hadPrevData = m.UsageData[msg.AccountKey]
			wasLoading = m.LoadingMap[msg.AccountKey]
			silent := m.silentRefresh[msg.AccountKey]
			delete(m.silentRefresh, msg.AccountKey)
			m.UsageData[msg.AccountKey] = msg.Data
			stateChanged = m.setExhaustedStickyIfConfirmed(msg.AccountKey, msg.Data) || stateChanged
			m.LoadingMap[msg.AccountKey] = false
			delete(m.ErrorsMap, msg.AccountKey)
			if !silent {
				if m.CompactMode {
					m.startCompactBarAnimation(msg.AccountKey, prevData, hadPrevData, msg.Data, wasLoading)
				} else {
					delete(m.compactBarAnimations, msg.AccountKey)
				}
				if msg.AccountKey == m.activeAccountKey() {
					m.startTabWindowAnimations(msg.AccountKey, prevData, hadPrevData, msg.Data, wasLoading, tabLoadAnimationDuration)
				}
			}
		}
		cmds := []tea.Cmd{m.fetchNextCmd(), m.ensureAnimationTickCmd()}
		if stateChanged {
			cmds = append(cmds, SaveUIStateSnapshotCmd(m.uiStateSnapshot()))
		}
		nextCmd := tea.Batch(cmds...)

		if msg.AccountKey != "" && msg.AccountKey != m.activeAccountKey() {
			return m, nextCmd
		}
		m.Data = msg.Data.Models
		m.Summary = msg.Data.Summary
		m.Loading = false
		m.Err = nil
		if msg.ReloadAccounts {
			activeKey := msg.ReloadActiveKey
			if activeKey == "" {
				activeKey = msg.AccountKey
			}
			return m, tea.Batch(ReloadAccountsCmd(activeKey), nextCmd)
		}
		if prevSnapshot != nil && msg.Token != nil {
			prevEmail := strings.TrimSpace(prevSnapshot.Email)
			nextEmail := strings.TrimSpace(msg.Token.Email)
			prevPath := strings.TrimSpace(prevSnapshot.FilePath)
			nextPath := strings.TrimSpace(msg.Token.FilePath)
			if (prevEmail == "" && nextEmail != "") || (prevPath != "" && nextPath != "" && prevPath != nextPath) {
				return m, tea.Batch(ReloadAccountsCmd(msg.AccountKey), nextCmd)
			}
		}
		return m, nextCmd

	case NoticeMsg:
		m.Loading = false
		m.Err = nil
		m.Notice = msg.Text
		if msg.Text == "" {
			return m, nil
		}
		m.noticeSeq++
		return m, scheduleNoticeClearCmd(m.noticeSeq)

	case NoticeTimeoutMsg:
		if msg.Seq != m.noticeSeq {
			return m, nil
		}
		m.Notice = ""
		return m, nil

	case AddAccountLoginStartedMsg:
		m.AddAccountLoginVisible = true
		m.AddAccountLoginURL = strings.TrimSpace(msg.AuthURL)
		m.AddAccountBrowserFailed = msg.BrowserOpenFailed
		m.AddAccountLoginStatus = ""
		m.Loading = false
		m.Err = nil
		m.Notice = ""
		return m, PollAddAccountLoginCmd()

	case AddAccountLoginPendingMsg:
		if !m.AddAccountLoginVisible {
			return m, nil
		}
		return m, PollAddAccountLoginCmd()

	case AddAccountLoginFinishedMsg:
		if !m.AddAccountLoginVisible {
			return m, nil
		}
		m.AddAccountLoginVisible = false
		m.AddAccountLoginURL = ""
		m.AddAccountBrowserFailed = false
		m.AddAccountLoginStatus = ""
		m.Loading = false
		if msg.Err != nil {
			m.Err = fmt.Errorf("login failed: %w", msg.Err)
			return m, nil
		}
		if msg.Token == nil {
			m.Err = fmt.Errorf("login failed: empty account result")
			return m, nil
		}
		return m, FinalizeAddAccountLoginCmd(msg.Token)

	case AddAccountLoginCopyResultMsg:
		if !m.AddAccountLoginVisible {
			return m, nil
		}
		if msg.Err != nil {
			m.AddAccountLoginStatus = msg.Err.Error()
			return m, nil
		}
		m.AddAccountLoginStatus = strings.TrimSpace(msg.Text)
		return m, nil

	case ErrMsg:
		if m.ErrorsMap == nil {
			m.ErrorsMap = make(map[string]error)
			m.LoadingMap = make(map[string]bool)
		}
		if msg.AccountKey != "" {
			m.ErrorsMap[msg.AccountKey] = msg.Err
			m.LoadingMap[msg.AccountKey] = false
			delete(m.silentRefresh, msg.AccountKey)
			delete(m.compactBarAnimations, msg.AccountKey)
			if msg.AccountKey == m.activeAccountKey() {
				m.clearTabWindowAnimations()
			}
		}
		nextCmd := tea.Batch(m.fetchNextCmd(), m.ensureAnimationTickCmd())
		if msg.AccountKey != "" && msg.AccountKey != m.activeAccountKey() {
			return m, nextCmd
		}
		m.Loading = false
		m.Err = msg.Err
		m.Notice = ""
		m.AddAccountLoginVisible = false
		m.AddAccountLoginURL = ""
		m.AddAccountBrowserFailed = false
		m.AddAccountLoginStatus = ""
		m.resetDeleteState()
		return m, nextCmd

	case UpdateAvailableMsg:
		version := strings.TrimSpace(msg.Version)
		if version == "" {
			return m, nil
		}
		if update.SupportsAutoUpdate(msg.Method) {
			m.UpdatePromptMethod = msg.Method
		}
		if m.UpdatePromptVersion == "" || update.IsNewer(version, m.UpdatePromptVersion) {
			m.UpdatePromptVersion = version
		}
		if update.SupportsAutoUpdate(m.UpdatePromptMethod) {
			m.UpdateAvailableHint = "Update available • press u"
		}
		return m, nil

	case progress.FrameMsg:
		defaultModel, defaultCmd := m.defaultProgress.Update(msg)
		m.defaultProgress = defaultModel.(progress.Model)

		shortModel, shortCmd := m.shortProgress.Update(msg)
		m.shortProgress = shortModel.(progress.Model)

		return m, tea.Batch(defaultCmd, shortCmd)

	case AnimationFrameMsg:
		if !m.advanceAnimations(msg.Now) {
			m.animationTicking = false
			return m, nil
		}
		return m, animationTickCmd()

	case AutoRefreshTickMsg:
		return m.handleAutoRefreshTick(msg.Now)
	}

	return m, nil
}

func (m Model) PendingUpdate() (update.Method, bool) {
	return m.pendingUpdateMethod, m.hasPendingUpdateMethod
}
