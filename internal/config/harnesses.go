package config

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// HarnessTarget identifies a supported harness account store.
type HarnessTarget string

const (
	// HarnessTargetAGY is native Antigravity.
	HarnessTargetAGY HarnessTarget = "agy"
	// HarnessTargetOMP is the Oh My Pi account pool.
	HarnessTargetOMP HarnessTarget = "omp"
)

// HarnessTargetInfo describes a supported harness and whether its local store
// is currently available. Unavailable targets are still valid selections.
type HarnessTargetInfo struct {
	Target    HarnessTarget
	Label     string
	Available bool
}

var supportedHarnessTargets = [...]HarnessTarget{
	HarnessTargetAGY,
	HarnessTargetOMP,
}

// SupportedHarnessTargets returns supported targets in stable UI order.
func SupportedHarnessTargets() []HarnessTarget {
	return append([]HarnessTarget(nil), supportedHarnessTargets[:]...)
}

// HarnessTargetLabel returns the human-readable target name.
func HarnessTargetLabel(target HarnessTarget) string {
	switch target {
	case HarnessTargetAGY:
		return "Native Antigravity"
	case HarnessTargetOMP:
		return "Oh My Pi"
	default:
		return string(target)
	}
}

// DetectHarnessTargets reports target availability without changing any local
// store. Availability only affects the initial UI selection, not validity.
func DetectHarnessTargets() []HarnessTargetInfo {
	infos := make([]HarnessTargetInfo, 0, len(supportedHarnessTargets))

	agyAvailable, agyErr := HasExistingAGYAuth()
	if agyErr != nil {
		agyAvailable = false
	}
	infos = append(infos, HarnessTargetInfo{
		Target:    HarnessTargetAGY,
		Label:     HarnessTargetLabel(HarnessTargetAGY),
		Available: agyAvailable,
	})

	ompAvailable := HasExistingOMPAuth()
	if !ompAvailable {
		_, err := exec.LookPath("omp")
		ompAvailable = err == nil
	}
	infos = append(infos, HarnessTargetInfo{
		Target:    HarnessTargetOMP,
		Label:     HarnessTargetLabel(HarnessTargetOMP),
		Available: ompAvailable,
	})

	return infos
}

