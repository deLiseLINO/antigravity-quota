package config

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
	_ "modernc.org/sqlite"
)

const (
	agyStateDBEnv             = "AG_STATE_DB"
	agyOAuthTokenItemKey      = "antigravityUnifiedStateSync.oauthToken"
	agyUserStatusItemKey      = "antigravityUnifiedStateSync.userStatus"
	agyAuthStatusItemKey      = "antigravityAuthStatus"
	agyOAuthTokenInfoSentinel = "oauthTokenInfoSentinelKey"
	agyUserStatusSentinel     = "userStatusSentinelKey"
	agyBusyTimeoutMS          = 5000
)

var (
	// ErrAGYStateDBNotFound indicates that the native Antigravity state database
	// is not installed at the requested path.
	ErrAGYStateDBNotFound = errors.New("native AGY state database not found")
)

// AGYCredential is the native Antigravity credential read from state.vscdb.
type AGYCredential struct {
	AccessToken  string
	RefreshToken string
	TokenType    string
	Expired      string
	Email        string
}

// ResolveAGYStateDB resolves the native Antigravity state database without
// creating files or directories.
func ResolveAGYStateDB() (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate home directory: %w", err)
	}
	return resolveAGYStateDB(os.Getenv(agyStateDBEnv), homeDir, os.Getenv("APPDATA"), runtime.GOOS)
}

// ResolveAGYStateDBFor resolves a native state database from explicit platform
// inputs. It is useful for tests and never mutates the supplied home.
func ResolveAGYStateDBFor(homeDir, goos, appData string) (string, error) {
	return resolveAGYStateDB("", homeDir, appData, goos)
}

func resolveAGYStateDB(override, homeDir, appData, goos string) (string, error) {
	if override = strings.TrimSpace(override); override != "" {
		return override, nil
	}
	homeDir = strings.TrimSpace(homeDir)
	if homeDir == "" {
		return "", errors.New("home directory is empty")
	}

	var base string
	switch goos {
	case "darwin":
		base = filepath.Join(homeDir, "Library", "Application Support")
	case "windows":
		appData = strings.TrimSpace(appData)
		if appData == "" {
			appData = filepath.Join(homeDir, "AppData", "Roaming")
		}
		base = appData
	default:
		base = filepath.Join(homeDir, ".config")
	}
	candidates := []string{
		filepath.Join(base, "Antigravity", "User", "globalStorage", "state.vscdb"),
		filepath.Join(base, "Antigravity IDE", "User", "globalStorage", "state.vscdb"),
	}
	for _, path := range candidates {
		if agyDBHasNonEmptyOAuthToken(path) {
			return path, nil
		}
	}
	for _, path := range candidates {
		if isExistingRegularFile(path) {
			return path, nil
		}
	}
	return candidates[0], nil
}

// HasExistingAGYAuth reports whether the resolved native store has a usable
// OAuth access or refresh token.
func HasExistingAGYAuth() (bool, error) {
	credential, err := LoadAGYCredential()
	if err != nil {
		return false, err
	}
	return credential != nil && (credential.AccessToken != "" || credential.RefreshToken != ""), nil
}

// LoadAGYCredential loads the selected native Antigravity credential. A nil
// credential and nil error means no state database or no OAuth token exists.
func LoadAGYCredential() (*AGYCredential, error) {
	path, err := ResolveAGYStateDB()
	if err != nil {
		return nil, err
	}
	return LoadAGYCredentialAt(path)
}

// LoadAGYCredentialAt loads a native credential from an explicit state database
// path. It does not create the path when it is absent.
func LoadAGYCredentialAt(path string) (*AGYCredential, error) {
	if !isExistingRegularFile(path) {
		return nil, nil
	}
	db, err := openAGYDB(path)
	if err != nil {
		return nil, fmt.Errorf("open AGY state database: %w", err)
	}
	defer db.Close()

	if err := validateItemTable(db); err != nil {
		return nil, err
	}
	return loadAGYCredentialDB(db)
}

