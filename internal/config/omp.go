package config

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	ompProvider             = "google-antigravity"
	ompCredentialType       = "oauth"
	ompStickyKeyPrefix      = "session:sticky:google-antigravity:%"
	ompDefaultCloudCodeURL  = "https://daily-cloudcode-pa.googleapis.com"
	ompCloudCodeUserAgent   = "Antigravity/1.0"
	ompFreeTierID           = "free-tier"
	ompDefaultDiscoveryWait = 30 * time.Second
)

// OMPAccount is an enabled OMP credential together with the database row that
// supplied it. Token.FilePath is deliberately not used for SQLite provenance;
// DBPath is the exact source database path.
type OMPAccount struct {
	CredentialID int64
	DBPath       string
	ProjectID    string
	Token        TokenFile
}

// OMPProjectDiscoveryBaseURL is the Cloud Code Assist endpoint used when a
// newly imported credential has no projectId. Tests may point it at an
// httptest server.
var OMPProjectDiscoveryBaseURL = ompDefaultCloudCodeURL

// OMPProjectDiscoveryHTTPClient is used for project discovery. A caller may
// replace it with a client using a custom transport for tests.
var OMPProjectDiscoveryHTTPClient = &http.Client{}

// OMPProjectDiscoveryTimeout bounds the complete load/onboard/poll/reload
// operation. The production contract is thirty seconds.
var OMPProjectDiscoveryTimeout = ompDefaultDiscoveryWait

// OMPProjectDiscoveryPollInterval is the delay between operation polls.
var OMPProjectDiscoveryPollInterval = time.Second

// ompAgentDbCandidates constructs all active-path candidates without opening a
// database. Existing XDG candidates are preferred by ompAgentDbPath.
func ompAgentDbCandidates() []string {
	if path := ompCleanPath(os.Getenv("AGQ_OMP_DB_PATH")); path != "" {
		return []string{path}
	}
	if dir := ompCleanPath(os.Getenv("PI_CODING_AGENT_DIR")); dir != "" {
		return []string{filepath.Join(dir, "agent.db")}
	}

	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil
	}

	configDir := strings.TrimSpace(os.Getenv("PI_CONFIG_DIR"))
	if configDir == "" {
		configDir = ".omp"
	}
	profile := strings.TrimSpace(os.Getenv("OMP_PROFILE"))
	if profile == "" {
		profile = strings.TrimSpace(os.Getenv("PI_PROFILE"))
	}

	var homePath, xdgPath string
	if profile != "" && profile != "default" {
		homePath = filepath.Join(home, configDir, "profiles", profile, "agent", "agent.db")
		if xdgData := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdgData != "" {
			xdgPath = filepath.Join(xdgData, "omp", "profiles", profile, "agent", "agent.db")
		}
	} else {
		homePath = filepath.Join(home, configDir, "agent", "agent.db")
		if xdgData := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdgData != "" {
			xdgPath = filepath.Join(xdgData, "omp", "agent", "agent.db")
		}
	}

	candidates := make([]string, 0, 2)
	if xdgPath != "" {
		candidates = append(candidates, xdgPath)
	}
	candidates = append(candidates, homePath)
	return ompUniqueStrings(candidates)
}

