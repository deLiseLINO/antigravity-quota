package config

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type ompTestHTTPCall struct {
	Method string
	Path   string
	Body   map[string]any
}

func newOMPTestDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agent.db")
	db, err := openOMPDatabase(path)
	if err != nil {
		t.Fatalf("open test OMP database: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close test OMP database: %v", err)
	}
	return path
}

func insertOMPTestRow(t *testing.T, path string, id int64, provider, credentialType string, payload map[string]any, disabled, identity string) {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal OMP payload: %v", err)
	}
	insertOMPTestRawRow(t, path, id, provider, credentialType, string(data), disabled, identity)
}

func insertOMPTestRawRow(t *testing.T, path string, id int64, provider, credentialType, data, disabled, identity string) {
	t.Helper()
	db, err := openOMPSQLite(path)
	if err != nil {
		t.Fatalf("open OMP fixture: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO auth_credentials
		(id, provider, credential_type, data, disabled_cause, identity_key)
		VALUES (?, ?, ?, ?, ?, ?)`, id, provider, credentialType, data, nullableOMPTestString(disabled), nullableOMPTestString(identity)); err != nil {
		t.Fatalf("insert OMP row %d: %v", id, err)
	}
}

func nullableOMPTestString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func createOMPTestCache(t *testing.T, path string) {
	t.Helper()
	db, err := openOMPSQLite(path)
	if err != nil {
		t.Fatalf("open OMP fixture for cache: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS cache (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatalf("create OMP cache: %v", err)
	}
}

func putOMPTestCache(t *testing.T, path, key, value string) {
	t.Helper()
	createOMPTestCache(t, path)
	db, err := openOMPSQLite(path)
	if err != nil {
		t.Fatalf("open OMP cache fixture: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT OR REPLACE INTO cache (key, value) VALUES (?, ?)`, key, value); err != nil {
		t.Fatalf("insert OMP cache %q: %v", key, err)
	}
}

func readOMPTestRows(t *testing.T, path string) []*ompRow {
	t.Helper()
	rows, err := readOMPRows(path)
	if err != nil {
		t.Fatalf("read OMP fixture: %v", err)
	}
	return rows
}

func readOMPTestCache(t *testing.T, path string) map[string]string {
	t.Helper()
	result := map[string]string{}
	db, err := openOMPSQLite(path)
	if err != nil {
		t.Fatalf("open OMP cache fixture for read: %v", err)
	}
	defer db.Close()
	var exists int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='cache'`).Scan(&exists); err != nil {
		t.Fatalf("inspect OMP cache fixture: %v", err)
	}
	if exists == 0 {
		return result
	}
	rows, err := db.Query(`SELECT key, value FROM cache ORDER BY key`)
	if err != nil {
		t.Fatalf("query OMP cache fixture: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			t.Fatalf("scan OMP cache fixture: %v", err)
		}
		result[key] = value
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read OMP cache fixture: %v", err)
	}
	return result
}

func ompTestRowByID(t *testing.T, rows []*ompRow, id int64) *ompRow {
	t.Helper()
	for _, row := range rows {
		if row.ID == id {
			return row
		}
	}
	return nil
}

func ompTestPayloadString(t *testing.T, row *ompRow, key string) string {
	t.Helper()
	if row == nil {
		t.Fatalf("missing OMP row while reading %q", key)
	}
	value, ok := row.Payload[key].(string)
	if !ok {
		t.Fatalf("OMP payload %q is not a string: %#v", key, row.Payload[key])
	}
	return value
}

func ompTestPayloadInt64(t *testing.T, row *ompRow, key string) int64 {
	t.Helper()
	if row == nil {
		t.Fatalf("missing OMP row while reading %q", key)
	}
	value, ok := ompEpochMillis(row.Payload[key])
	if !ok {
		t.Fatalf("OMP payload %q is not epoch milliseconds: %#v", key, row.Payload[key])
	}
	return value
}

func setOMPTestPathEnv(t *testing.T, path string) {
	t.Helper()
	t.Setenv("AGQ_OMP_DB_PATH", path)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	t.Setenv("OMP_PROFILE", "")
	t.Setenv("PI_PROFILE", "")
	t.Setenv("PI_CONFIG_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
}

func TestOMPPathPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	setOMPTestPathEnv(t, "")

	override := filepath.Join(t.TempDir(), "override.db")
	t.Setenv("AGQ_OMP_DB_PATH", "  "+override+"  ")
	if got := OMPAgentDBPath(); got != override {
		t.Fatalf("AGQ_OMP_DB_PATH mismatch: got %q, want %q", got, override)
	}

	codingDir := filepath.Join(t.TempDir(), "coding-agent")
	t.Setenv("AGQ_OMP_DB_PATH", "")
	t.Setenv("PI_CODING_AGENT_DIR", codingDir)
	if got, want := OMPAgentDBPath(), filepath.Join(codingDir, "agent.db"); got != want {
		t.Fatalf("PI_CODING_AGENT_DIR mismatch: got %q, want %q", got, want)
	}

	configDir := filepath.Join(t.TempDir(), "omp-config")
	t.Setenv("PI_CODING_AGENT_DIR", "")
	t.Setenv("PI_CONFIG_DIR", configDir)
	t.Setenv("OMP_PROFILE", "omp-profile")
	t.Setenv("PI_PROFILE", "pi-profile")
	wantProfile := filepath.Join(home, configDir, "profiles", "omp-profile", "agent", "agent.db")
	if got := OMPAgentDBPath(); got != wantProfile {
		t.Fatalf("OMP_PROFILE precedence mismatch: got %q, want %q", got, wantProfile)
	}

	t.Setenv("OMP_PROFILE", "")
	t.Setenv("PI_PROFILE", "pi-profile")
	wantPIProfile := filepath.Join(home, configDir, "profiles", "pi-profile", "agent", "agent.db")
	if got := OMPAgentDBPath(); got != wantPIProfile {
		t.Fatalf("PI_PROFILE fallback mismatch: got %q, want %q", got, wantPIProfile)
	}

	t.Setenv("PI_PROFILE", "")
	t.Setenv("PI_CONFIG_DIR", "")
	wantDefault := filepath.Join(home, ".omp", "agent", "agent.db")
	if got := OMPAgentDBPath(); got != wantDefault {
		t.Fatalf("default OMP path mismatch: got %q, want %q", got, wantDefault)
	}

	xdgHome := t.TempDir()
	xdgPath := filepath.Join(xdgHome, "omp", "agent", "agent.db")
	if err := os.MkdirAll(filepath.Dir(xdgPath), 0o700); err != nil {
		t.Fatalf("create XDG fixture directory: %v", err)
	}
	if err := os.WriteFile(xdgPath, nil, 0o600); err != nil {
		t.Fatalf("create XDG fixture database: %v", err)
	}
	t.Setenv("XDG_DATA_HOME", xdgHome)
	if got := OMPAgentDBPath(); got != xdgPath {
		t.Fatalf("existing XDG path mismatch: got %q, want %q", got, xdgPath)
	}
	t.Setenv("OMP_PROFILE", "profile")
	xdgProfilePath := filepath.Join(xdgHome, "omp", "profiles", "profile", "agent", "agent.db")
	if err := os.MkdirAll(filepath.Dir(xdgProfilePath), 0o700); err != nil {
		t.Fatalf("create XDG profile fixture directory: %v", err)
	}
	if err := os.WriteFile(xdgProfilePath, nil, 0o600); err != nil {
		t.Fatalf("create XDG profile fixture database: %v", err)
	}
	if got := OMPAgentDBPath(); got != xdgProfilePath {
		t.Fatalf("existing XDG profile path mismatch: got %q, want %q", got, xdgProfilePath)
	}
}

func TestLoadOMPAccountsFiltersAndMapsRows(t *testing.T) {
	path := newOMPTestDB(t)
	insertOMPTestRow(t, path, 1, ompProvider, ompCredentialType, map[string]any{
		"access":       " access-token ",
		"refresh":      "refresh-token",
		"email":        " User@Example.COM ",
		"expires":      int64(1234),
		"authorizedAt": int64(111),
		"projectId":    "project-1",
		"unknown":      "preserve-me",
	}, "", "email:user@example.com")
	insertOMPTestRow(t, path, 2, ompProvider, ompCredentialType, map[string]any{"access": "disabled"}, "disabled", "email:disabled@example.com")
	insertOMPTestRow(t, path, 3, "other-provider", ompCredentialType, map[string]any{"access": "wrong-provider"}, "", "email:other@example.com")
	insertOMPTestRow(t, path, 4, ompProvider, "api-key", map[string]any{"access": "wrong-type"}, "", "email:type@example.com")
	insertOMPTestRawRow(t, path, 5, ompProvider, ompCredentialType, "{malformed", "", "email:malformed@example.com")
	insertOMPTestRow(t, path, 6, ompProvider, ompCredentialType, map[string]any{"refresh": "no-access"}, "", "email:noaccess@example.com")
	insertOMPTestRow(t, path, 7, ompProvider, ompCredentialType, map[string]any{"access": "identity-only"}, "", "email:identity-only@example.com")
	insertOMPTestRow(t, path, 8, ompProvider, ompCredentialType, map[string]any{"access": "conflict"}, "", "email:identity@example.com")
	// The payload's explicit email conflicts with identity_key on row 8.
	db, err := openOMPSQLite(path)
	if err != nil {
		t.Fatalf("open OMP fixture for conflict payload: %v", err)
	}
	if _, err := db.Exec(`UPDATE auth_credentials SET data = ? WHERE id = 8`, `{"access":"conflict","email":"payload@example.com"}`); err != nil {
		db.Close()
		t.Fatalf("set conflicting OMP payload: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close OMP fixture after conflict payload: %v", err)
	}

	accounts, err := LoadOMPAccounts(path)
	if err != nil {
		t.Fatalf("load OMP accounts: %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("loaded account count: got %d, want 2", len(accounts))
	}
	account := accounts[0]
	if account.CredentialID != 1 || account.DBPath != path || account.ProjectID != "project-1" {
		t.Fatalf("account provenance mismatch: %#v", account)
	}
	if account.Token.FilePath != "" {
		t.Fatalf("SQLite account unexpectedly has Token.FilePath %q", account.Token.FilePath)
	}
	if account.Token.AccessToken != "access-token" || account.Token.RefreshToken != "refresh-token" || account.Token.Email != "User@Example.COM" {
		t.Fatalf("account token mismatch: %#v", account.Token)
	}
	if account.Token.Expired != time.UnixMilli(1234).UTC().Format(time.RFC3339Nano) {
		t.Fatalf("expiry mismatch: got %q", account.Token.Expired)
	}
	if accounts[1].CredentialID != 7 || accounts[1].Token.Email != "identity-only@example.com" {
		t.Fatalf("identity_key email fallback mismatch: %#v", accounts[1])
	}
}

func TestApplyOMPAccountExclusivePreservesSelectedAndUnrelatedData(t *testing.T) {
	path := newOMPTestDB(t)
	setOMPTestPathEnv(t, path)
	createOMPTestCache(t, path)
	insertOMPTestRow(t, path, 1, ompProvider, ompCredentialType, map[string]any{
		"access":       "old-access",
		"refresh":      "old-refresh",
		"email":        "User@Example.com",
		"expires":      int64(1000),
		"authorizedAt": int64(10),
		"projectId":    "kept-project",
		"unknown":      map[string]any{"flag": true},
	}, "disabled-before", "email:USER@EXAMPLE.COM")
	insertOMPTestRow(t, path, 2, ompProvider, ompCredentialType, map[string]any{
		"access": "other-access", "email": "other@example.com", "projectId": "other-project",
	}, "", "email:other@example.com")
	insertOMPTestRow(t, path, 3, "other-provider", "api-key", map[string]any{"access": "unrelated"}, "", "other:3")
	insertOMPTestRow(t, path, 4, ompProvider, "api-key", map[string]any{
		"access": "same-email-api-key", "email": "user@example.com", "projectId": "wrong-type-project",
	}, "", "email:user@example.com")
	putOMPTestCache(t, path, "session:sticky:google-antigravity:selected", `{"credentialId":1}`)
	putOMPTestCache(t, path, "session:sticky:google-antigravity:removed", `{"credentialId":2}`)
	putOMPTestCache(t, path, "session:sticky:google-antigravity:unrelated-provider", `{"credentialId":3}`)
	putOMPTestCache(t, path, "cache:unrelated", `{"credentialId":2}`)

	account := &TokenFile{
		AccessToken:  "new-access",
		RefreshToken: "",
		Expired:      "",
		Email:        " user@example.COM ",
		FilePath:     "must-not-be-used-as-db-path",
	}
	gotPath, err := ApplyAccountToOMP(account)
	if err != nil {
		t.Fatalf("apply OMP account: %v", err)
	}
	if gotPath != path {
		t.Fatalf("apply path: got %q, want %q", gotPath, path)
	}
	if account.FilePath != "must-not-be-used-as-db-path" {
		t.Fatalf("apply mutated Token.FilePath: %q", account.FilePath)
	}

	rows := readOMPTestRows(t, path)
	if len(rows) != 2 {
		t.Fatalf("row count after exclusive apply: got %d, want 2", len(rows))
	}
	selected := ompTestRowByID(t, rows, 1)
	if selected == nil {
		t.Fatalf("selected row ID was not preserved")
	}
	if selected.DisabledCause != "" || selected.IdentityKey != "email:user@example.com" {
		t.Fatalf("selected row state mismatch: %#v", selected)
	}
	if got := ompTestPayloadString(t, selected, "access"); got != "new-access" {
		t.Fatalf("selected access: got %q", got)
	}
	if got := ompTestPayloadString(t, selected, "refresh"); got != "old-refresh" {
		t.Fatalf("blank refresh did not preserve old value: got %q", got)
	}
	if got := ompTestPayloadInt64(t, selected, "expires"); got != 1000 {
		t.Fatalf("blank expiry did not preserve old value: got %d", got)
	}
	if got := ompTestPayloadString(t, selected, "projectId"); got != "kept-project" {
		t.Fatalf("project ID changed: got %q", got)
	}
	unknown, ok := selected.Payload["unknown"].(map[string]any)
	if !ok || unknown["flag"] != true {
		t.Fatalf("unknown payload was not preserved: %#v", selected.Payload["unknown"])
	}
	if got := ompTestPayloadInt64(t, selected, "authorizedAt"); got <= 10 {
		t.Fatalf("authorizedAt was not refreshed: got %d", got)
	}
	if ompTestRowByID(t, rows, 2) != nil || ompTestRowByID(t, rows, 3) == nil || ompTestRowByID(t, rows, 4) != nil {
		t.Fatalf("exclusive apply removed the wrong rows: %#v", rows)
	}
	cache := readOMPTestCache(t, path)
	if _, ok := cache["session:sticky:google-antigravity:removed"]; ok {
		t.Fatalf("removed row sticky mapping survived")
	}
	if cache["session:sticky:google-antigravity:selected"] != `{"credentialId":1}` || cache["session:sticky:google-antigravity:unrelated-provider"] != `{"credentialId":3}` || cache["cache:unrelated"] != `{"credentialId":2}` {
		t.Fatalf("unrelated or selected cache entries changed: %#v", cache)
	}
}

func TestApplyOMPAccountRollsBackWhenStickyCleanupFails(t *testing.T) {
	path := newOMPTestDB(t)
	setOMPTestPathEnv(t, path)
	insertOMPTestRow(t, path, 1, ompProvider, ompCredentialType, map[string]any{
		"access": "old", "refresh": "refresh", "email": "user@example.com", "projectId": "project",
	}, "", "email:user@example.com")
	insertOMPTestRow(t, path, 2, ompProvider, ompCredentialType, map[string]any{
		"access": "other", "email": "other@example.com", "projectId": "other-project",
	}, "", "email:other@example.com")
	db, err := openOMPSQLite(path)
	if err != nil {
		t.Fatalf("open OMP rollback fixture: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE cache (key TEXT PRIMARY KEY)`); err != nil {
		t.Fatalf("create malformed OMP cache fixture: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close OMP rollback fixture: %v", err)
	}

	if _, err := ApplyAccountToOMP(&TokenFile{AccessToken: "new", Email: "user@example.com"}); err == nil {
		t.Fatal("expected exclusive apply to fail when cache schema is malformed")
	}
	rows := readOMPTestRows(t, path)
	if len(rows) != 2 || ompTestPayloadString(t, ompTestRowByID(t, rows, 1), "access") != "old" || ompTestRowByID(t, rows, 2) == nil {
		t.Fatalf("failed apply was not rolled back: %#v", rows)
	}
}

