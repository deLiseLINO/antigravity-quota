package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/zalando/go-keyring"

	"github.com/deLiseLINO/antigravity-quota/internal/config"
)

type emptyAGYKeyring struct{}

func (emptyAGYKeyring) Get(string, string) (string, error) {
	return "", keyring.ErrNotFound
}

func (emptyAGYKeyring) Set(string, string, string) error {
	return nil
}

func (emptyAGYKeyring) Delete(string, string) error {
	return keyring.ErrNotFound
}

func init() {
	config.SetAGYKeyringForTesting(emptyAGYKeyring{})
}

func TestHarnessSelectionDefaultsAvailableAndNumericToggles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AG_STATE_DB", filepath.Join(home, "missing-agy.vscdb"))
	t.Setenv("AGQ_OMP_DB_PATH", filepath.Join(home, "missing-omp.db"))
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(bin, "omp"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatalf("write omp executable: %v", err)
	}

	account := &config.TokenFile{Key: "acc-1", Email: "user@example.com", AccessToken: "access"}
	m := InitialModel([]*config.TokenFile{account}, false)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	got := updated.(Model)
	if !got.HarnessTargetSelectVisible {
		t.Fatal("expected target selector after o shortcut")
	}
	if got.HarnessTargetSelection[config.HarnessTargetAGY] {
		t.Fatal("unavailable AGY should not be selected by default")
	}
	if !got.HarnessTargetSelection[config.HarnessTargetOMP] {
		t.Fatal("available OMP should be selected by default")
	}

	updated, _ = got.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	got = updated.(Model)
	if got.HarnessTargetSelection[config.HarnessTargetOMP] {
		t.Fatal("numeric target shortcut should toggle, not confirm")
	}
	if !got.HarnessTargetSelectVisible {
		t.Fatal("numeric target shortcut should keep selector open")
	}
}

func TestHarnessSelectionUnavailableTargetCanBeSelectedAndPreferenceRestored(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AG_STATE_DB", filepath.Join(home, "missing-agy.vscdb"))
	t.Setenv("AGQ_OMP_DB_PATH", filepath.Join(home, "missing-omp.db"))

	account := &config.TokenFile{Key: "acc-1", Email: "user@example.com", AccessToken: "access"}
	m := InitialModelWithUIState([]*config.TokenFile{account}, config.UIState{
		LastApplyTargets: []config.HarnessTarget{config.HarnessTargetOMP},
	})
	updated, _ := m.beginApplyToHarnesses()
	got := updated.(Model)
	if !got.HarnessTargetSelection[config.HarnessTargetOMP] {
		t.Fatal("saved unavailable target preference was not restored")
	}
	modal := ansi.Strip(got.renderHarnessTargetModal())
	if !strings.Contains(modal, "Native Antigravity") || !strings.Contains(modal, "Oh My Pi") {
		t.Fatalf("selector omitted supported targets:\n%s", modal)
	}
	if !strings.Contains(modal, "(not installed)") {
		t.Fatalf("selector did not mark unavailable target:\n%s", modal)
	}

	updated, _ = got.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	got = updated.(Model)
	if !got.HarnessTargetSelection[config.HarnessTargetAGY] {
		t.Fatal("numeric shortcut could not explicitly select unavailable AGY")
	}
}

func TestHarnessSelectionWarningsAndApplyLoadingState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AG_STATE_DB", filepath.Join(home, "missing-agy.vscdb"))
	t.Setenv("AGQ_OMP_DB_PATH", filepath.Join(home, "missing-omp.db"))
	t.Setenv("PATH", filepath.Join(home, "bin"))

	account := &config.TokenFile{Key: "acc-1", Email: "user@example.com", AccessToken: "access"}
	m := InitialModel([]*config.TokenFile{account}, false)
	m.HarnessTargetSelectVisible = true
	m.HarnessTargetSelection = map[config.HarnessTarget]bool{
		config.HarnessTargetAGY: true,
		config.HarnessTargetOMP: true,
	}
	modal := ansi.Strip(m.renderHarnessTargetModal())
	if strings.Contains(modal, "AGY replaces the native Antigravity profile credential") || strings.Contains(modal, "OMP replaces other google-antigravity rows") {
		t.Fatalf("selector should not duplicate replacement warnings:\n%s", modal)
	}
	if !strings.Contains(modal, "> [1] [x] Native Antigravity") || !strings.Contains(modal, "  [2] [x] Oh My Pi") {
		t.Fatalf("selector row format mismatch:\n%s", modal)
	}
	if !strings.Contains(modal, "[a] Select all") || !strings.Contains(modal, "[enter] Next") {
		t.Fatalf("selector hint mismatch:\n%s", modal)
	}

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	got := updated.(Model)
	if cmd != nil {
		t.Fatal("selector transition should not start applying")
	}
	if got.HarnessTargetSelectVisible || !got.HarnessApplyConfirm {
		t.Fatal("expected selector to transition to confirmation modal")
	}
	confirm := ansi.Strip(got.renderHarnessApplyConfirmModal())
	if !strings.Contains(confirm, "Close Antigravity before applying.") || strings.Contains(confirm, "Reopen Antigravity after success.") || !strings.Contains(confirm, "Native AGY apply currently requires Linux Secret Service.") {
		t.Fatalf("missing AGY close/platform warnings in confirmation:\n%s", confirm)
	}
	if !strings.Contains(confirm, "OMP replaces other google-antigravity rows") {
		t.Fatalf("missing OMP warning in confirmation:\n%s", confirm)
	}

	updated, cmd = got.Update(tea.KeyMsg{Type: tea.KeyEnter})
	got = updated.(Model)
	if !got.Loading {
		t.Fatal("expected visible loading state immediately after apply confirmation")
	}
	if !got.LoadingMap[account.Key] {
		t.Fatal("expected active account loading marker during apply")
	}
	if cmd == nil {
		t.Fatal("expected apply command")
	}
	if got.HarnessApplyConfirm {
		t.Fatal("expected confirmation to close before apply command runs")
	}
}