// ompAgentDbPath resolves the active OMP database. Existing XDG candidates
// win over the home fallback, matching OMP's platform data-directory layout.
func ompAgentDbPath() string {
	candidates := ompAgentDbCandidates()
	if len(candidates) == 0 {
		return ""
	}
	for _, path := range candidates {
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return candidates[len(candidates)-1]
}

// ompAgentDbPaths is a one-item active-path enumeration kept for callers that
// scan target databases like CQ does. It never opens SQLite.
func ompAgentDbPaths() []string {
	path := ompAgentDbPath()
	if path == "" {
		return nil
	}
	return []string{path}
}

// OMPAgentDBPath returns the active OMP database path.
func OMPAgentDBPath() string { return ompAgentDbPath() }

// OMPAgentDBPaths returns the active OMP database as a one-item enumeration.
func OMPAgentDBPaths() []string { return ompAgentDbPaths() }

// OMPAgentDBCandidates returns all path candidates in resolver precedence
// order. It performs no database I/O.
func OMPAgentDBCandidates() []string { return ompAgentDbCandidates() }

// HasExistingOMPAuth reports whether the active OMP database exists.
func HasExistingOMPAuth() bool {
	path := ompAgentDbPath()
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// LoadOMPAccounts reads enabled google-antigravity rows from path. Malformed
// credential JSON and rows without an access token are skipped. The returned
// DBPath is exactly the source path supplied by the caller, and Token.FilePath
// remains empty because this source is SQLite.
func LoadOMPAccounts(path string) ([]*OMPAccount, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("OMP agent.db path is empty")
	}
	rows, err := readOMPRows(path)
	if err != nil {
		return nil, err
	}
	accounts := make([]*OMPAccount, 0, len(rows))
	for _, row := range rows {
		if row.Provider != ompProvider || row.CredentialType != ompCredentialType || !ompRowEnabled(row) || row.Payload == nil {
			continue
		}
		access := strings.TrimSpace(ompString(row.Payload["access"]))
		if access == "" {
			continue
		}
		email, validIdentity := ompRowEmail(row)
		if !validIdentity {
			continue
		}
		payloadEmail := strings.TrimSpace(ompString(row.Payload["email"]))
		if payloadEmail == "" {
			payloadEmail = email
		}
		account := &OMPAccount{
			CredentialID: row.ID,
			DBPath:       path,
			ProjectID:    strings.TrimSpace(ompString(row.Payload["projectId"])),
			Token: TokenFile{
				AccessToken:  access,
				RefreshToken: strings.TrimSpace(ompString(row.Payload["refresh"])),
				Email:        payloadEmail,
				Key:          strings.TrimSpace(row.IdentityKey),
			},
		}
		if expires, ok := ompEpochMillis(row.Payload["expires"]); ok {
			account.Token.Expired = time.UnixMilli(expires).UTC().Format(time.RFC3339Nano)
		}
		accounts = append(accounts, account)
	}
	return accounts, nil
}

// ApplyAccountToOMP exclusively selects account in the active profile. It
// preserves the selected row's ID, projectId, and unknown payload fields, and
// removes every other google-antigravity row in one transaction.
func ApplyAccountToOMP(account *TokenFile) (string, error) {
	if err := validateOMPToken(account); err != nil {
		return "", err
	}
	path := ompAgentDbPath()
	if path == "" {
		return "", fmt.Errorf("OMP agent.db path is unknown")
	}

	rows, err := readOMPRows(path)
	if err != nil {
		return "", err
	}
	matching := findOMPRowByEmailOAuth(rows, normalizeOMPEmail(account.Email), false)
	projectID := ""
	if matching != nil {
		projectID = strings.TrimSpace(ompString(matching.Payload["projectId"]))
	}
	if projectID == "" {
		projectID, err = discoverOMPProject(account.AccessToken)
		if err != nil {
			return "", err
		}
	}
	if projectID == "" {
		return "", fmt.Errorf("OMP projectId is empty")
	}

	db, err := openOMPDatabase(path)
	if err != nil {
		return "", err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return "", fmt.Errorf("failed to begin OMP transaction: %w", err)
	}
	defer tx.Rollback()

	rowID, err := upsertOMPRow(tx, account, projectID, time.Now().UnixMilli())
	if err != nil {
		return "", err
	}
	rows, err = queryOMPRows(tx)
	if err != nil {
		return "", fmt.Errorf("failed to inspect OMP credentials in %s: %w", path, err)
	}
	obsoleteIDs := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.Provider == ompProvider && row.ID != rowID {
			obsoleteIDs = append(obsoleteIDs, row.ID)
		}
	}
	if err := deleteOMPStickyForIDs(tx, obsoleteIDs); err != nil {
		return "", err
	}
	if err := deleteOMPProviderRowsExcept(tx, rowID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("failed to commit OMP account update in %s: %w", path, err)
	}
	return path, nil
}

// RefreshOMPAccountIfActive refreshes an existing active-profile row without
// changing pool membership or sticky cache entries.
func RefreshOMPAccountIfActive(account *TokenFile) (bool, error) {
	return RefreshOMPAccountInDatabase(account, ompAgentDbPath())
}

// RefreshOMPAccountInDatabase refreshes an existing row in the explicitly
// supplied OMP database. The path is typed provenance, never TokenFile.FilePath.
func RefreshOMPAccountInDatabase(account *TokenFile, dbPath string) (bool, error) {
	if err := validateOMPRefreshToken(account); err != nil {
		return false, err
	}
	if strings.TrimSpace(dbPath) == "" {
		return false, fmt.Errorf("OMP agent.db path is empty")
	}
	rows, err := readOMPRows(dbPath)
	if err != nil {
		return false, err
	}
	explicitEmail := normalizeOMPEmail(account.Email)
	var matching *ompRow
	if explicitEmail != "" {
		matching = findOMPRowByEmailOAuth(rows, explicitEmail, true)
	} else if refresh := strings.TrimSpace(account.RefreshToken); refresh != "" {
		matching = findOMPRowByRefresh(rows, refresh, true)
	} else {
		matching = findOMPRowByAccess(rows, strings.TrimSpace(account.AccessToken), true)
	}
	if matching == nil {
		return false, nil
	}
	projectID := strings.TrimSpace(ompString(matching.Payload["projectId"]))
	if projectID == "" {
		return false, fmt.Errorf("existing OMP credential %d has blank projectId", matching.ID)
	}

	db, err := openOMPSQLite(dbPath)
	if err != nil {
		return false, fmt.Errorf("failed to open OMP database %s: %w", dbPath, err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return false, fmt.Errorf("failed to begin OMP refresh transaction: %w", err)
	}
	defer tx.Rollback()
	rows, err = queryOMPRows(tx)
	if err != nil {
		return false, fmt.Errorf("failed to inspect OMP credentials in %s: %w", dbPath, err)
	}
	if explicitEmail != "" {
		matching = findOMPRowByEmailOAuth(rows, explicitEmail, true)
	} else if refresh := strings.TrimSpace(account.RefreshToken); refresh != "" {
		matching = findOMPRowByRefresh(rows, refresh, true)
	} else {
		matching = findOMPRowByAccess(rows, strings.TrimSpace(account.AccessToken), true)
	}
	if matching == nil {
		return false, nil
	}
	if _, err := updateOMPRow(tx, matching, account, projectID, time.Now().UnixMilli()); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("failed to commit OMP refresh in %s: %w", dbPath, err)
	}
	return true, nil
}

