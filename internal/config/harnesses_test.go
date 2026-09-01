package config

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSupportedHarnessTargetsOrderAndNormalization(t *testing.T) {
	if got, want := SupportedHarnessTargets(), []HarnessTarget{HarnessTargetAGY, HarnessTargetOMP}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SupportedHarnessTargets() = %#v, want %#v", got, want)
	}
	got := NormalizeHarnessTargets([]HarnessTarget{HarnessTargetOMP, HarnessTargetAGY, HarnessTargetOMP, "unknown"})
	want := []HarnessTarget{HarnessTargetAGY, HarnessTargetOMP}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NormalizeHarnessTargets() = %#v, want %#v", got, want)
	}
}

func TestDetectHarnessTargetsAvailability(t *testing.T) {
	resetAGYKeyring()
	home := t.TempDir()
	t.Setenv("HOME", home)
	agyPath := filepath.Join(home, "agy-state.vscdb")
	ompPath := filepath.Join(home, "omp-agent.db")
	t.Setenv("AG_STATE_DB", agyPath)
	t.Setenv("AGQ_OMP_DB_PATH", ompPath)

	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ompExecutable := filepath.Join(bin, "omp")
	if err := os.WriteFile(ompExecutable, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatalf("write omp executable: %v", err)
	}

	infos := DetectHarnessTargets()
	if len(infos) != 2 || infos[0].Target != HarnessTargetAGY || infos[1].Target != HarnessTargetOMP {
		t.Fatalf("target registry = %#v, want AGY then OMP", infos)
	}
	if infos[0].Available {
		t.Fatal("AGY should be unavailable without native auth")
	}
	if !infos[1].Available {
		t.Fatal("OMP should be available when omp executable exists")
	}

	if err := os.WriteFile(ompPath, []byte("not a database"), 0o600); err != nil {
		t.Fatalf("write omp database marker: %v", err)
	}
	if err := os.Remove(ompExecutable); err != nil {
		t.Fatalf("remove omp executable: %v", err)
	}
	infos = DetectHarnessTargets()
	if !infos[1].Available {
		t.Fatal("OMP should be available when its database exists")
	}

	createHarnessAGYFixture(t, agyPath, "agy-access", "agy-refresh", "agy@example.com")
	infos = DetectHarnessTargets()
	if !infos[0].Available {
		t.Fatal("AGY should be available when native auth exists")
	}
}

func TestAnnotateActiveHarnessesIdentityBoundaries(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	agyPath := filepath.Join(home, "agy-state.vscdb")
	ompPath := filepath.Join(home, "omp-agent.db")
	t.Setenv("AG_STATE_DB", agyPath)
	t.Setenv("AGQ_OMP_DB_PATH", ompPath)
	createHarnessAGYFixture(t, agyPath, "agy-access", "agy-refresh", "agy@example.com")
	createHarnessOMPFixture(t, ompPath, []harnessOMPFixtureRow{
		{Access: "omp-access", Refresh: "omp-refresh", Email: "omp@example.com"},
		{Access: "fallback-access", Refresh: "fallback-refresh"},
		{Access: "access-only", Email: ""},
		{Access: "disabled-access", Email: "disabled@example.com", Disabled: "manual"},
		{Access: "malformed-access", Raw: "{"},
	})

	accounts := []*TokenFile{
		{AccessToken: "agy-access", RefreshToken: "agy-refresh", Email: "AGY@EXAMPLE.COM", ActiveHarnesses: []HarnessTarget{HarnessTargetOMP}},
		{AccessToken: "agy-access", RefreshToken: "agy-refresh", Email: "other@example.com"},
		{AccessToken: "omp-access", RefreshToken: "omp-refresh", Email: "OMP@EXAMPLE.COM"},
		{AccessToken: "omp-access", RefreshToken: "omp-refresh", Email: "other-omp@example.com"},
		{AccessToken: "other", RefreshToken: "fallback-refresh", Email: "fallback@example.com"},
		{AccessToken: "access-only", Email: "access-only@example.com"},
	}
	AnnotateActiveHarnesses(accounts)

	if !HasActiveHarness(accounts[0], HarnessTargetAGY) || HasActiveHarness(accounts[0], HarnessTargetOMP) {
		t.Fatalf("AGY identity annotation = %#v, want AGY only", accounts[0].ActiveHarnesses)
	}
	if len(accounts[1].ActiveHarnesses) != 0 {
		t.Fatalf("mismatched explicit AGY email received badge: %#v", accounts[1].ActiveHarnesses)
	}
	if !HasActiveHarness(accounts[2], HarnessTargetOMP) {
		t.Fatalf("expected explicit OMP email badge, got %#v", accounts[2].ActiveHarnesses)
	}
	if len(accounts[3].ActiveHarnesses) != 0 {
		t.Fatalf("mismatched explicit OMP email received badge: %#v", accounts[3].ActiveHarnesses)
	}
	if !HasActiveHarness(accounts[4], HarnessTargetOMP) {
		t.Fatalf("expected refresh-token fallback OMP badge, got %#v", accounts[4].ActiveHarnesses)
	}
	if !HasActiveHarness(accounts[5], HarnessTargetOMP) {
		t.Fatalf("expected access-token fallback OMP badge, got %#v", accounts[5].ActiveHarnesses)
	}
}