func TestRefreshOMPAccountIsNonDestructiveAndIdentityAware(t *testing.T) {
	path := newOMPTestDB(t)
	insertOMPTestRow(t, path, 1, ompProvider, ompCredentialType, map[string]any{
		"access": "old-a", "refresh": "refresh-a", "email": "a@example.com", "expires": int64(1000), "projectId": "project-a", "unknown": "a",
	}, "", "email:a@example.com")
	insertOMPTestRow(t, path, 2, ompProvider, ompCredentialType, map[string]any{
		"access": "old-b", "refresh": "refresh-b", "email": "b@example.com", "expires": int64(2000), "projectId": "project-b",
	}, "", "email:b@example.com")
	insertOMPTestRow(t, path, 3, "other-provider", "oauth", map[string]any{"access": "unrelated"}, "", "other:3")
	insertOMPTestRow(t, path, 4, ompProvider, "api-key", map[string]any{
		"access": "old-type", "refresh": "type-refresh", "email": "type@example.com", "projectId": "type-project",
	}, "", "email:type@example.com")
	putOMPTestCache(t, path, "session:sticky:google-antigravity:a", `{"credentialId":1}`)

	updated, err := RefreshOMPAccountInDatabase(&TokenFile{
		AccessToken: "new-a", Email: " A@EXAMPLE.COM ", FilePath: "not-a-db-path",
	}, path)
	if err != nil || !updated {
		t.Fatalf("refresh matching email: updated=%v err=%v", updated, err)
	}
	rows := readOMPTestRows(t, path)
	rowA := ompTestRowByID(t, rows, 1)
	if rowA == nil || ompTestPayloadString(t, rowA, "access") != "new-a" || ompTestPayloadString(t, rowA, "refresh") != "refresh-a" || ompTestPayloadInt64(t, rowA, "expires") != 1000 || ompTestPayloadString(t, rowA, "projectId") != "project-a" || rowA.Payload["unknown"] != "a" {
		t.Fatalf("refresh did not preserve matching row fields: %#v", rowA)
	}
	if len(rows) != 4 || ompTestRowByID(t, rows, 2) == nil || ompTestRowByID(t, rows, 3) == nil || ompTestRowByID(t, rows, 4) == nil {
		t.Fatalf("refresh changed pool membership: %#v", rows)
	}
	if got := readOMPTestCache(t, path)["session:sticky:google-antigravity:a"]; got != `{"credentialId":1}` {
		t.Fatalf("refresh changed sticky cache: %q", got)
	}

	before := readOMPTestRows(t, path)
	updated, err = RefreshOMPAccountInDatabase(&TokenFile{AccessToken: "must-not-apply", RefreshToken: "refresh-b", Email: "wrong@example.com"}, path)
	if err != nil || updated {
		t.Fatalf("explicit email mismatch unexpectedly fell back to refresh: updated=%v err=%v", updated, err)
	}
	after := readOMPTestRows(t, path)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("explicit mismatch mutated OMP rows")
	}
	updated, err = RefreshOMPAccountInDatabase(&TokenFile{AccessToken: "must-not-apply-type", Email: "type@example.com"}, path)
	if err != nil || updated {
		t.Fatalf("refresh matched a same-provider non-oauth row by email: updated=%v err=%v", updated, err)
	}
	updated, err = RefreshOMPAccountInDatabase(&TokenFile{AccessToken: "must-not-apply-type", RefreshToken: "type-refresh"}, path)
	if err != nil || updated {
		t.Fatalf("refresh matched a same-provider non-oauth row by refresh token: updated=%v err=%v", updated, err)
	}
	updated, err = RefreshOMPAccountInDatabase(&TokenFile{AccessToken: "old-b"}, path)
	if err != nil || !updated {
		t.Fatalf("refresh fallback by access token: updated=%v err=%v", updated, err)
	}
	rows = readOMPTestRows(t, path)
	rowB := ompTestRowByID(t, rows, 2)
	if rowB == nil || ompTestPayloadString(t, rowB, "access") != "old-b" {
		t.Fatalf("access fallback changed wrong row: %#v", rowB)
	}

	updated, err = RefreshOMPAccountInDatabase(&TokenFile{AccessToken: "new-b", RefreshToken: "refresh-b"}, path)
	if err != nil || !updated {
		t.Fatalf("refresh fallback by token: updated=%v err=%v", updated, err)
	}
	rows = readOMPTestRows(t, path)
	rowB = ompTestRowByID(t, rows, 2)
	if rowB == nil || ompTestPayloadString(t, rowB, "access") != "new-b" || ompTestPayloadString(t, rowB, "email") != "b@example.com" || ompTestPayloadInt64(t, rowB, "expires") != 2000 {
		t.Fatalf("refresh fallback changed wrong fields: %#v", rowB)
	}

	updated, err = RefreshOMPAccountInDatabase(&TokenFile{AccessToken: "new", Email: "missing@example.com"}, filepath.Join(t.TempDir(), "missing.db"))
	if err != nil || updated {
		t.Fatalf("missing OMP database was not a no-op: updated=%v err=%v", updated, err)
	}
}