// refreshOMPAccountInDatabase is the private spelling for package-local users.
func refreshOMPAccountInDatabase(account *TokenFile, dbPath string) (bool, error) {
	return RefreshOMPAccountInDatabase(account, dbPath)
}

// RestoreAccountsToOMP mirrors the supplied canonical token pool into the
// active profile. Validation, project discovery, and deduplication happen
// before the mutation transaction starts.
func RestoreAccountsToOMP(accounts []*TokenFile) (count int, path string, err error) {
	if len(accounts) == 0 {
		return 0, "", fmt.Errorf("cannot restore empty OMP account pool")
	}
	unique, err := dedupeOMPAccounts(accounts)
	if err != nil {
		return 0, "", err
	}
	if len(unique) == 0 {
		return 0, "", fmt.Errorf("cannot restore empty OMP account pool")
	}
	path = ompAgentDbPath()
	if path == "" {
		return 0, "", fmt.Errorf("OMP agent.db path is unknown")
	}

	existingRows, err := readOMPRows(path)
	if err != nil {
		return 0, path, err
	}
	projects := make(map[string]string, len(unique))
	for _, account := range unique {
		email := normalizeOMPEmail(account.Email)
		if row := findOMPRowByEmailOAuth(existingRows, email, false); row != nil {
			projects[email] = strings.TrimSpace(ompString(row.Payload["projectId"]))
		}
		if projects[email] == "" {
			projects[email], err = discoverOMPProject(account.AccessToken)
			if err != nil {
				return 0, path, err
			}
		}
		if strings.TrimSpace(projects[email]) == "" {
			return 0, path, fmt.Errorf("OMP projectId is empty for %s", email)
		}
	}

	db, err := openOMPDatabase(path)
	if err != nil {
		return 0, path, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return 0, path, fmt.Errorf("failed to begin OMP restore transaction: %w", err)
	}
	defer tx.Rollback()
	for _, account := range unique {
		projectID := projects[normalizeOMPEmail(account.Email)]
		rowID, upsertErr := upsertOMPRow(tx, account, projectID, time.Now().UnixMilli())
		if upsertErr != nil {
			return 0, path, upsertErr
		}
		_ = rowID
	}
	rows, err := queryOMPRows(tx)
	if err != nil {
		return 0, path, fmt.Errorf("failed to inspect restored OMP credentials in %s: %w", path, err)
	}
	keepIDs := make([]int64, 0, len(unique))
	for _, account := range unique {
		row := findOMPRowByEmailOAuth(rows, normalizeOMPEmail(account.Email), false)
		if row == nil {
			return 0, path, fmt.Errorf("restored OMP credential disappeared for %s", account.Email)
		}
		keepIDs = append(keepIDs, row.ID)
	}
	keep := make(map[int64]struct{}, len(keepIDs))
	for _, id := range keepIDs {
		keep[id] = struct{}{}
	}
	obsoleteIDs := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.Provider == ompProvider {
			if _, ok := keep[row.ID]; !ok {
				obsoleteIDs = append(obsoleteIDs, row.ID)
			}
		}
	}
	if err := deleteOMPStickyForIDs(tx, obsoleteIDs); err != nil {
		return 0, path, err
	}
	if err := deleteOMPProviderRowsExcept(tx, keepIDs...); err != nil {
		return 0, path, err
	}
	if err := tx.Commit(); err != nil {
		return 0, path, fmt.Errorf("failed to commit OMP restore in %s: %w", path, err)
	}
	return len(unique), path, nil
}

// DeleteOMPAuthAccount removes all matching google-antigravity rows and only
// sticky cache entries that point at those row IDs.
func DeleteOMPAuthAccount(account *TokenFile) error {
	if account == nil {
		return nil
	}
	email := normalizeOMPEmail(account.Email)
	if email == "" {
		return nil
	}
	path := ompAgentDbPath()
	if path == "" {
		return nil
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("failed to stat OMP database %s: %w", path, err)
	}
	db, err := openOMPSQLite(path)
	if err != nil {
		return fmt.Errorf("failed to open OMP database %s: %w", path, err)
	}
	defer db.Close()
	var exists int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='auth_credentials'").Scan(&exists); err != nil {
		return fmt.Errorf("failed to inspect OMP schema in %s: %w", path, err)
	}
	if exists == 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin OMP delete transaction: %w", err)
	}
	defer tx.Rollback()
	rows, err := queryOMPRows(tx)
	if err != nil {
		return fmt.Errorf("failed to inspect OMP credentials in %s: %w", path, err)
	}
	ids := make([]int64, 0)
	for _, row := range rows {
		if row.Provider == ompProvider && ompRowMatchesEmail(row, email) {
			ids = append(ids, row.ID)
		}
	}
	if err := deleteOMPStickyForIDs(tx, ids); err != nil {
		return err
	}
	if err := deleteOMPIDs(tx, ids); err != nil {
		return fmt.Errorf("failed to delete OMP credentials in %s: %w", path, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit OMP delete in %s: %w", path, err)
	}
	return nil
}

