package ui

import (
	"sort"
	"strings"

	"github.com/deLiseLINO/antigravity-quota/internal/api"
	"github.com/deLiseLINO/antigravity-quota/internal/config"
)

func pruneKeysForMissingAccounts[V any](mp map[string]V, accounts []*config.TokenFile) bool {
	if len(mp) == 0 {
		return false
	}
	valid := make(map[string]struct{}, len(accounts))
	for _, acc := range accounts {
		if acc == nil || acc.Key == "" {
			continue
		}
		valid[acc.Key] = struct{}{}
	}
	changed := false
	for key := range mp {
		if _, ok := valid[key]; ok {
			continue
		}
		delete(mp, key)
		changed = true
	}
	return changed
}

func (m *Model) pruneExhaustedSticky() bool {
	return pruneKeysForMissingAccounts(m.ExhaustedSticky, m.Accounts)
}

func (m *Model) setExhaustedStickyIfConfirmed(accountKey string, data api.AccountQuota) bool {
	if accountKey == "" {
		return false
	}
	if m.ExhaustedSticky == nil {
		m.ExhaustedSticky = make(map[string]bool)
	}

	if isConfirmedExhausted(data) {
		if m.ExhaustedSticky[accountKey] {
			return false
		}
		m.ExhaustedSticky[accountKey] = true
		return true
	}

	if isConfirmedNonExhausted(data) && m.ExhaustedSticky[accountKey] {
		delete(m.ExhaustedSticky, accountKey)
		return true
	}

	return false
}

func (m Model) exhaustedStickyKeys() []string {
	if len(m.ExhaustedSticky) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m.ExhaustedSticky))
	for key, exhausted := range m.ExhaustedSticky {
		if !exhausted || strings.TrimSpace(key) == "" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (m Model) uiStateSnapshot() config.UIState {
	activeKey := ""
	if account := m.activeAccount(); account != nil {
		activeKey = account.Key
	}
	return config.UIState{
		CompactMode:          m.CompactMode,
		ExhaustedAccountKeys: m.exhaustedStickyKeys(),
		ActiveAccountKey:     activeKey,
		LastApplyTargets:     config.NormalizeHarnessTargets(m.LastApplyTargets),
	}
}