func TestAnnotateActiveHarnessesIgnoresUnreadableExternalStores(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	agyPath := filepath.Join(home, "agy-state.vscdb")
	ompPath := filepath.Join(home, "omp-agent.db")
	t.Setenv("AG_STATE_DB", agyPath)
	t.Setenv("AGQ_OMP_DB_PATH", ompPath)
	if err := os.WriteFile(agyPath, []byte("not sqlite"), 0o600); err != nil {
		t.Fatalf("write AGY corruption: %v", err)
	}
	if err := os.WriteFile(ompPath, []byte("not sqlite"), 0o600); err != nil {
		t.Fatalf("write OMP corruption: %v", err)
	}

	account := &TokenFile{AccessToken: "canonical-access", Email: "user@example.com"}
	AnnotateActiveHarnesses([]*TokenFile{account})
	if len(account.ActiveHarnesses) != 0 {
		t.Fatalf("corrupt external stores produced badges: %#v", account.ActiveHarnesses)
	}
	if account.AccessToken != "canonical-access" || account.Email != "user@example.com" {
		t.Fatalf("canonical account was changed by external corruption: %#v", account)
	}
}

func TestApplyAccountToTargetsReturnsPartialResultsInOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	agyPath := filepath.Join(home, "agy-state.vscdb")
	ompPath := filepath.Join(home, "omp-agent.db")
	t.Setenv("AG_STATE_DB", agyPath)
	t.Setenv("AGQ_OMP_DB_PATH", ompPath)
	createHarnessAGYFixture(t, agyPath, "old-access", "old-refresh", "user@example.com")
	if err := os.WriteFile(ompPath, []byte("not sqlite"), 0o600); err != nil {
		t.Fatalf("write corrupt OMP fixture: %v", err)
	}

	account := &TokenFile{AccessToken: "new-access", RefreshToken: "new-refresh", Email: "user@example.com"}
	results := ApplyAccountToTargets(account, []HarnessTarget{HarnessTargetOMP, HarnessTargetAGY, HarnessTargetOMP})
	if len(results) != 2 || results[0].Target != HarnessTargetAGY || results[1].Target != HarnessTargetOMP {
		t.Fatalf("apply results = %#v, want AGY then OMP", results)
	}
	if results[0].Err != nil {
		t.Fatalf("AGY apply failed: %v", results[0].Err)
	}
	if results[0].Warning != AGYApplyReopenWarning {
		t.Fatalf("AGY apply warning = %q, want reopen guidance", results[0].Warning)
	}
	if results[0].Path != agyPath {
		t.Fatalf("AGY result path = %q, want %q", results[0].Path, agyPath)
	}
	if results[1].Err == nil {
		t.Fatal("expected corrupt OMP apply to fail")
	}
	if results[1].Warning != "" {
		t.Fatalf("failed OMP apply warning = %q, want empty", results[1].Warning)
	}
	if results[1].Path != ompPath {
		t.Fatalf("OMP result path = %q, want %q", results[1].Path, ompPath)
	}
	if account.AccessToken != "new-access" || account.RefreshToken != "new-refresh" {
		t.Fatalf("apply mutated canonical token: %#v", account)
	}
}