func TestRestoreOMPAccountsValidatesDedupesAndCleansProviderScope(t *testing.T) {
	path := newOMPTestDB(t)
	setOMPTestPathEnv(t, path)
	insertOMPTestRow(t, path, 20, ompProvider, ompCredentialType, map[string]any{
		"access": "old-b", "refresh": "refresh-b", "email": "b@example.com", "expires": int64(1000), "projectId": "existing-b", "unknown": "keep-b",
	}, "", "email:b@example.com")
	insertOMPTestRow(t, path, 30, ompProvider, ompCredentialType, map[string]any{"access": "obsolete", "email": "obsolete@example.com", "projectId": "obsolete"}, "", "email:obsolete@example.com")
	insertOMPTestRow(t, path, 40, "other-provider", "oauth", map[string]any{"access": "unrelated"}, "", "other:40")
	putOMPTestCache(t, path, "session:sticky:google-antigravity:obsolete", `{"credentialId":30}`)
	putOMPTestCache(t, path, "session:sticky:other:unrelated", `{"credentialId":40}`)

	server := newOMPDiscoveryFixture(t, "discovered-a")
	defer server.Close()
	oldBase, oldClient, oldTimeout, oldPoll := OMPProjectDiscoveryBaseURL, OMPProjectDiscoveryHTTPClient, OMPProjectDiscoveryTimeout, OMPProjectDiscoveryPollInterval
	OMPProjectDiscoveryBaseURL = server.URL
	OMPProjectDiscoveryHTTPClient = server.Client()
	OMPProjectDiscoveryTimeout = 2 * time.Second
	OMPProjectDiscoveryPollInterval = time.Millisecond
	t.Cleanup(func() {
		OMPProjectDiscoveryBaseURL, OMPProjectDiscoveryHTTPClient, OMPProjectDiscoveryTimeout, OMPProjectDiscoveryPollInterval = oldBase, oldClient, oldTimeout, oldPoll
	})

	count, gotPath, err := RestoreAccountsToOMP([]*TokenFile{
		{AccessToken: "access-token", Email: "a@example.com"},
		{AccessToken: "old-b-input", RefreshToken: "refresh-b", Expired: time.UnixMilli(1500).UTC().Format(time.RFC3339Nano), Email: "b@example.com"},
		{AccessToken: "new-b-input", RefreshToken: "", Expired: time.UnixMilli(2500).UTC().Format(time.RFC3339Nano), Email: " B@EXAMPLE.COM "},
	})
	if err != nil {
		t.Fatalf("restore OMP accounts: %v", err)
	}
	if count != 2 || gotPath != path {
		t.Fatalf("restore result: count=%d path=%q", count, gotPath)
	}
	rows := readOMPTestRows(t, path)
	if len(rows) != 3 || ompTestRowByID(t, rows, 20) == nil || ompTestRowByID(t, rows, 40) == nil {
		t.Fatalf("restore provider cleanup changed wrong rows: %#v", rows)
	}
	rowA := findOMPRowByEmailOAuth(rows, "a@example.com", false)
	rowB := ompTestRowByID(t, rows, 20)
	if rowA == nil || rowB == nil {
		t.Fatalf("restored canonical rows missing: %#v", rows)
	}
	if ompTestPayloadString(t, rowA, "projectId") != "discovered-a" || ompTestPayloadString(t, rowB, "projectId") != "existing-b" || ompTestPayloadString(t, rowB, "access") != "new-b-input" || ompTestPayloadString(t, rowB, "refresh") != "refresh-b" || ompTestPayloadInt64(t, rowB, "expires") != 2500 || rowB.Payload["unknown"] != "keep-b" {
		t.Fatalf("restore did not preserve/discover canonical fields: A=%#v B=%#v", rowA, rowB)
	}
	cache := readOMPTestCache(t, path)
	if _, ok := cache["session:sticky:google-antigravity:obsolete"]; ok || cache["session:sticky:other:unrelated"] != `{"credentialId":40}` {
		t.Fatalf("restore sticky cleanup changed wrong cache entries: %#v", cache)
	}
}