type ompRow struct {
	ID             int64
	Provider       string
	CredentialType string
	Payload        map[string]any
	IdentityKey    string
	DisabledCause  string
}

func ompRowEnabled(row *ompRow) bool {
	return row != nil && strings.TrimSpace(row.DisabledCause) == ""
}

func ompRowMatchesEmail(row *ompRow, email string) bool {
	if row == nil || row.Provider != ompProvider {
		return false
	}
	email = normalizeOMPEmail(email)
	if email == "" {
		return false
	}
	rowEmail, validIdentity := ompRowEmail(row)
	return validIdentity && rowEmail == email
}

func ompRowEmail(row *ompRow) (string, bool) {
	if row == nil {
		return "", false
	}
	payloadEmail := normalizeOMPEmail(ompString(row.Payload["email"]))
	identityEmail := ompIdentityEmail(row.IdentityKey)
	if payloadEmail != "" && identityEmail != "" && payloadEmail != identityEmail {
		return "", false
	}
	if payloadEmail != "" {
		return payloadEmail, true
	}
	return identityEmail, true
}

func ompIdentityEmail(identity string) string {
	prefix, value, ok := strings.Cut(strings.TrimSpace(identity), ":")
	if !ok || !strings.EqualFold(strings.TrimSpace(prefix), "email") {
		return ""
	}
	return normalizeOMPEmail(value)
}

func findOMPRowByEmailOAuth(rows []*ompRow, email string, enabledOnly bool) *ompRow {
	if email == "" {
		return nil
	}
	email = normalizeOMPEmail(email)
	for _, row := range rows {
		if row.Provider != ompProvider || row.CredentialType != ompCredentialType || (enabledOnly && !ompRowEnabled(row)) {
			continue
		}
		if ompRowMatchesEmail(row, email) {
			return row
		}
	}
	return nil
}

func findOMPRowByRefresh(rows []*ompRow, refresh string, enabledOnly bool) *ompRow {
	refresh = strings.TrimSpace(refresh)
	if refresh == "" {
		return nil
	}
	for _, row := range rows {
		if row.Provider != ompProvider || row.CredentialType != ompCredentialType || (enabledOnly && !ompRowEnabled(row)) {
			continue
		}
		if _, validIdentity := ompRowEmail(row); !validIdentity {
			continue
		}
		if strings.TrimSpace(ompString(row.Payload["refresh"])) == refresh {
			return row
		}
	}
	return nil
}

func findOMPRowByAccess(rows []*ompRow, access string, enabledOnly bool) *ompRow {
	access = strings.TrimSpace(access)
	if access == "" {
		return nil
	}
	for _, row := range rows {
		if row.Provider != ompProvider || row.CredentialType != ompCredentialType || (enabledOnly && !ompRowEnabled(row)) {
			continue
		}
		if _, validIdentity := ompRowEmail(row); !validIdentity {
			continue
		}
		if strings.TrimSpace(ompString(row.Payload["access"])) == access {
			return row
		}
	}
	return nil
}

func readOMPRows(path string) ([]*ompRow, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to stat OMP database %s: %w", path, err)
	}
	db, err := openOMPSQLite(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open OMP database %s: %w", path, err)
	}
	defer db.Close()
	var exists int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='auth_credentials'").Scan(&exists); err != nil {
		return nil, fmt.Errorf("failed to inspect OMP schema in %s: %w", path, err)
	}
	if exists == 0 {
		return nil, nil
	}
	rows, err := queryOMPRows(db)
	if err != nil {
		return nil, fmt.Errorf("failed to query OMP credentials in %s: %w", path, err)
	}
	return rows, nil
}

