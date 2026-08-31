package ui

import (
	"time"

	"github.com/deLiseLINO/antigravity-quota/internal/api"
	"github.com/deLiseLINO/antigravity-quota/internal/config"
	"github.com/deLiseLINO/antigravity-quota/internal/update"
)

type ViewMode int

const (
	ModeGroups ViewMode = iota
	ModeAll
)

type DataMsg struct {
	AccountKey      string
	Data            api.AccountQuota
	Token           *config.TokenFile
	ReloadAccounts  bool
	ReloadActiveKey string
}

type ErrMsg struct {
	AccountKey string
	Err        error
}

type AccountsMsg struct {
	ActiveKey string
	Accounts  []*config.TokenFile
	Notice    string
}

type NoticeMsg struct {
	Text string
}

type NoticeTimeoutMsg struct {
	Seq int
}

type AddAccountLoginStartedMsg struct {
	AuthURL           string
	BrowserOpenFailed bool
}

type AddAccountLoginPendingMsg struct{}

type AddAccountLoginFinishedMsg struct {
	Token *config.TokenFile
	Err   error
}

type AddAccountLoginCopyResultMsg struct {
	Text string
	Err  error
}

type UpdateAvailableMsg struct {
	Version string
	Method  update.Method
}
type HarnessApplyFinishedMsg struct {
	ActiveKey string
	Accounts  []*config.TokenFile
	Results   []config.HarnessApplyResult
	Notice    string
	Err       error
}

type RestoreOMPFinishedMsg struct {
	ActiveKey string
	Accounts  []*config.TokenFile
	Count     int
	Path      string
	Notice    string
	Err       error
}

type AnimationFrameMsg struct {
	Now time.Time
}

type AutoRefreshTickMsg struct {
	Now time.Time
}