func TestRestoreOMPAccountsInvalidAndEmptyDoNotMutate(t *testing.T) {
	path := newOMPTestDB(t)
	setOMPTestPathEnv(t, path)
	insertOMPTestRow(t, path, 1, ompProvider, ompCredentialType, map[string]any{"access": "old", "email": "old@example.com", "projectId": "project"}, "", "email:old@example.com")
	before := readOMPTestRows(t, path)
	if _, _, err := RestoreAccountsToOMP(nil); err == nil {
		t.Fatal("empty OMP restore unexpectedly succeeded")
	}
	if _, _, err := RestoreAccountsToOMP([]*TokenFile{{Email: "old@example.com", Expired: "not-a-time"}}); err == nil {
		t.Fatal("invalid OMP restore unexpectedly succeeded")
	}
	after := readOMPTestRows(t, path)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("invalid or empty restore mutated OMP rows")
	}
}

func newOMPDiscoveryFixture(t *testing.T, project string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer access-token" {
			t.Errorf("discovery authorization header: got %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("discovery content type: got %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != ompCloudCodeUserAgent {
			t.Errorf("discovery user agent: got %q", got)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read discovery request: %v", err)
		}
		var request map[string]any
		if len(body) > 0 {
			if err := json.Unmarshal(body, &request); err != nil {
				t.Errorf("decode discovery request: %v", err)
			}
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1internal:loadCodeAssist" {
			http.Error(w, "unexpected discovery request", http.StatusNotFound)
			return
		}
		if _, ok := request["metadata"]; !ok {
			t.Errorf("loadCodeAssist request missing metadata: %#v", request)
		}
		if err := json.NewEncoder(w).Encode(map[string]any{
			"allowedTiers":            []map[string]any{{"id": ompFreeTierID}},
			"currentTier":             map[string]any{"id": ompFreeTierID},
			"paidTier":                map[string]any{},
			"cloudaicompanionProject": project,
		}); err != nil {
			t.Errorf("write loadCodeAssist response: %v", err)
		}
	}))
}