func TestTokenFileActiveHarnessesAreNotSerialized(t *testing.T) {
	data, err := json.Marshal(&TokenFile{AccessToken: "access", ActiveHarnesses: []HarnessTarget{HarnessTargetAGY, HarnessTargetOMP}})
	if err != nil {
		t.Fatalf("marshal token: %v", err)
	}
	if string(data) == "" || string(data) == "null" {
		t.Fatalf("unexpected token JSON: %s", data)
	}
	if string(data) != `{"access_token":"access","refresh_token":"","expired":"","expires_in":0,"type":"","email":""}` {
		t.Fatalf("active annotations leaked into token JSON: %s", data)
	}
}

func TestRefreshActiveHarnessesUpdatesMatchingAGYAndSkipsMissingOMP(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	agyPath := filepath.Join(home, "agy-state.vscdb")
	t.Setenv("AG_STATE_DB", agyPath)
	t.Setenv("AGQ_OMP_DB_PATH", filepath.Join(home, "missing-omp.db"))
	createHarnessAGYFixture(t, agyPath, "old-access", "old-refresh", "user@example.com")

	account := &TokenFile{AccessToken: "new-access", RefreshToken: "new-refresh", Email: "USER@EXAMPLE.COM"}
	if err := RefreshActiveHarnesses(account); err != nil {
		t.Fatalf("RefreshActiveHarnesses() error = %v", err)
	}
	credential, err := LoadAGYCredentialAt(agyPath)
	if err != nil {
		t.Fatalf("load refreshed AGY credential: %v", err)
	}
	if credential == nil || credential.AccessToken != "new-access" || credential.RefreshToken != "new-refresh" {
		t.Fatalf("refreshed AGY credential = %#v", credential)
	}
}

type harnessOMPFixtureRow struct {
	Access   string
	Refresh  string
	Email    string
	Disabled string
	Raw      string
}

func createHarnessAGYFixture(t *testing.T, path, access, refresh, email string) {
	t.Helper()
	info := oauthInfoFixture(t, access, refresh, "1970-01-01T00:00:00Z", false)
	topic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(info, 1, nil), nil)
	createAGYFixture(t, path, map[string]string{
		agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(topic),
		agyAuthStatusItemKey: `{"email":"` + email + `"}`,
	})
}

func createHarnessOMPFixture(t *testing.T, path string, rows []harnessOMPFixtureRow) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create OMP fixture directory: %v", err)
	}
	db, err := openFixtureDB(path)
	if err != nil {
		t.Fatalf("open OMP fixture: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE auth_credentials (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		provider TEXT NOT NULL,
		credential_type TEXT NOT NULL,
		data TEXT NOT NULL,
		disabled_cause TEXT,
		identity_key TEXT
	)`); err != nil {
		t.Fatalf("create OMP credentials table: %v", err)
	}
	for _, row := range rows {
		raw := row.Raw
		if raw == "" {
			payload := map[string]any{"access": row.Access}
			if row.Refresh != "" {
				payload["refresh"] = row.Refresh
			}
			if row.Email != "" {
				payload["email"] = row.Email
			}
			rawBytes, marshalErr := json.Marshal(payload)
			if marshalErr != nil {
				t.Fatalf("marshal OMP payload: %v", marshalErr)
			}
			raw = string(rawBytes)
		}
		if _, err := db.Exec(`INSERT INTO auth_credentials (provider, credential_type, data, disabled_cause, identity_key) VALUES (?, ?, ?, ?, ?)`, ompProvider, ompCredentialType, raw, row.Disabled, "email:"+row.Email); err != nil {
			t.Fatalf("insert OMP fixture: %v", err)
		}
	}
}