func TestApplyAccountToTargetsCommandReportsErrorsAndPersistsPreference(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGQ_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("AG_STATE_DB", filepath.Join(home, "missing-agy.vscdb"))
	t.Setenv("AGQ_OMP_DB_PATH", filepath.Join(home, "missing-omp.db"))
	account := &config.TokenFile{Key: "acc-1", Email: "user@example.com", AccessToken: "access"}
	state := config.UIState{ActiveAccountKey: account.Key}
	cmd := ApplyAccountToTargetsCmd(account, []config.HarnessTarget{config.HarnessTargetAGY}, state)
	rawMsg := cmd()
	msg, ok := rawMsg.(HarnessApplyFinishedMsg)
	if !ok {
		t.Fatalf("apply command returned %T, want HarnessApplyFinishedMsg", rawMsg)
	}
	if msg.Err == nil {
		t.Fatal("expected unavailable AGY apply error")
	}
	if len(msg.Results) != 1 || msg.Results[0].Err == nil {
		t.Fatalf("expected per-target AGY error, got %#v", msg.Results)
	}
	loaded, err := config.LoadUIState()
	if err != nil {
		t.Fatalf("load persisted UI state: %v", err)
	}
	if len(loaded.LastApplyTargets) != 1 || loaded.LastApplyTargets[0] != config.HarnessTargetAGY {
		t.Fatalf("persisted target preference = %#v", loaded.LastApplyTargets)
	}
}

func TestHarnessApplySummaryRendersAGYCloseReopenWarningWithoutError(t *testing.T) {
	const warning = config.AGYApplyReopenWarning
	summary, err := harnessApplySummary([]config.HarnessApplyResult{
		{Target: config.HarnessTargetAGY, Warning: warning},
		{Target: config.HarnessTargetOMP},
	})
	if err != nil {
		t.Fatalf("harnessApplySummary() error = %v", err)
	}
	if !strings.Contains(ansi.Strip(summary), "! "+warning) {
		t.Fatalf("summary omitted reopen warning: %q", ansi.Strip(summary))
	}
	if !strings.Contains(summary, HarnessTargetWarningStyle.Render("! "+warning)) {
		t.Fatalf("summary did not use harness warning style: %q", summary)
	}
}

func TestHarnessBadgesRenderInTabsCompactRowsAndInfoAtNarrowWidth(t *testing.T) {
	account := &config.TokenFile{
		Key:             "acc-1",
		Email:           "long-user@example.com",
		ActiveHarnesses: []config.HarnessTarget{config.HarnessTargetAGY, config.HarnessTargetOMP},
	}
	m := InitialModel([]*config.TokenFile{account}, true)
	m.Width = 40
	m.Loading = false
	m.LoadingMap[account.Key] = false

	label := harnessBadgeText(account)
	if strings.Contains(label, "\n") || ansi.StringWidth(label) > 6 || label != "[A•O]" {
		t.Fatalf("narrow badge label = %q (width %d), want [A•O] width <= 6", label, ansi.StringWidth(label))
	}

	row := ansi.Strip(m.renderCompactAccountRow(0, account, 12))
	if !strings.Contains(row, "[A•O]") || strings.Contains(row, "\n") {
		t.Fatalf("compact row badges missing or wrapped: %q", row)
	}

	m.CompactMode = false
	tabs := ansi.Strip(m.renderAccountTabs())
	if !strings.Contains(tabs, "[A•O]") || strings.Contains(tabs, "\n") {
		t.Fatalf("tab badges missing or wrapped: %q", tabs)
	}
	info := ansi.Strip(m.renderInfoModal())
	if !strings.Contains(info, "active_harnesses:") || !strings.Contains(info, "A (AGY)") || !strings.Contains(info, "O (OMP)") {
		t.Fatalf("info modal omitted active harnesses:\n%s", info)
	}
}

func TestRestoreOMPFinishedReloadPreservesActiveKeyAndBadges(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "acc-1", Email: "one@example.com"},
		{Key: "acc-2", Email: "two@example.com", ActiveHarnesses: []config.HarnessTarget{config.HarnessTargetOMP}},
	}
	m := InitialModel(accounts, false)
	m.ActiveAccountIx = 1
	updated, _ := m.Update(RestoreOMPFinishedMsg{
		ActiveKey: "acc-2",
		Accounts:  accounts,
		Count:     2,
		Path:      "/tmp/test-agent.db",
		Notice:    "Restored 2 account(s) to OMP pool.",
	})
	got := updated.(Model)
	if got.activeAccountKey() != "acc-2" {
		t.Fatalf("active account key = %q, want acc-2", got.activeAccountKey())
	}
	if !config.HasActiveHarness(got.Accounts[1], config.HarnessTargetOMP) {
		t.Fatalf("reloaded account omitted O badge: %#v", got.Accounts[1].ActiveHarnesses)
	}
	if got.Notice == "" {
		t.Fatal("expected restore notice")
	}
}