// ApplyAccountToAGY applies a canonical account to the selected native
// Antigravity credential store. Missing stores are reported and never created.
func ApplyAccountToAGY(account *TokenFile) error {
	if err := validateCanonicalAccount(account); err != nil {
		return err
	}
	path, err := ResolveAGYStateDB()
	if err != nil {
		return err
	}
	return ApplyAccountToAGYAt(path, account)
}

// ApplyAccountToAGYAt applies a canonical account to an explicit native state
// database path. Missing stores are reported and never created. Account-derived
// identity caches are invalidated when their stored identity is unavailable or differs,
// so native Antigravity can refresh them.
func ApplyAccountToAGYAt(path string, account *TokenFile) error {
	if err := validateCanonicalAccount(account); err != nil {
		return err
	}
	if !isExistingRegularFile(path) {
		return fmt.Errorf("%w: %s", ErrAGYStateDBNotFound, path)
	}
	db, err := openAGYDB(path)
	if err != nil {
		return fmt.Errorf("open AGY state database: %w", err)
	}
	defer db.Close()

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin AGY state transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	if err := validateItemTable(tx); err != nil {
		return err
	}
	if err := applyAccountTx(tx, account); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit AGY state transaction: %w", err)
	}
	committed = true
	return nil
}

func validateCanonicalAccount(account *TokenFile) error {
	if account == nil {
		return errors.New("canonical account is nil")
	}
	if strings.TrimSpace(account.AccessToken) == "" {
		return errors.New("canonical account access token is empty")
	}
	return nil
}

// RefreshAGYAccountIfActive updates native AGY credentials only when they
// already identify the supplied canonical account. The bool reports whether
// an update was performed.
func RefreshAGYAccountIfActive(account *TokenFile) (bool, error) {
	if account == nil {
		return false, errors.New("canonical account is nil")
	}
	path, err := ResolveAGYStateDB()
	if err != nil {
		return false, err
	}
	return RefreshAGYAccountIfActiveAt(path, account)
}

// RefreshAGYAccountIfActiveAt refreshes an explicit native state database only
// when it already identifies the supplied canonical account.
func RefreshAGYAccountIfActiveAt(path string, account *TokenFile) (bool, error) {
	if account == nil {
		return false, errors.New("canonical account is nil")
	}
	if !isExistingRegularFile(path) {
		return false, nil
	}
	if err := validateCanonicalAccount(account); err != nil {
		return false, err
	}
	native, err := LoadAGYCredentialAt(path)
	if err != nil {
		return false, err
	}
	if native == nil || !sameAGYIdentity(native, account) {
		return false, nil
	}
	if err := ApplyAccountToAGYAt(path, account); err != nil {
		return false, err
	}
	return true, nil
}

func agyDBHasNonEmptyOAuthToken(path string) bool {
	db, err := openAGYDB(path)
	if err != nil {
		return false
	}
	defer db.Close()

	var raw any
	if err := db.QueryRow(`SELECT value FROM ItemTable WHERE key = ?`, agyOAuthTokenItemKey).Scan(&raw); err != nil {
		return false
	}
	value, err := itemValueString(raw)
	return err == nil && strings.TrimSpace(value) != ""
}