func TestDiscoverOMPProjectPerformsRequestsAndOnboarding(t *testing.T) {
	var mu sync.Mutex
	calls := make([]ompTestHTTPCall, 0, 5)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer access-token" {
			t.Errorf("authorization header: got %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("content type: got %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != ompCloudCodeUserAgent {
			t.Errorf("user agent: got %q", got)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		request := map[string]any{}
		if len(body) > 0 {
			if err := json.Unmarshal(body, &request); err != nil {
				t.Errorf("decode request body: %v", err)
			}
		}
		mu.Lock()
		calls = append(calls, ompTestHTTPCall{Method: r.Method, Path: r.URL.Path, Body: request})
		callNumber := len(calls)
		mu.Unlock()

		switch callNumber {
		case 1:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"allowedTiers":            []map[string]any{{"id": ompFreeTierID}},
				"currentTier":             nil,
				"cloudaicompanionProject": "seed-project",
			})
		case 2:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"allowedTiers":            []map[string]any{{"id": ompFreeTierID}},
				"paidTier":                map[string]any{},
				"currentTier":             nil,
				"cloudaicompanionProject": "seed-project",
			})
		case 3:
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "operations/onboard", "done": false})
		case 4:
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "operations/onboard", "done": true, "response": map[string]any{}})
		case 5:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"allowedTiers":            []map[string]any{{"id": ompFreeTierID}},
				"paidTier":                map[string]any{},
				"currentTier":             map[string]any{"id": ompFreeTierID},
				"cloudaicompanionProject": "final-project",
			})
		default:
			http.Error(w, "too many requests", http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	oldBase, oldClient, oldTimeout, oldPoll := OMPProjectDiscoveryBaseURL, OMPProjectDiscoveryHTTPClient, OMPProjectDiscoveryTimeout, OMPProjectDiscoveryPollInterval
	OMPProjectDiscoveryBaseURL = server.URL
	OMPProjectDiscoveryHTTPClient = server.Client()
	OMPProjectDiscoveryTimeout = time.Second
	OMPProjectDiscoveryPollInterval = time.Millisecond
	t.Cleanup(func() {
		OMPProjectDiscoveryBaseURL, OMPProjectDiscoveryHTTPClient, OMPProjectDiscoveryTimeout, OMPProjectDiscoveryPollInterval = oldBase, oldClient, oldTimeout, oldPoll
	})

	project, err := discoverOMPProject(" access-token ")
	if err != nil {
		t.Fatalf("discover OMP project: %v", err)
	}
	if project != "final-project" {
		t.Fatalf("discovered project: got %q", project)
	}
	mu.Lock()
	gotCalls := append([]ompTestHTTPCall(nil), calls...)
	mu.Unlock()
	if len(gotCalls) != 5 {
		t.Fatalf("discovery request count: got %d, want 5", len(gotCalls))
	}
	if gotCalls[0].Path != "/v1internal:loadCodeAssist" || gotCalls[1].Body["cloudaicompanionProject"] != "seed-project" || gotCalls[2].Path != "/v1internal:onboardUser" || gotCalls[2].Body["tierId"] != ompFreeTierID || gotCalls[3].Path != "/v1internal/operations/onboard" || gotCalls[4].Path != "/v1internal:loadCodeAssist" {
		t.Fatalf("unexpected discovery sequence: %#v", gotCalls)
	}
	metadata, ok := gotCalls[0].Body["metadata"].(map[string]any)
	if !ok || metadata["ideType"] != "ANTIGRAVITY" {
		t.Fatalf("initial load metadata mismatch: %#v", gotCalls[0].Body)
	}
}

