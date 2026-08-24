package ui

import (
	"testing"

	"github.com/deLiseLINO/antigravity-quota/internal/config"
)

func TestInitialModelWithUIStateSeedsAndPrunesExhaustedSticky(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "acc-1", Email: "a@example.com"},
	}

	m := InitialModelWithUIState(
		accounts,
		config.UIState{
			CompactMode:          true,
			ExhaustedAccountKeys: []string{"acc-1", "ghost"},
		},
	)

	if !m.ExhaustedSticky["acc-1"] {
		t.Fatalf("expected acc-1 to be restored in exhausted sticky set")
	}
	if m.ExhaustedSticky["ghost"] {
		t.Fatalf("expected unknown account key to be pruned from exhausted sticky set")
	}
}

func TestDataMsgSetsExhaustedStickyWhenWeeklyBucketEmpty(t *testing.T) {
	account := &config.TokenFile{Key: "acc-1", Email: "user@example.com"}
	m := InitialModel([]*config.TokenFile{account}, true)
	m.LoadingMap = map[string]bool{"acc-1": true}

	updated, _ := m.Update(DataMsg{
		AccountKey: "acc-1",
		Data:       testQuota(0),
	})
	got := updated.(Model)
	if !got.ExhaustedSticky["acc-1"] {
		t.Fatalf("expected exhausted sticky to be set when weekly bucket is empty")
	}
}

func TestDataMsgSetsExhaustedStickyAtZeroWeeklyAndUnsetsAfterRecovery(t *testing.T) {
	account := &config.TokenFile{Key: "acc-1", Email: "user@example.com"}
	m := InitialModel([]*config.TokenFile{account}, true)
	m.LoadingMap = map[string]bool{"acc-1": true}

	firstUpdated, _ := m.Update(DataMsg{
		AccountKey: "acc-1",
		Data:       testQuota(0),
	})
	afterExhausted := firstUpdated.(Model)
	if !afterExhausted.ExhaustedSticky["acc-1"] {
		t.Fatalf("expected exhausted sticky to be set at weekly 0.0%%")
	}

	secondUpdated, _ := afterExhausted.Update(DataMsg{
		AccountKey: "acc-1",
		Data:       testQuota(0.9),
	})
	afterRecoveryData := secondUpdated.(Model)
	if afterRecoveryData.ExhaustedSticky["acc-1"] {
		t.Fatalf("expected exhausted sticky to be cleared after non-exhausted data")
	}
}

func TestExhaustedStickyPrunedForRemovedAccounts(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "acc-1", Email: "a@example.com"},
		{Key: "acc-2", Email: "b@example.com"},
	}
	m := InitialModel(accounts, true)
	m.ExhaustedSticky["acc-1"] = true
	m.ExhaustedSticky["acc-2"] = true

	nextAccounts := []*config.TokenFile{
		{Key: "acc-2", Email: "b@example.com"},
	}
	updated, _ := m.Update(AccountsMsg{Accounts: nextAccounts})
	got := updated.(Model)

	if got.ExhaustedSticky["acc-1"] {
		t.Fatalf("expected removed account to be pruned from exhausted sticky set")
	}
	if !got.ExhaustedSticky["acc-2"] {
		t.Fatalf("expected existing account to remain in exhausted sticky set")
	}
}

func TestSaveUIStateSnapshotPersistsActiveAccountKey(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("AGQ_CONFIG_HOME", tmp)

	accounts := []*config.TokenFile{
		{Key: "managed:1", Email: "a@example.com"},
		{Key: "managed:2", Email: "b@example.com"},
	}
	m := InitialModel(accounts, false)
	m.Loading = false
	m.ActiveAccountIx = 1

	if msg := SaveUIStateSnapshotCmd(m.uiStateSnapshot())(); msg != nil {
		t.Fatalf("expected save command to return nil, got %#v", msg)
	}

	loaded, err := config.LoadUIState()
	if err != nil {
		t.Fatalf("load ui state: %v", err)
	}
	if loaded.ActiveAccountKey != "managed:2" {
		t.Fatalf("ActiveAccountKey = %q, want %q", loaded.ActiveAccountKey, "managed:2")
	}
}