func openAGYDB(path string) (*sql.DB, error) {
	if !isExistingRegularFile(path) {
		return nil, os.ErrNotExist
	}
	dsn := (&url.URL{
		Scheme:   "file",
		Path:     path,
		RawQuery: fmt.Sprintf("mode=rw&_pragma=busy_timeout(%d)", agyBusyTimeoutMS),
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func isExistingRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

type queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func validateItemTable(q queryer) error {
	rows, err := q.Query(`PRAGMA table_info(ItemTable)`)
	if err != nil {
		return fmt.Errorf("inspect ItemTable schema: %w", err)
	}
	defer rows.Close()

	var hasKey, hasValue bool
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return fmt.Errorf("read ItemTable schema: %w", err)
		}
		switch strings.ToLower(name) {
		case "key":
			hasKey = true
		case "value":
			hasValue = true
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read ItemTable schema: %w", err)
	}
	if !hasKey || !hasValue {
		return errors.New("invalid ItemTable schema: key and value columns are required")
	}
	return nil
}

func loadAGYCredentialDB(db queryer) (*AGYCredential, error) {
	topicEncoded, found, err := readItemValue(db, agyOAuthTokenItemKey)
	if err != nil {
		return nil, err
	}
	if !found || strings.TrimSpace(topicEncoded) == "" {
		return nil, nil
	}
	topic, err := decodeBase64(topicEncoded, "Topic")
	if err != nil {
		return nil, err
	}
	infoEncoded, found, err := findOAuthTokenInfo(topic)
	if err != nil {
		return nil, err
	}
	if !found || strings.TrimSpace(infoEncoded) == "" {
		return nil, nil
	}
	info, err := decodeOAuthTokenInfo(infoEncoded)
	if err != nil {
		return nil, err
	}
	email, err := readLegacyEmail(db)
	if err != nil {
		return nil, err
	}
	if info.accessToken == "" && info.refreshToken == "" {
		return nil, nil
	}
	return &AGYCredential{
		AccessToken:  info.accessToken,
		RefreshToken: info.refreshToken,
		TokenType:    info.tokenType,
		Expired:      info.expired,
		Email:        email,
	}, nil
}

func readItemValue(q queryer, key string) (string, bool, error) {
	var raw any
	err := q.QueryRow(`SELECT value FROM ItemTable WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read ItemTable key %q: %w", key, err)
	}
	value, err := itemValueString(raw)
	if err != nil {
		return "", false, fmt.Errorf("read ItemTable key %q: %w", key, err)
	}
	return value, true, nil
}

func itemValueString(raw any) (string, error) {
	switch value := raw.(type) {
	case nil:
		return "", nil
	case string:
		return value, nil
	case []byte:
		return string(value), nil
	default:
		return "", fmt.Errorf("unsupported ItemTable value type %T", raw)
	}
}

func readLegacyEmail(q queryer) (string, error) {
	value, found, err := readItemValue(q, agyAuthStatusItemKey)
	if err != nil || !found || strings.TrimSpace(value) == "" {
		return "", err
	}
	var status map[string]any
	if err := json.Unmarshal([]byte(value), &status); err != nil {
		return "", nil
	}
	for key, raw := range status {
		if !strings.EqualFold(key, "email") {
			continue
		}
		if email, ok := raw.(string); ok {
			return strings.TrimSpace(email), nil
		}
	}
	return "", nil
}

func applyAccountTx(tx *sql.Tx, account *TokenFile) error {
	topicEncoded, found, err := readItemValue(tx, agyOAuthTokenItemKey)
	if err != nil {
		return err
	}

	var topic []byte
	if found && strings.TrimSpace(topicEncoded) != "" {
		topic, err = decodeBase64(topicEncoded, "Topic")
		if err != nil {
			return err
		}
	}
	updatedTopic, err := updateTopic(topic, account)
	if err != nil {
		return err
	}
	encodedTopic := base64.StdEncoding.EncodeToString(updatedTopic)
	if found {
		if _, err := tx.Exec(`UPDATE ItemTable SET value = ? WHERE key = ?`, encodedTopic, agyOAuthTokenItemKey); err != nil {
			return fmt.Errorf("update AGY OAuth token: %w", err)
		}
	} else if _, err := tx.Exec(`INSERT INTO ItemTable (key, value) VALUES (?, ?)`, agyOAuthTokenItemKey, encodedTopic); err != nil {
		return fmt.Errorf("insert AGY OAuth token: %w", err)
	}
	if err := updateUserStatusTx(tx, account); err != nil {
		return err
	}
	return updateAuthStatusTx(tx, account)
}

func updateUserStatusTx(tx *sql.Tx, account *TokenFile) error {
	value, found, err := readItemValue(tx, agyUserStatusItemKey)
	if err != nil {
		return err
	}
	if !found || strings.TrimSpace(value) == "" {
		return nil
	}

	topic, err := decodeBase64(value, "UserStatus Topic")
	if err != nil {
		return err
	}
	updatedTopic, changed, err := invalidateUserStatusTopic(topic, account.Email)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	encodedTopic := base64.StdEncoding.EncodeToString(updatedTopic)
	if _, err := tx.Exec(`UPDATE ItemTable SET value = ? WHERE key = ?`, encodedTopic, agyUserStatusItemKey); err != nil {
		return fmt.Errorf("update AGY user status: %w", err)
	}
	return nil
}

func invalidateUserStatusTopic(topic []byte, selectedEmail string) ([]byte, bool, error) {
	parts, err := parseWireMessage(topic)
	if err != nil {
		return nil, false, fmt.Errorf("decode UserStatus Topic protobuf: %w", err)
	}
	changed := false
	for i := range parts {
		if parts[i].number != 1 || parts[i].typ != protowire.BytesType {
			continue
		}
		entry, err := fieldBytes(parts[i])
		if err != nil {
			return nil, false, fmt.Errorf("decode UserStatus Topic entry: %w", err)
		}
		entryParts, err := parseWireMessage(entry)
		if err != nil {
			return nil, false, fmt.Errorf("decode UserStatus Topic entry protobuf: %w", err)
		}
		key, hasKey, err := stringField(entryParts, 1)
		if err != nil {
			return nil, false, fmt.Errorf("decode UserStatus Topic entry key: %w", err)
		}
		if !hasKey || key != agyUserStatusSentinel {
			continue
		}

		row, hasRow, err := bytesField(entryParts, 2)
		if err != nil {
			return nil, false, fmt.Errorf("decode UserStatus row: %w", err)
		}
		if !hasRow {
			return nil, false, errors.New("decode UserStatus row: target row missing")
		}
		rowParts, err := parseWireMessage(row)
		if err != nil {
			return nil, false, fmt.Errorf("decode UserStatus row protobuf: %w", err)
		}
		value, hasValue, err := stringField(rowParts, 1)
		if err != nil {
			return nil, false, fmt.Errorf("decode UserStatus payload: %w", err)
		}
		if !hasValue {
			continue
		}
		payload, err := decodeBase64(value, "UserStatus payload")
		if err != nil {
			return nil, false, err
		}
		payloadParts, err := parseWireMessage(payload)
		if err != nil {
			return nil, false, fmt.Errorf("decode UserStatus payload protobuf: %w", err)
		}
		storedEmail, hasStoredEmail, err := stringField(payloadParts, 7)
		if err != nil {
			return nil, false, fmt.Errorf("decode UserStatus identity: %w", err)
		}
		storedIdentity := normalizeEmail(storedEmail)
		selectedIdentity := normalizeEmail(selectedEmail)
		if hasStoredEmail && storedIdentity != "" && selectedIdentity != "" && storedIdentity == selectedIdentity {
			continue
		}
		if value == "" {
			continue
		}

		updatedRowParts := replaceStringField(rowParts, 1, "")
		updatedRow := marshalWireMessage(updatedRowParts)
		if bytes.Equal(updatedRow, row) {
			continue
		}
		updatedEntryParts := replaceBytesField(entryParts, 2, updatedRow)
		updatedEntry := marshalWireMessage(updatedEntryParts)
		if bytes.Equal(updatedEntry, entry) {
			continue
		}
		parts[i].raw = appendBytesField(nil, 1, updatedEntry)
		changed = true
	}
	if !changed {
		return topic, false, nil
	}
	return marshalWireMessage(parts), true, nil
}

func updateAuthStatusTx(tx *sql.Tx, account *TokenFile) error {
	value, found, err := readItemValue(tx, agyAuthStatusItemKey)
	if err != nil {
		return err
	}
	if !found || strings.TrimSpace(value) == "" {
		return nil
	}

	var status map[string]json.RawMessage
	if err := json.Unmarshal([]byte(value), &status); err != nil {
		return fmt.Errorf("decode AGY auth status JSON: %w", err)
	}
	if status == nil {
		return errors.New("decode AGY auth status JSON: object required")
	}

	var statusEmail string
	if raw, ok := status["email"]; ok && string(raw) != "null" {
		if err := json.Unmarshal(raw, &statusEmail); err != nil {
			return fmt.Errorf("decode AGY auth status email: %w", err)
		}
	}
	selectedEmail := strings.TrimSpace(account.Email)
	statusIdentity := normalizeEmail(statusEmail)
	selectedIdentity := normalizeEmail(selectedEmail)
	identityChanged := statusIdentity == "" || selectedIdentity == "" || statusIdentity != selectedIdentity

	apiKey, err := json.Marshal(account.AccessToken)
	if err != nil {
		return fmt.Errorf("encode AGY auth status api key: %w", err)
	}
	email, err := json.Marshal(selectedEmail)
	if err != nil {
		return fmt.Errorf("encode AGY auth status email: %w", err)
	}
	status["apiKey"] = apiKey
	status["email"] = email
	if identityChanged {
		if _, ok := status["name"]; ok {
			status["name"] = json.RawMessage(`""`)
		}
		if _, ok := status["userStatusProtoBinaryBase64"]; ok {
			status["userStatusProtoBinaryBase64"] = json.RawMessage(`""`)
		}
	}

	updated, err := json.Marshal(status)
	if err != nil {
		return fmt.Errorf("encode AGY auth status JSON: %w", err)
	}
	if _, err := tx.Exec(`UPDATE ItemTable SET value = ? WHERE key = ?`, updated, agyAuthStatusItemKey); err != nil {
		return fmt.Errorf("update AGY auth status: %w", err)
	}
	return nil
}

func updateTopic(topic []byte, account *TokenFile) ([]byte, error) {
	parts, err := parseWireMessage(topic)
	if err != nil {
		return nil, fmt.Errorf("decode Topic protobuf: %w", err)
	}
	for i := range parts {
		if parts[i].number != 1 || parts[i].typ != protowire.BytesType {
			continue
		}
		entry, err := fieldBytes(parts[i])
		if err != nil {
			return nil, fmt.Errorf("decode Topic entry: %w", err)
		}
		entryParts, err := parseWireMessage(entry)
		if err != nil {
			return nil, fmt.Errorf("decode Topic entry protobuf: %w", err)
		}
		key, hasKey, err := stringField(entryParts, 1)
		if err != nil {
			return nil, fmt.Errorf("decode Topic entry key: %w", err)
		}
		if !hasKey || key != agyOAuthTokenInfoSentinel {
			continue
		}

		row, _, err := bytesField(entryParts, 2)
		if err != nil {
			return nil, fmt.Errorf("decode OAuth token row: %w", err)
		}
		updatedRow, err := updateRow(row, account)
		if err != nil {
			return nil, err
		}
		entryParts = replaceBytesField(entryParts, 2, updatedRow)
		parts[i].raw = appendBytesField(nil, 1, marshalWireMessage(entryParts))
		return marshalWireMessage(parts), nil
	}

	newRow, err := updateRow(nil, account)
	if err != nil {
		return nil, err
	}
	entry := appendStringField(nil, 1, agyOAuthTokenInfoSentinel)
	entry = appendBytesField(entry, 2, newRow)
	parts = append(parts, wireField{number: 1, typ: protowire.BytesType, raw: appendBytesField(nil, 1, entry)})
	return marshalWireMessage(parts), nil
}

func updateRow(row []byte, account *TokenFile) ([]byte, error) {
	parts, err := parseWireMessage(row)
	if err != nil {
		return nil, fmt.Errorf("decode OAuth token row protobuf: %w", err)
	}
	infoEncoded, found, err := stringField(parts, 1)
	if err != nil {
		return nil, fmt.Errorf("decode OAuth token info: %w", err)
	}
	var info []byte
	if found && strings.TrimSpace(infoEncoded) != "" {
		info, err = decodeBase64(infoEncoded, "OAuthTokenInfo")
		if err != nil {
			return nil, err
		}
	}
	if info == nil {
		info, err = newOAuthTokenInfo(account)
	} else {
		info, err = refreshOAuthTokenInfo(info, account)
	}
	if err != nil {
		return nil, err
	}
	parts = replaceStringField(parts, 1, base64.StdEncoding.EncodeToString(info))
	return marshalWireMessage(parts), nil
}

func newOAuthTokenInfo(account *TokenFile) ([]byte, error) {
	parts := make([]wireField, 0, 4)
	parts = append(parts, wireField{number: 1, typ: protowire.BytesType, raw: appendStringField(nil, 1, account.AccessToken)})
	tokenType := account.Type
	if tokenType == "" {
		tokenType = "Bearer"
	}
	parts = append(parts, wireField{number: 2, typ: protowire.BytesType, raw: appendStringField(nil, 2, tokenType)})
	if account.RefreshToken != "" {
		parts = append(parts, wireField{number: 3, typ: protowire.BytesType, raw: appendStringField(nil, 3, account.RefreshToken)})
	}
	if expiry, ok := selectedExpiry(account.Expired); ok {
		timestamp, err := timestampMessage(nil, expiry)
		if err != nil {
			return nil, err
		}
		parts = append(parts, wireField{number: 4, typ: protowire.BytesType, raw: appendBytesField(nil, 4, timestamp)})
	}
	return marshalWireMessage(parts), nil
}

func refreshOAuthTokenInfo(info []byte, account *TokenFile) ([]byte, error) {
	parts, err := parseWireMessage(info)
	if err != nil {
		return nil, fmt.Errorf("decode OAuthTokenInfo protobuf: %w", err)
	}
	parts = replaceStringField(parts, 1, account.AccessToken)
	tokenType := account.Type
	if tokenType == "" {
		tokenType = "Bearer"
	}
	parts = replaceStringField(parts, 2, tokenType)
	if account.RefreshToken != "" {
		parts = replaceStringField(parts, 3, account.RefreshToken)
	}
	if expiry, ok := selectedExpiry(account.Expired); ok {
		var replaced bool
		for i := range parts {
			if parts[i].number != 4 || parts[i].typ != protowire.BytesType {
				continue
			}
			oldTimestamp, err := fieldBytes(parts[i])
			if err != nil {
				return nil, fmt.Errorf("decode OAuth expiry: %w", err)
			}
			updated, err := timestampMessage(oldTimestamp, expiry)
			if err != nil {
				return nil, err
			}
			parts[i].raw = appendBytesField(nil, 4, updated)
			replaced = true
		}
		if !replaced {
			timestamp, err := timestampMessage(nil, expiry)
			if err != nil {
				return nil, err
			}
			parts = append(parts, wireField{number: 4, typ: protowire.BytesType, raw: appendBytesField(nil, 4, timestamp)})
		}
	}
	return marshalWireMessage(parts), nil
}

func selectedExpiry(value string) (time.Time, bool) {
	if strings.TrimSpace(value) == "" {
		return time.Time{}, false
	}
	expiry, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, false
	}
	return expiry, true
}

func timestampMessage(existing []byte, expiry time.Time) ([]byte, error) {
	parts, err := parseWireMessage(existing)
	if err != nil {
		return nil, fmt.Errorf("decode Timestamp protobuf: %w", err)
	}
	parts = replaceVarintField(parts, 1, uint64(expiry.Unix()))
	parts = replaceVarintField(parts, 2, uint64(expiry.Nanosecond()))
	return marshalWireMessage(parts), nil
}

type oauthTokenInfo struct {
	accessToken  string
	tokenType    string
	refreshToken string
	expired      string
}

func decodeOAuthTokenInfo(encoded string) (oauthTokenInfo, error) {
	data, err := decodeBase64(encoded, "OAuthTokenInfo")
	if err != nil {
		return oauthTokenInfo{}, err
	}
	parts, err := parseWireMessage(data)
	if err != nil {
		return oauthTokenInfo{}, fmt.Errorf("decode OAuthTokenInfo protobuf: %w", err)
	}
	accessToken, _, err := stringField(parts, 1)
	if err != nil {
		return oauthTokenInfo{}, fmt.Errorf("decode OAuthTokenInfo access token: %w", err)
	}
	tokenType, _, err := stringField(parts, 2)
	if err != nil {
		return oauthTokenInfo{}, fmt.Errorf("decode OAuthTokenInfo token type: %w", err)
	}
	refreshToken, _, err := stringField(parts, 3)
	if err != nil {
		return oauthTokenInfo{}, fmt.Errorf("decode OAuthTokenInfo refresh token: %w", err)
	}
	var expired string
	for _, part := range parts {
		if part.number != 4 || part.typ != protowire.BytesType {
			continue
		}
		timestamp, err := fieldBytes(part)
		if err != nil {
			return oauthTokenInfo{}, fmt.Errorf("decode OAuthTokenInfo expiry: %w", err)
		}
		expired, err = decodeTimestamp(timestamp)
		if err != nil {
			return oauthTokenInfo{}, err
		}
	}
	return oauthTokenInfo{accessToken: accessToken, tokenType: tokenType, refreshToken: refreshToken, expired: expired}, nil
}

func decodeTimestamp(data []byte) (string, error) {
	parts, err := parseWireMessage(data)
	if err != nil {
		return "", fmt.Errorf("decode Timestamp protobuf: %w", err)
	}
	var seconds int64
	var nanos int64
	for _, part := range parts {
		switch {
		case part.number == 1 && part.typ == protowire.VarintType:
			value, err := fieldVarint(part)
			if err != nil {
				return "", fmt.Errorf("decode Timestamp seconds: %w", err)
			}
			seconds = int64(value)
		case part.number == 2 && part.typ == protowire.VarintType:
			value, err := fieldVarint(part)
			if err != nil {
				return "", fmt.Errorf("decode Timestamp nanos: %w", err)
			}
			nanos = int64(value)
		}
	}
	if nanos < -999999999 || nanos > 999999999 {
		return "", fmt.Errorf("invalid Timestamp nanos %d", nanos)
	}
	return time.Unix(seconds, nanos).UTC().Format(time.RFC3339Nano), nil
}

func findOAuthTokenInfo(topic []byte) (string, bool, error) {
	parts, err := parseWireMessage(topic)
	if err != nil {
		return "", false, fmt.Errorf("decode Topic protobuf: %w", err)
	}
	for _, part := range parts {
		if part.number != 1 || part.typ != protowire.BytesType {
			continue
		}
		entry, err := fieldBytes(part)
		if err != nil {
			return "", false, fmt.Errorf("decode Topic entry: %w", err)
		}
		entryParts, err := parseWireMessage(entry)
		if err != nil {
			return "", false, fmt.Errorf("decode Topic entry protobuf: %w", err)
		}
		key, hasKey, err := stringField(entryParts, 1)
		if err != nil {
			return "", false, fmt.Errorf("decode Topic entry key: %w", err)
		}
		if !hasKey || key != agyOAuthTokenInfoSentinel {
			continue
		}
		row, hasRow, err := bytesField(entryParts, 2)
		if err != nil {
			return "", false, fmt.Errorf("decode OAuth token row: %w", err)
		}
		if !hasRow || len(row) == 0 {
			return "", false, nil
		}
		rowParts, err := parseWireMessage(row)
		if err != nil {
			return "", false, fmt.Errorf("decode OAuth token row protobuf: %w", err)
		}
		value, found, err := stringField(rowParts, 1)
		if err != nil {
			return "", false, fmt.Errorf("decode OAuth token info: %w", err)
		}
		return value, found, nil
	}
	return "", false, nil
}

func sameAGYIdentity(native *AGYCredential, account *TokenFile) bool {
	nativeEmail := normalizeEmail(native.Email)
	if nativeEmail != "" {
		return nativeEmail == normalizeEmail(account.Email) && normalizeEmail(account.Email) != ""
	}
	if native.RefreshToken != "" && account.RefreshToken != "" {
		return native.RefreshToken == account.RefreshToken
	}
	return native.AccessToken != "" && account.AccessToken != "" && native.AccessToken == account.AccessToken
}

func decodeBase64(value, name string) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return nil, fmt.Errorf("decode %s base64: %w", name, err)
	}
	return decoded, nil
}

type wireField struct {
	number  protowire.Number
	typ     protowire.Type
	raw     []byte
	payload []byte
}

func parseWireMessage(data []byte) ([]wireField, error) {
	var fields []wireField
	for len(data) > 0 {
		number, typ, tagLen := protowire.ConsumeTag(data)
		if tagLen <= 0 {
			if tagLen < 0 {
				return nil, protowire.ParseError(tagLen)
			}
			return nil, errors.New("protobuf tag has zero length")
		}
		valueLen := protowire.ConsumeFieldValue(number, typ, data[tagLen:])
		if valueLen <= 0 {
			if valueLen < 0 {
				return nil, protowire.ParseError(valueLen)
			}
			return nil, errors.New("protobuf field has zero length")
		}
		totalLen := tagLen + valueLen
		if totalLen > len(data) {
			return nil, errors.New("protobuf field exceeds message length")
		}
		fields = append(fields, wireField{
			number:  number,
			typ:     typ,
			raw:     append([]byte(nil), data[:totalLen]...),
			payload: append([]byte(nil), data[tagLen:totalLen]...),
		})
		data = data[totalLen:]
	}
	return fields, nil
}

func marshalWireMessage(fields []wireField) []byte {
	var data []byte
	for _, field := range fields {
		data = append(data, field.raw...)
	}
	return data
}

func fieldBytes(field wireField) ([]byte, error) {
	value, n := protowire.ConsumeBytes(field.payload)
	if n < 0 || n != len(field.payload) {
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		return nil, errors.New("invalid protobuf bytes field")
	}
	return append([]byte(nil), value...), nil
}

func stringField(fields []wireField, number protowire.Number) (string, bool, error) {
	var value string
	var found bool
	for _, field := range fields {
		if field.number != number || field.typ != protowire.BytesType {
			continue
		}
		decoded, err := fieldBytes(field)
		if err != nil {
			return "", false, err
		}
		value = string(decoded)
		found = true
	}
	return value, found, nil
}

func bytesField(fields []wireField, number protowire.Number) ([]byte, bool, error) {
	var value []byte
	var found bool
	for _, field := range fields {
		if field.number != number || field.typ != protowire.BytesType {
			continue
		}
		decoded, err := fieldBytes(field)
		if err != nil {
			return nil, false, err
		}
		value = decoded
		found = true
	}
	return value, found, nil
}

func fieldVarint(field wireField) (uint64, error) {
	value, n := protowire.ConsumeVarint(field.payload)
	if n < 0 {
		return 0, protowire.ParseError(n)
	}
	if n != len(field.payload) {
		return 0, errors.New("invalid protobuf varint field")
	}
	return value, nil
}

func replaceStringField(fields []wireField, number protowire.Number, value string) []wireField {
	raw := appendStringField(nil, number, value)
	found := false
	for i := range fields {
		if fields[i].number == number && fields[i].typ == protowire.BytesType {
			fields[i].raw = raw
			found = true
		}
	}
	if !found {
		fields = append(fields, wireField{number: number, typ: protowire.BytesType, raw: raw})
	}
	return fields
}

func replaceBytesField(fields []wireField, number protowire.Number, value []byte) []wireField {
	raw := appendBytesField(nil, number, value)
	found := false
	for i := range fields {
		if fields[i].number == number && fields[i].typ == protowire.BytesType {
			fields[i].raw = raw
			found = true
		}
	}
	if !found {
		fields = append(fields, wireField{number: number, typ: protowire.BytesType, raw: raw})
	}
	return fields
}

func replaceVarintField(fields []wireField, number protowire.Number, value uint64) []wireField {
	raw := protowire.AppendTag(nil, number, protowire.VarintType)
	raw = protowire.AppendVarint(raw, value)
	found := false
	for i := range fields {
		if fields[i].number == number && fields[i].typ == protowire.VarintType {
			fields[i].raw = raw
			found = true
		}
	}
	if !found {
		fields = append(fields, wireField{number: number, typ: protowire.VarintType, raw: raw})
	}
	return fields
}

func appendStringField(data []byte, number protowire.Number, value string) []byte {
	data = protowire.AppendTag(data, number, protowire.BytesType)
	return protowire.AppendString(data, value)
}

func appendBytesField(data []byte, number protowire.Number, value []byte) []byte {
	data = protowire.AppendTag(data, number, protowire.BytesType)
	return protowire.AppendBytes(data, value)
}