func TestDiscoverOMPProjectSkipsReloadWhenAlreadyOnboarded(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost || r.URL.Path != "/v1internal:loadCodeAssist" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewEncoder(w).Encode(map[string]any{
			"currentTier":             map[string]any{"id": ompFreeTierID},
			"ineligibleTiers":         []map[string]any{{"tierId": ompFreeTierID, "reasonMessage": "should not block", "validationUrl": "https://example.test/nope"}},
			"paidTier":                map[string]any{},
			"cloudaicompanionProject": "existing-project",
		}); err != nil {
			t.Errorf("write existing project response: %v", err)
		}
	}))
	defer server.Close()
	oldBase, oldClient, oldTimeout := OMPProjectDiscoveryBaseURL, OMPProjectDiscoveryHTTPClient, OMPProjectDiscoveryTimeout
	OMPProjectDiscoveryBaseURL = server.URL
	OMPProjectDiscoveryHTTPClient = server.Client()
	OMPProjectDiscoveryTimeout = time.Second
	t.Cleanup(func() {
		OMPProjectDiscoveryBaseURL, OMPProjectDiscoveryHTTPClient, OMPProjectDiscoveryTimeout = oldBase, oldClient, oldTimeout
	})

	project, err := discoverOMPProject("access-token")
	if err != nil || project != "existing-project" {
		t.Fatalf("existing OMP project: project=%q err=%v", project, err)
	}
	if calls != 1 {
		t.Fatalf("already-onboarded discovery request count: got %d, want 1", calls)
	}
}