func queryOMPRows(q interface {
	Query(string, ...any) (*sql.Rows, error)
}) ([]*ompRow, error) {
	dbRows, err := q.Query(`SELECT id, provider, credential_type, data, disabled_cause, identity_key
		FROM auth_credentials ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer dbRows.Close()
	result := make([]*ompRow, 0)
	for dbRows.Next() {
		var row ompRow
		var data string
		var disabled, identity sql.NullString
		if err := dbRows.Scan(&row.ID, &row.Provider, &row.CredentialType, &data, &disabled, &identity); err != nil {
			return nil, err
		}
		if disabled.Valid {
			row.DisabledCause = disabled.String
		}
		if identity.Valid {
			row.IdentityKey = identity.String
		}
		if err := json.Unmarshal([]byte(data), &row.Payload); err != nil {
			row.Payload = nil
		}
		result = append(result, &row)
	}
	if err := dbRows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func upsertOMPRow(tx *sql.Tx, account *TokenFile, projectID string, nowMillis int64) (int64, error) {
	email := normalizeOMPEmail(account.Email)
	if strings.TrimSpace(projectID) == "" {
		return 0, fmt.Errorf("OMP projectId is empty")
	}
	rows, err := queryOMPRows(tx)
	if err != nil {
		return 0, fmt.Errorf("failed to find OMP credential: %w", err)
	}
	existing := findOMPRowByEmailOAuth(rows, email, false)
	if existing != nil {
		if existingProject := strings.TrimSpace(ompString(existing.Payload["projectId"])); existingProject != "" {
			projectID = existingProject
		}
		return updateOMPRow(tx, existing, account, projectID, nowMillis)
	}
	payload := buildOMPPayload(nil, account, projectID, false, nowMillis)
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("failed to marshal OMP credential: %w", err)
	}
	var id int64
	if err := tx.QueryRow(`INSERT INTO auth_credentials
		(provider, credential_type, data, disabled_cause, identity_key)
		VALUES (?, ?, ?, NULL, ?) RETURNING id`, ompProvider, ompCredentialType, string(data), "email:"+email).Scan(&id); err != nil {
		return 0, fmt.Errorf("failed to insert OMP credential: %w", err)
	}
	return id, nil
}

func updateOMPRow(tx *sql.Tx, existing *ompRow, account *TokenFile, projectID string, nowMillis int64) (int64, error) {
	if strings.TrimSpace(projectID) == "" {
		return 0, fmt.Errorf("OMP projectId is empty")
	}
	payload := buildOMPPayload(existing.Payload, account, projectID, true, nowMillis)
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("failed to marshal OMP credential: %w", err)
	}
	email := normalizeOMPEmail(strings.TrimSpace(ompString(payload["email"])))
	if email == "" {
		email = ompIdentityEmail(existing.IdentityKey)
	}
	if email == "" {
		return 0, fmt.Errorf("OMP credential %d has no email identity", existing.ID)
	}
	if _, err := tx.Exec(`UPDATE auth_credentials
		SET provider = ?, credential_type = ?, data = ?, disabled_cause = NULL,
		identity_key = ?, updated_at = CAST(strftime('%s','now') AS INTEGER)
		WHERE id = ?`, ompProvider, ompCredentialType, string(data), "email:"+email, existing.ID); err != nil {
		return 0, fmt.Errorf("failed to update OMP credential %d: %w", existing.ID, err)
	}
	return existing.ID, nil
}

func buildOMPPayload(existing map[string]any, account *TokenFile, projectID string, preserve bool, nowMillis int64) map[string]any {
	payload := make(map[string]any, len(existing)+7)
	for key, value := range existing {
		payload[key] = value
	}
	payload["access"] = strings.TrimSpace(account.AccessToken)
	if refresh := strings.TrimSpace(account.RefreshToken); refresh != "" || !preserve {
		payload["refresh"] = refresh
	} else if _, ok := payload["refresh"]; !ok {
		payload["refresh"] = ""
	}
	if email := strings.TrimSpace(account.Email); email != "" || !preserve {
		payload["email"] = email
	} else if _, ok := payload["email"]; !ok {
		payload["email"] = ""
	}
	if expiry := strings.TrimSpace(account.Expired); expiry != "" {
		if parsed, err := time.Parse(time.RFC3339, expiry); err == nil {
			payload["expires"] = parsed.UnixMilli()
		}
	} else if _, ok := payload["expires"]; !ok {
		payload["expires"] = int64(0)
	}
	payload["authorizedAt"] = nowMillis
	payload["projectId"] = strings.TrimSpace(projectID)
	return payload
}

func deleteOMPProviderRowsExcept(tx *sql.Tx, keepIDs ...int64) error {
	rows, err := queryOMPRows(tx)
	if err != nil {
		return fmt.Errorf("failed to inspect OMP rows for cleanup: %w", err)
	}
	keep := make(map[int64]struct{}, len(keepIDs))
	for _, id := range keepIDs {
		keep[id] = struct{}{}
	}
	obsolete := make([]int64, 0)
	for _, row := range rows {
		if row.Provider != ompProvider {
			continue
		}
		if _, ok := keep[row.ID]; !ok {
			obsolete = append(obsolete, row.ID)
		}
	}
	if err := deleteOMPIDs(tx, obsolete); err != nil {
		return fmt.Errorf("failed to delete obsolete OMP credentials: %w", err)
	}
	return nil
}

func deleteOMPIDs(tx *sql.Tx, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	args = append([]any{ompProvider}, args...)
	_, err := tx.Exec("DELETE FROM auth_credentials WHERE provider = ? AND id IN ("+strings.Join(placeholders, ",")+")", args...)
	return err
}

func deleteOMPStickyForIDs(tx *sql.Tx, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	var exists int
	if err := tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='cache'").Scan(&exists); err != nil {
		return fmt.Errorf("failed to inspect OMP cache table: %w", err)
	}
	if exists == 0 {
		return nil
	}
	wanted := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		wanted[id] = struct{}{}
	}
	rows, err := tx.Query("SELECT key, value FROM cache WHERE key LIKE ?", ompStickyKeyPrefix)
	if err != nil {
		return fmt.Errorf("failed to query OMP sticky cache: %w", err)
	}
	defer rows.Close()
	keys := make([]string, 0)
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return fmt.Errorf("failed to scan OMP sticky cache: %w", err)
		}
		if id, ok := ompCacheCredentialID(value); ok {
			if _, wanted := wanted[id]; wanted {
				keys = append(keys, key)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to read OMP sticky cache: %w", err)
	}
	for _, key := range keys {
		if _, err := tx.Exec("DELETE FROM cache WHERE key = ?", key); err != nil {
			return fmt.Errorf("failed to delete OMP sticky cache %q: %w", key, err)
		}
	}
	return nil
}

func ompCacheCredentialID(value string) (int64, bool) {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(value), &payload); err != nil {
		return 0, false
	}
	raw, ok := payload["credentialId"]
	if !ok {
		return 0, false
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		id, err := strconv.ParseInt(string(number), 10, 64)
		return id, err == nil
	}
	var stringID string
	if err := json.Unmarshal(raw, &stringID); err != nil {
		return 0, false
	}
	id, err := strconv.ParseInt(strings.TrimSpace(stringID), 10, 64)
	return id, err == nil
}

func dedupeOMPAccounts(accounts []*TokenFile) ([]*TokenFile, error) {
	unique := make([]*TokenFile, 0, len(accounts))
	byEmail := make(map[string]int, len(accounts))
	for index, account := range accounts {
		if err := validateOMPToken(account); err != nil {
			return nil, fmt.Errorf("account %d: %w", index+1, err)
		}
		email := normalizeOMPEmail(account.Email)
		if existingIndex, ok := byEmail[email]; ok {
			current := unique[existingIndex]
			currentExpiry, currentOK := ompTokenExpiry(current)
			incomingExpiry, incomingOK := ompTokenExpiry(account)
			if (!currentOK && incomingOK) || (currentOK && incomingOK && incomingExpiry.After(currentExpiry)) {
				unique[existingIndex] = account
			}
			continue
		}
		byEmail[email] = len(unique)
		unique = append(unique, account)
	}
	return unique, nil
}

func validateOMPToken(account *TokenFile) error {
	if account == nil {
		return fmt.Errorf("OMP account is nil")
	}
	if strings.TrimSpace(account.AccessToken) == "" {
		return fmt.Errorf("OMP account access token is empty")
	}
	if normalizeOMPEmail(account.Email) == "" {
		return fmt.Errorf("OMP account email is empty")
	}
	return validateOMPExpiry(account)
}

func validateOMPRefreshToken(account *TokenFile) error {
	if account == nil {
		return fmt.Errorf("OMP account is nil")
	}
	if strings.TrimSpace(account.AccessToken) == "" {
		return fmt.Errorf("OMP account access token is empty")
	}
	return validateOMPExpiry(account)
}

func validateOMPExpiry(account *TokenFile) error {
	if strings.TrimSpace(account.Expired) == "" {
		return nil
	}
	if _, err := time.Parse(time.RFC3339, strings.TrimSpace(account.Expired)); err != nil {
		return fmt.Errorf("OMP account expiry is invalid: %w", err)
	}
	return nil
}

func ompTokenExpiry(account *TokenFile) (time.Time, bool) {
	if account == nil || strings.TrimSpace(account.Expired) == "" {
		return time.Time{}, false
	}
	expires, err := time.Parse(time.RFC3339, strings.TrimSpace(account.Expired))
	if err != nil {
		return time.Time{}, false
	}
	return expires, true
}

func ompEpochMillis(value any) (int64, bool) {
	switch value := value.(type) {
	case int:
		return int64(value), true
	case int64:
		return value, true
	case float64:
		return int64(value), value == float64(int64(value))
	case json.Number:
		parsed, err := strconv.ParseInt(string(value), 10, 64)
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func ompString(value any) string {
	if value, ok := value.(string); ok {
		return value
	}
	return ""
}

func normalizeOMPEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func ompCleanPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "~") {
		home, err := os.UserHomeDir()
		if err == nil && strings.TrimSpace(home) != "" {
			rest := strings.TrimLeft(strings.TrimPrefix(path, "~"), "/\\")
			if rest == "" {
				path = home
			} else {
				path = filepath.Join(home, rest)
			}
		}
	}
	return filepath.Clean(path)
}

func ompUniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func openOMPDatabase(path string) (*sql.DB, error) {
	if err := ensureOMPFile(path); err != nil {
		return nil, err
	}
	db, err := openOMPSQLite(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open OMP database %s: %w", path, err)
	}
	_, err = db.Exec(`
		PRAGMA journal_mode = WAL;
		PRAGMA synchronous = NORMAL;
		CREATE TABLE IF NOT EXISTS auth_schema_version (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			version INTEGER NOT NULL
		);
		INSERT OR IGNORE INTO auth_schema_version (id, version) VALUES (1, 7);
		CREATE TABLE IF NOT EXISTS auth_credentials (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			provider TEXT NOT NULL,
			credential_type TEXT NOT NULL,
			data TEXT NOT NULL,
			disabled_cause TEXT DEFAULT NULL,
			identity_key TEXT DEFAULT NULL,
			created_at INTEGER NOT NULL DEFAULT (CAST(strftime('%s','now') AS INTEGER)),
			updated_at INTEGER NOT NULL DEFAULT (CAST(strftime('%s','now') AS INTEGER))
		);
		CREATE INDEX IF NOT EXISTS idx_auth_provider ON auth_credentials(provider);
		CREATE INDEX IF NOT EXISTS idx_auth_provider_identity ON auth_credentials(provider, identity_key) WHERE identity_key IS NOT NULL;
	`)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to initialize OMP schema in %s: %w", path, err)
	}
	return db, nil
}

func ensureOMPFile(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("OMP agent.db path is empty")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("failed to create OMP database directory %s: %w", dir, err)
	}
	if dir != "." {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("failed to secure OMP database directory %s: %w", dir, err)
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("failed to create OMP database %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("failed to close OMP database %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("failed to secure OMP database %s: %w", path, err)
	}
	return nil
}

func openOMPSQLite(path string) (*sql.DB, error) {
	dsn := path
	if strings.Contains(path, "?") {
		dsn += "&_busy_timeout=5000"
	} else {
		dsn += "?_busy_timeout=5000"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return db, nil
}

func discoverOMPProject(accessToken string) (string, error) {
	accessToken = strings.TrimSpace(accessToken)
	if accessToken == "" {
		return "", fmt.Errorf("OMP access token is empty")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(OMPProjectDiscoveryBaseURL), "/")
	if baseURL == "" {
		return "", fmt.Errorf("OMP Cloud Code Assist endpoint is empty")
	}
	client := OMPProjectDiscoveryHTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	timeout := OMPProjectDiscoveryTimeout
	if timeout <= 0 {
		timeout = ompDefaultDiscoveryWait
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	headers := map[string]string{
		"Authorization": "Bearer " + accessToken,
		"Content-Type":  "application/json",
		"User-Agent":    ompCloudCodeUserAgent,
	}
	load := func(body map[string]any) (map[string]json.RawMessage, error) {
		return ompCloudRequest(ctx, client, baseURL+"/v1internal:loadCodeAssist", http.MethodPost, headers, body)
	}

	payload, err := load(map[string]any{"metadata": map[string]string{"ideType": "ANTIGRAVITY"}})
	if err != nil {
		return "", err
	}
	payload, err = ompLoadProjectFallback(payload, load)
	if err != nil {
		return "", err
	}
	if currentTierAbsent(payload) {
		if err := ompAssertFreeTierEligible(payload); err != nil {
			return "", err
		}
		onboard, onboardErr := ompCloudRequest(ctx, client, baseURL+"/v1internal:onboardUser", http.MethodPost, headers, map[string]any{
			"tierId":   ompFreeTierID,
			"metadata": map[string]string{"ideType": "ANTIGRAVITY"},
		})
		if onboardErr != nil {
			return "", onboardErr
		}
		if err := ompPollOnboard(ctx, client, baseURL, headers, onboard); err != nil {
			return "", err
		}
		payload, err = load(map[string]any{"metadata": map[string]string{"ideType": "ANTIGRAVITY"}})
		if err != nil {
			return "", err
		}
		payload, err = ompLoadProjectFallback(payload, load)
		if err != nil {
			return "", err
		}
	}
	project := strings.TrimSpace(ompRawString(payload["cloudaicompanionProject"]))
	if project == "" {
		return "", fmt.Errorf("loadCodeAssist did not return a cloudaicompanionProject")
	}
	return project, nil
}

func ompLoadProjectFallback(payload map[string]json.RawMessage, load func(map[string]any) (map[string]json.RawMessage, error)) (map[string]json.RawMessage, error) {
	if ompRawPresent(payload, "paidTier") {
		return payload, nil
	}
	project := strings.TrimSpace(ompRawString(payload["cloudaicompanionProject"]))
	if project == "" {
		return payload, nil
	}
	return load(map[string]any{
		"cloudaicompanionProject": project,
		"metadata":                map[string]string{"ideType": "ANTIGRAVITY"},
	})
}

func ompAssertFreeTierEligible(payload map[string]json.RawMessage) error {
	var allowed []map[string]any
	if raw, ok := payload["allowedTiers"]; ok {
		if err := json.Unmarshal(raw, &allowed); err != nil {
			return fmt.Errorf("free-tier availability is unavailable")
		}
	}
	for _, tier := range allowed {
		if strings.TrimSpace(ompString(tier["id"])) == ompFreeTierID {
			return nil
		}
	}
	var ineligible []map[string]any
	if raw, ok := payload["ineligibleTiers"]; ok {
		if err := json.Unmarshal(raw, &ineligible); err != nil {
			return fmt.Errorf("free-tier availability is unavailable")
		}
	}
	for _, tier := range ineligible {
		if strings.TrimSpace(ompString(tier["tierId"])) != ompFreeTierID {
			continue
		}
		reason := strings.TrimSpace(ompString(tier["reasonMessage"]))
		validation := strings.TrimSpace(ompString(tier["validationUrl"]))
		details := make([]string, 0, 2)
		if reason != "" {
			details = append(details, reason)
		}
		if validation != "" {
			details = append(details, validation)
		}
		if len(details) > 0 {
			return fmt.Errorf("%s", strings.Join(details, "\n"))
		}
		return fmt.Errorf("free-tier is unavailable")
	}
	return fmt.Errorf("free-tier is unavailable")
}

func currentTierAbsent(payload map[string]json.RawMessage) bool {
	raw, ok := payload["currentTier"]
	return !ok || string(raw) == "null"
}

func ompRawPresent(payload map[string]json.RawMessage, key string) bool {
	raw, ok := payload[key]
	return ok && string(raw) != "null"
}

func ompRawString(raw json.RawMessage) string {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	return value
}

func ompCloudRequest(ctx context.Context, client *http.Client, endpoint, method string, headers map[string]string, body map[string]any) (map[string]json.RawMessage, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("failed to encode Cloud Code Assist request: %w", err)
		}
		reader = strings.NewReader(string(encoded))
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, fmt.Errorf("failed to create Cloud Code Assist request: %w", err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Cloud Code Assist request failed: %w", err)
	}
	defer response.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if readErr != nil {
		return nil, fmt.Errorf("failed to read Cloud Code Assist response: %w", readErr)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Cloud Code Assist request failed: %s: %s", response.Status, strings.TrimSpace(string(data)))
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("failed to decode Cloud Code Assist response: %w", err)
	}
	return payload, nil
}

func ompPollOnboard(ctx context.Context, client *http.Client, baseURL string, headers map[string]string, operation map[string]json.RawMessage) error {
	for {
		if message, ok := ompOperationError(operation); ok {
			return fmt.Errorf("onboardUser operation failed: %s", message)
		}
		done := false
		if raw, ok := operation["done"]; ok {
			_ = json.Unmarshal(raw, &done)
		}
		if done {
			if raw, ok := operation["response"]; !ok || string(raw) == "null" {
				return fmt.Errorf("onboardUser completed without a response")
			}
			return nil
		}

		name := strings.TrimSpace(ompRawString(operation["name"]))
		if name == "" {
			return fmt.Errorf("onboardUser returned an operation without a name")
		}
		interval := OMPProjectDiscoveryPollInterval
		if interval <= 0 {
			interval = time.Millisecond
		}
		if deadline, ok := ctx.Deadline(); ok {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return fmt.Errorf("onboardUser timed out after %s", OMPProjectDiscoveryTimeout)
			}
			if interval > remaining {
				interval = remaining
			}
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			if ctx.Err() == context.DeadlineExceeded {
				return fmt.Errorf("onboardUser timed out after %s: %w", OMPProjectDiscoveryTimeout, ctx.Err())
			}
			if !timer.Stop() {
				<-timer.C
			}
			return ctx.Err()
		case <-timer.C:
		}
		next, err := ompCloudRequest(ctx, client, baseURL+"/v1internal/"+strings.TrimLeft(name, "/"), http.MethodGet, headers, nil)
		if err != nil {
			if ctx.Err() == context.DeadlineExceeded {
				return fmt.Errorf("onboardUser timed out after %s: %w", OMPProjectDiscoveryTimeout, ctx.Err())
			}
			return err
		}
		operation = next
	}
}

func ompOperationError(operation map[string]json.RawMessage) (string, bool) {
	raw, ok := operation["error"]
	if !ok || string(raw) == "null" {
		return "", false
	}
	var opErr map[string]any
	if err := json.Unmarshal(raw, &opErr); err == nil {
		message := strings.TrimSpace(ompString(opErr["message"]))
		if code, ok := ompEpochMillis(opErr["code"]); ok {
			if message != "" {
				message = strconv.FormatInt(code, 10) + ": " + message
			} else {
				message = strconv.FormatInt(code, 10)
			}
		}
		if message != "" {
			return message, true
		}
	}
	var stringError string
	if err := json.Unmarshal(raw, &stringError); err == nil && strings.TrimSpace(stringError) != "" {
		return strings.TrimSpace(stringError), true
	}
	message := strings.TrimSpace(string(raw))
	if message == "" {
		message = "unknown operation error"
	}
	return message, true
}