// NormalizeHarnessTargets removes unknown and duplicate targets and returns
// the remaining targets in deterministic supported order.
func NormalizeHarnessTargets(targets []HarnessTarget) []HarnessTarget {
	if len(targets) == 0 {
		if targets == nil {
			return nil
		}
		return []HarnessTarget{}
	}
	wanted := make(map[HarnessTarget]struct{}, len(targets))
	for _, target := range targets {
		if _, ok := harnessTargetIndex(target); ok {
			wanted[target] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return []HarnessTarget{}
	}
	result := make([]HarnessTarget, 0, len(wanted))
	for _, target := range supportedHarnessTargets {
		if _, ok := wanted[target]; ok {
			result = append(result, target)
		}
	}
	return result
}

func harnessTargetIndex(target HarnessTarget) (int, bool) {
	for i, supported := range supportedHarnessTargets {
		if target == supported {
			return i, true
		}
	}
	return -1, false
}

// HarnessApplyResult contains one target's apply path, error, and any
// successful-apply warning. A result with an error does not prevent later
// targets from being attempted.
type HarnessApplyResult struct {
	Target  HarnessTarget
	Path    string
	Err     error
	Warning string
}

// ApplyAccountToTargets applies one canonical account to each requested target
// sequentially. Results are returned in deterministic target order so callers
// can report partial success without losing per-target diagnostics.
func ApplyAccountToTargets(account *TokenFile, targets []HarnessTarget) []HarnessApplyResult {
	normalized := NormalizeHarnessTargets(targets)
	results := make([]HarnessApplyResult, 0, len(normalized))
	var accountSnapshot *TokenFile
	if account != nil {
		snapshot := *account
		snapshot.ActiveHarnesses = append([]HarnessTarget(nil), account.ActiveHarnesses...)
		accountSnapshot = &snapshot
	}
	for _, target := range normalized {
		result := HarnessApplyResult{Target: target}
		switch target {
		case HarnessTargetAGY:
			path, err := ResolveAGYStateDB()
			result.Path = path
			if err == nil {
				err = ApplyAccountToAGYAt(path, accountSnapshot)
			}
			result.Err = err
			if err == nil {
				result.Warning = "Restart Antigravity to load the selected account."
			}
		case HarnessTargetOMP:
			result.Path = OMPAgentDBPath()
			path, err := ApplyAccountToOMP(accountSnapshot)
			if strings.TrimSpace(path) != "" {
				result.Path = path
			}
			result.Err = err
		}
		results = append(results, result)
	}
	return results
}

// RefreshActiveHarnesses propagates a refreshed canonical token to any
// matching external harness credential. Missing stores and non-matching
// identities are no-ops; matching-store failures are returned with target
// context.
func RefreshActiveHarnesses(account *TokenFile) error {
	var syncErrors []error

	if _, err := RefreshAGYAccountIfActive(account); err != nil {
		syncErrors = append(syncErrors, fmt.Errorf("AGY harness sync failed: %w", err))
	}

	// The OMP adapter treats an empty path as an error. Avoid calling it when
	// no active OMP database exists: missing targets are explicitly no-ops.
	if HasExistingOMPAuth() {
		if _, err := RefreshOMPAccountIfActive(account); err != nil {
			syncErrors = append(syncErrors, fmt.Errorf("OMP harness sync failed: %w", err))
		}
	}

	return errors.Join(syncErrors...)
}

func normalizeHarnessEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// sameHarnessIdentity compares an external credential to a canonical token.
// Explicit source emails take precedence and mismatches never fall back to
// token comparison. Token fallback is used only when the source email is
// unavailable.
func sameHarnessIdentity(account *TokenFile, source *TokenFile) bool {
	if account == nil || source == nil {
		return false
	}

	sourceEmail := normalizeHarnessEmail(source.Email)
	accountEmail := normalizeHarnessEmail(account.Email)
	if sourceEmail != "" {
		return accountEmail != "" && accountEmail == sourceEmail
	}
	if refresh := strings.TrimSpace(source.RefreshToken); refresh != "" {
		return refresh == strings.TrimSpace(account.RefreshToken)
	}
	if access := strings.TrimSpace(source.AccessToken); access != "" {
		return access == strings.TrimSpace(account.AccessToken)
	}
	return false
}

func appendActiveHarness(account *TokenFile, target HarnessTarget) {
	if account == nil {
		return
	}
	for _, active := range account.ActiveHarnesses {
		if active == target {
			return
		}
	}
	account.ActiveHarnesses = append(account.ActiveHarnesses, target)
	account.ActiveHarnesses = NormalizeHarnessTargets(account.ActiveHarnesses)
}

// AnnotateActiveHarnesses adds non-serialized active-target badges to
// canonical accounts. External stores are best-effort: missing or unreadable
// stores leave canonical accounts intact and simply produce no badge.
func AnnotateActiveHarnesses(accounts []*TokenFile) {
	for _, account := range accounts {
		if account != nil {
			account.ActiveHarnesses = nil
		}
	}

	agyCredential, err := LoadAGYCredential()
	if err == nil && agyCredential != nil {
		source := &TokenFile{
			AccessToken:  agyCredential.AccessToken,
			RefreshToken: agyCredential.RefreshToken,
			Email:        agyCredential.Email,
		}
		for _, account := range accounts {
			if sameHarnessIdentity(account, source) {
				appendActiveHarness(account, HarnessTargetAGY)
			}
		}
	}

	path := OMPAgentDBPath()
	if strings.TrimSpace(path) == "" {
		return
	}
	ompAccounts, err := LoadOMPAccounts(path)
	if err != nil {
		return
	}
	for _, ompAccount := range ompAccounts {
		if ompAccount == nil {
			continue
		}
		for _, account := range accounts {
			if sameHarnessIdentity(account, &ompAccount.Token) {
				appendActiveHarness(account, HarnessTargetOMP)
			}
		}
	}
}

// HasActiveHarness reports whether a canonical account is annotated for a
// target.
func HasActiveHarness(account *TokenFile, target HarnessTarget) bool {
	if account == nil {
		return false
	}
	for _, active := range account.ActiveHarnesses {
		if active == target {
			return true
		}
	}
	return false
}