func TestDiscoverOMPProjectFailsClosedOnUnknownFreeTier(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1internal:loadCodeAssist" {
			http.Error(w, "unexpected", http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"currentTier":     nil,
			"ineligibleTiers": []map[string]any{{"tierId": ompFreeTierID, "reasonMessage": "billing required", "validationUrl": "https://example.test/verify"}},
		})
	}))
	defer server.Close()
	oldBase, oldClient, oldTimeout := OMPProjectDiscoveryBaseURL, OMPProjectDiscoveryHTTPClient, OMPProjectDiscoveryTimeout
	OMPProjectDiscoveryBaseURL = server.URL
	OMPProjectDiscoveryHTTPClient = server.Client()
	OMPProjectDiscoveryTimeout = time.Second
	t.Cleanup(func() {
		OMPProjectDiscoveryBaseURL, OMPProjectDiscoveryHTTPClient, OMPProjectDiscoveryTimeout = oldBase, oldClient, oldTimeout
	})

	if _, err := discoverOMPProject("access-token"); err == nil || !strings.Contains(err.Error(), "billing required") || !strings.Contains(err.Error(), "https://example.test/verify") {
		t.Fatalf("ineligible free tier error: %v", err)
	}
}
func TestOMPPollOnboardPropagatesHTTPAndJSONErrors(t *testing.T) {
	jsonError := map[string]json.RawMessage{
		"name":  json.RawMessage(`"operations/failed"`),
		"done":  json.RawMessage(`false`),
		"error": json.RawMessage(`{"code":7,"message":"quota denied"}`),
	}
	if err := ompPollOnboard(context.Background(), nil, "", nil, jsonError); err == nil || !strings.Contains(err.Error(), "7: quota denied") {
		t.Fatalf("operation JSON error: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "poll denied", http.StatusBadGateway)
	}))
	defer server.Close()
	oldPoll := OMPProjectDiscoveryPollInterval
	OMPProjectDiscoveryPollInterval = time.Millisecond
	t.Cleanup(func() { OMPProjectDiscoveryPollInterval = oldPoll })
	operation := map[string]json.RawMessage{
		"name": json.RawMessage(`"operations/poll"`),
		"done": json.RawMessage(`false`),
	}
	if err := ompPollOnboard(context.Background(), server.Client(), server.URL, map[string]string{}, operation); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("poll HTTP error: %v", err)
	}
}

func TestDiscoverOMPProjectPropagatesHTTPErrorAndTimesOut(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1internal:loadCodeAssist" {
			http.Error(w, "no access", http.StatusForbidden)
			return
		}
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	oldBase, oldClient, oldTimeout, oldPoll := OMPProjectDiscoveryBaseURL, OMPProjectDiscoveryHTTPClient, OMPProjectDiscoveryTimeout, OMPProjectDiscoveryPollInterval
	OMPProjectDiscoveryBaseURL = server.URL
	OMPProjectDiscoveryHTTPClient = server.Client()
	OMPProjectDiscoveryTimeout = time.Second
	OMPProjectDiscoveryPollInterval = time.Millisecond
	if _, err := discoverOMPProject("access-token"); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("HTTP discovery error was not propagated: %v", err)
	}
	server.Close()
	OMPProjectDiscoveryBaseURL, OMPProjectDiscoveryHTTPClient, OMPProjectDiscoveryTimeout, OMPProjectDiscoveryPollInterval = oldBase, oldClient, oldTimeout, oldPoll

	var pollCount int
	timeoutServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1internal:loadCodeAssist":
			if err := json.NewEncoder(w).Encode(map[string]any{"allowedTiers": []map[string]any{{"id": ompFreeTierID}}, "currentTier": nil}); err != nil {
				t.Errorf("write timeout load response: %v", err)
			}
		case "/v1internal:onboardUser":
			if err := json.NewEncoder(w).Encode(map[string]any{"name": "operations/never", "done": false}); err != nil {
				t.Errorf("write timeout onboard response: %v", err)
			}
		default:
			pollCount++
			if err := json.NewEncoder(w).Encode(map[string]any{"name": "operations/never", "done": false}); err != nil {
				t.Errorf("write timeout poll response: %v", err)
			}
		}
	}))
	defer timeoutServer.Close()
	OMPProjectDiscoveryBaseURL = timeoutServer.URL
	OMPProjectDiscoveryHTTPClient = timeoutServer.Client()
	OMPProjectDiscoveryTimeout = 20 * time.Millisecond
	OMPProjectDiscoveryPollInterval = time.Millisecond
	t.Cleanup(func() {
		OMPProjectDiscoveryBaseURL, OMPProjectDiscoveryHTTPClient, OMPProjectDiscoveryTimeout, OMPProjectDiscoveryPollInterval = oldBase, oldClient, oldTimeout, oldPoll
	})
	if _, err := discoverOMPProject("access-token"); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("discovery timeout error: %v (polls=%d)", err, pollCount)
	}
}

func TestDeleteOMPAuthAccountIsProviderScoped(t *testing.T) {
	path := newOMPTestDB(t)
	setOMPTestPathEnv(t, path)
	insertOMPTestRow(t, path, 1, ompProvider, ompCredentialType, map[string]any{"access": "a", "email": "User@example.com"}, "", "email:user@example.com")
	insertOMPTestRow(t, path, 2, ompProvider, "api-key", map[string]any{"access": "a2", "email": "user@example.com"}, "", "email:user@example.com")
	insertOMPTestRow(t, path, 3, ompProvider, ompCredentialType, map[string]any{"access": "b", "email": "other@example.com"}, "", "email:other@example.com")
	insertOMPTestRow(t, path, 4, "other-provider", ompCredentialType, map[string]any{"access": "unrelated", "email": "user@example.com"}, "", "other:4")
	putOMPTestCache(t, path, "session:sticky:google-antigravity:one", `{"credentialId":1}`)
	putOMPTestCache(t, path, "session:sticky:google-antigravity:two", `{"credentialId":2}`)
	putOMPTestCache(t, path, "session:sticky:google-antigravity:other", `{"credentialId":3}`)
	putOMPTestCache(t, path, "session:sticky:other:unrelated", `{"credentialId":4}`)

	if err := DeleteOMPAuthAccount(&TokenFile{Email: " USER@EXAMPLE.COM "}); err != nil {
		t.Fatalf("delete OMP account: %v", err)
	}
	rows := readOMPTestRows(t, path)
	if len(rows) != 2 || ompTestRowByID(t, rows, 3) == nil || ompTestRowByID(t, rows, 4) == nil {
		t.Fatalf("provider-scoped delete removed wrong rows: %#v", rows)
	}
	cache := readOMPTestCache(t, path)
	for _, key := range []string{"session:sticky:google-antigravity:one", "session:sticky:google-antigravity:two"} {
		if _, ok := cache[key]; ok {
			t.Fatalf("deleted credential sticky mapping survived: %q", key)
		}
	}
	if cache["session:sticky:google-antigravity:other"] != `{"credentialId":3}` || cache["session:sticky:other:unrelated"] != `{"credentialId":4}` {
		t.Fatalf("unrelated sticky mappings changed: %#v", cache)
	}

	t.Setenv("AGQ_OMP_DB_PATH", filepath.Join(t.TempDir(), "missing.db"))
	if err := DeleteOMPAuthAccount(&TokenFile{Email: "missing@example.com"}); err != nil {
		t.Fatalf("delete missing OMP database: %v", err)
	}
}

func TestOpenOMPDatabaseUsesSecureSchemaAndSQLiteSettings(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "agent")
	path := filepath.Join(dir, "agent.db")
	db, err := openOMPDatabase(path)
	if err != nil {
		t.Fatalf("open secure OMP database: %v", err)
	}
	defer db.Close()
	if got := db.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("max open connections: got %d, want 1", got)
	}
	var journal string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatalf("read journal mode: %v", err)
	}
	if strings.ToLower(journal) != "wal" {
		t.Fatalf("journal mode: got %q, want wal", journal)
	}
	var synchronous int
	if err := db.QueryRow("PRAGMA synchronous").Scan(&synchronous); err != nil {
		t.Fatalf("read synchronous mode: %v", err)
	}
	if synchronous != 1 {
		t.Fatalf("synchronous mode: got %d, want NORMAL (1)", synchronous)
	}
	var busyTimeout int
	if err := db.QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatalf("read busy timeout: %v", err)
	}
	if busyTimeout < 5000 {
		t.Fatalf("busy timeout: got %d, want at least 5000ms", busyTimeout)
	}
	var schemaVersion int
	if err := db.QueryRow("SELECT version FROM auth_schema_version WHERE id=1").Scan(&schemaVersion); err != nil {
		t.Fatalf("read OMP schema version: %v", err)
	}
	if schemaVersion != 7 {
		t.Fatalf("OMP schema version: got %d, want 7", schemaVersion)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat OMP database: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("OMP database mode: got %o, want 600", mode)
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat OMP database directory: %v", err)
	}
	if mode := dirInfo.Mode().Perm(); mode != 0o700 {
		t.Fatalf("OMP database directory mode: got %o, want 700", mode)
	}
}
