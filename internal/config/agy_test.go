package config

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestResolveAGYStateDBUsesFirstExistingTokenDatabase(t *testing.T) {
	home := t.TempDir()
	first := agyFixturePath(home, "Antigravity")
	second := agyFixturePath(home, "Antigravity IDE")
	createAGYFixture(t, first, map[string]string{agyOAuthTokenItemKey: ""})
	createAGYFixture(t, second, map[string]string{agyOAuthTokenItemKey: "token"})

	got, err := ResolveAGYStateDBFor(home, "linux", "")
	if err != nil {
		t.Fatalf("ResolveAGYStateDBFor() error = %v", err)
	}
	if got != second {
		t.Fatalf("resolved path = %q, want %q", got, second)
	}

	if err := os.Remove(second); err != nil {
		t.Fatalf("remove second fixture: %v", err)
	}
	got, err = ResolveAGYStateDBFor(home, "linux", "")
	if err != nil {
		t.Fatalf("ResolveAGYStateDBFor() fallback error = %v", err)
	}
	if got != first {
		t.Fatalf("fallback path = %q, want %q", got, first)
	}

	if err := os.Remove(first); err != nil {
		t.Fatalf("remove first fixture: %v", err)
	}
	got, err = ResolveAGYStateDBFor(home, "linux", "")
	if err != nil {
		t.Fatalf("ResolveAGYStateDBFor() standalone error = %v", err)
	}
	want := agyFixturePath(home, "Antigravity")
	if got != want {
		t.Fatalf("standalone path = %q, want %q", got, want)
	}
}

func TestResolveAGYStateDBPlatformBasesAndOverride(t *testing.T) {
	home := t.TempDir()
	if got, err := ResolveAGYStateDBFor(home, "darwin", ""); err != nil {
		t.Fatalf("darwin resolver error = %v", err)
	} else if want := filepath.Join(home, "Library", "Application Support", "Antigravity", "User", "globalStorage", "state.vscdb"); got != want {
		t.Fatalf("darwin path = %q, want %q", got, want)
	}

	appData := filepath.Join(t.TempDir(), "AppData")
	if got, err := ResolveAGYStateDBFor(home, "windows", appData); err != nil {
		t.Fatalf("windows resolver error = %v", err)
	} else if want := filepath.Join(appData, "Antigravity", "User", "globalStorage", "state.vscdb"); got != want {
		t.Fatalf("windows path = %q, want %q", got, want)
	}
	if got, err := ResolveAGYStateDBFor(home, "windows", ""); err != nil {
		t.Fatalf("windows fallback resolver error = %v", err)
	} else if want := filepath.Join(home, "AppData", "Roaming", "Antigravity", "User", "globalStorage", "state.vscdb"); got != want {
		t.Fatalf("windows fallback path = %q, want %q", got, want)
	}

	override := filepath.Join(t.TempDir(), "native.db")
	t.Setenv(agyStateDBEnv, override)
	got, err := ResolveAGYStateDB()
	if err != nil {
		t.Fatalf("override resolver error = %v", err)
	}
	if got != override {
		t.Fatalf("override path = %q, want %q", got, override)
	}
}

func TestLoadAGYCredentialSelectsSentinelByKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.vscdb")
	decoyInfo := oauthInfoFixture(t, "decoy-access", "decoy-refresh", "", false)
	targetInfo := oauthInfoFixture(t, "target-access", "target-refresh", "", false)
	topic := topicEntryFixture("not-the-sentinel", rowFixture(decoyInfo, 1, nil), nil)
	topic = append(topic, topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(targetInfo, 9, nil), nil)...)
	createAGYFixture(t, path, map[string]string{
		agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(topic),
		agyAuthStatusItemKey: `{"email":"Target@Example.com","apiKey":"short-lived"}`,
	})

	credential, err := LoadAGYCredentialAt(path)
	if err != nil {
		t.Fatalf("LoadAGYCredentialAt() error = %v", err)
	}
	if credential == nil {
		t.Fatal("LoadAGYCredentialAt() returned nil credential")
	}
	if credential.AccessToken != "target-access" || credential.RefreshToken != "target-refresh" {
		t.Fatalf("loaded credential = %+v, want target entry", credential)
	}
	if credential.Email != "Target@Example.com" {
		t.Fatalf("loaded email = %q, want legacy display email", credential.Email)
	}
}

func TestApplyAGYPreservesWireDataAndWritesSelectedFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.vscdb")
	timestampUnknown := appendBytesField(nil, 91, []byte("timestamp-unknown"))
	oldTimestamp := appendVarintField(nil, 1, uint64(time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC).Unix()))
	oldTimestamp = append(oldTimestamp, appendVarintField(nil, 2, 123000000)...)
	oldTimestamp = append(oldTimestamp, timestampUnknown...)
	infoUnknown := appendBytesField(nil, 90, []byte("info-unknown"))
	oldInfo := oauthInfoFixtureWithTimestamp("old-access", "old-refresh", oldTimestamp, true, infoUnknown)
	rowUnknown := appendFixed64Field(nil, 89, 0x0102030405060708)
	oldRow := rowFixture(oldInfo, 42, rowUnknown)
	unrelated := topicEntryFixture("unrelated", rowFixture(oauthInfoFixture(t, "unrelated-access", "unrelated-refresh", "", false), 7, nil), appendBytesField(nil, 88, []byte("entry-unknown")))
	topicUnknown := appendBytesField(nil, 87, []byte("topic-unknown"))
	topic := append(topicUnknown, unrelated...)
	topic = append(topic, topicEntryFixture(agyOAuthTokenInfoSentinel, oldRow, nil)...)
	createAGYFixture(t, path, map[string]string{
		agyOAuthTokenItemKey:   base64.StdEncoding.EncodeToString(topic),
		agyAuthStatusItemKey:   `{"email":"keep@example.com","apiKey":"must-change","name":"Keep User","userStatusProtoBinaryBase64":"keep-status","unknown":{"keep":true}}`,
		"unrelated.preference": "keep me",
	})
	beforeTopicParts, err := parseWireMessage(topic)
	if err != nil {
		t.Fatalf("parse fixture topic: %v", err)
	}
	beforeUnrelated := beforeTopicParts[1].raw

	account := &TokenFile{AccessToken: "new-access", RefreshToken: "new-refresh", Expired: "2030-05-06T07:08:09Z", Email: "keep@example.com"}
	if err := ApplyAccountToAGYAt(path, account); err != nil {
		t.Fatalf("ApplyAccountToAGYAt() error = %v", err)
	}

	var status map[string]any
	if err := json.Unmarshal([]byte(readAGYItem(t, path, agyAuthStatusItemKey)), &status); err != nil {
		t.Fatalf("decode updated auth status: %v", err)
	}
	if status["apiKey"] != "new-access" || status["email"] != "keep@example.com" {
		t.Fatalf("updated auth identity = %#v", status)
	}
	if status["name"] != "Keep User" || status["userStatusProtoBinaryBase64"] != "keep-status" {
		t.Fatalf("same-account derived status changed = %#v", status)
	}
	if unknown, ok := status["unknown"].(map[string]any); !ok || unknown["keep"] != true {
		t.Fatalf("auth status unknown field changed = %#v", status["unknown"])
	}
	if got := readAGYItem(t, path, "unrelated.preference"); got != "keep me" {
		t.Fatalf("unrelated DB row changed: got %q", got)
	}
	afterTopic := decodeAGYTopic(t, path)
	afterParts, err := parseWireMessage(afterTopic)
	if err != nil {
		t.Fatalf("parse updated topic: %v", err)
	}
	if !bytes.Equal(afterParts[1].raw, beforeUnrelated) {
		t.Fatalf("unrelated Topic entry changed")
	}
	if got := rawWireField(afterParts, 87, protowire.BytesType); !bytes.Equal(got, topicUnknown) {
		t.Fatalf("Topic unknown field not preserved")
	}

	entry := topicEntryByKey(t, afterTopic, agyOAuthTokenInfoSentinel)
	entryParts, err := parseWireMessage(entry)
	if err != nil {
		t.Fatalf("parse updated target entry: %v", err)
	}
	row, found, err := bytesField(entryParts, 2)
	if err != nil || !found {
		t.Fatalf("updated target row missing: found=%v err=%v", found, err)
	}
	rowParts, err := parseWireMessage(row)
	if err != nil {
		t.Fatalf("parse updated row: %v", err)
	}
	if got := rawWireField(rowParts, 2, protowire.VarintType); !bytes.Equal(got, rawWireFieldMust(t, oldRow, 2, protowire.VarintType)) {
		t.Fatalf("row eTag changed")
	}
	if got := rawWireField(rowParts, 89, protowire.Fixed64Type); !bytes.Equal(got, rowUnknown) {
		t.Fatalf("row unknown field not preserved")
	}
	updatedInfoEncoded, found, err := stringField(rowParts, 1)
	if err != nil || !found {
		t.Fatalf("updated OAuthTokenInfo missing: found=%v err=%v", found, err)
	}
	updatedInfo, err := decodeBase64(updatedInfoEncoded, "test OAuthTokenInfo")
	if err != nil {
		t.Fatalf("decode updated OAuthTokenInfo: %v", err)
	}
	infoParts, err := parseWireMessage(updatedInfo)
	if err != nil {
		t.Fatalf("parse updated OAuthTokenInfo: %v", err)
	}
	if got := rawWireField(infoParts, 90, protowire.BytesType); !bytes.Equal(got, infoUnknown) {
		t.Fatalf("OAuthTokenInfo unknown field not preserved")
	}
	if got := rawWireField(infoParts, 6, protowire.VarintType); got == nil || !protowire.DecodeBool(mustVarint(t, got)) {
		t.Fatalf("is_gcp_tos was not preserved")
	}
	updatedTimestamp, found, err := bytesField(infoParts, 4)
	if err != nil || !found {
		t.Fatalf("updated expiry missing: found=%v err=%v", found, err)
	}
	if got := rawWireFieldMust(t, updatedTimestamp, 91, protowire.BytesType); !bytes.Equal(got, timestampUnknown) {
		t.Fatalf("Timestamp unknown field not preserved")
	}

	credential, err := LoadAGYCredentialAt(path)
	if err != nil {
		t.Fatalf("load updated credential: %v", err)
	}
	if credential.AccessToken != "new-access" || credential.RefreshToken != "new-refresh" || credential.TokenType != "Bearer" || credential.Expired != "2030-05-06T07:08:09Z" {
		t.Fatalf("updated credential = %+v", credential)
	}
}

func TestApplyAGYInvalidatesUnifiedUserStatusPayloadPreservingWireData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.vscdb")
	oldInfo := oauthInfoFixture(t, "old-access", "old-refresh", "", false)
	oauthTopic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 7, nil), nil)

	userStatusUnknown := appendBytesField(nil, 86, []byte("user-status-topic-unknown"))
	unrelated := topicEntryFixture("unrelated", rowFixture([]byte("unrelated-user-status"), 11, appendFixed64Field(nil, 85, 0x1122334455667788)), appendBytesField(nil, 84, []byte("entry-unknown")))
	oldStatus := userStatusFixture("dimarotnoff@gmail.com")
	statusRowUnknown := appendFixed64Field(nil, 83, 0x8877665544332211)
	statusEntryUnknown := appendBytesField(nil, 82, []byte("status-entry-unknown"))
	userStatusTopic := append(userStatusUnknown, unrelated...)
	userStatusTopic = append(userStatusTopic, topicEntryFixture(agyUserStatusSentinel, rowFixture(oldStatus, 42, statusRowUnknown), statusEntryUnknown)...)

	createAGYFixture(t, path, map[string]string{
		agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(oauthTopic),
		agyUserStatusItemKey: base64.StdEncoding.EncodeToString(userStatusTopic),
		agyAuthStatusItemKey: `{"email":"old@example.com","apiKey":"old-api-key","unknown":{"keep":true}}`,
	})
	beforeEntry := topicEntryByKey(t, userStatusTopic, agyUserStatusSentinel)
	beforeEntryParts, err := parseWireMessage(beforeEntry)
	if err != nil {
		t.Fatalf("parse fixture UserStatus entry: %v", err)
	}
	beforeRow, found, err := bytesField(beforeEntryParts, 2)
	if err != nil || !found {
		t.Fatalf("fixture UserStatus row missing: found=%v err=%v", found, err)
	}
	beforeRowParts, err := parseWireMessage(beforeRow)
	if err != nil {
		t.Fatalf("parse fixture UserStatus row: %v", err)
	}
	beforeValue, found, err := stringField(beforeRowParts, 1)
	if err != nil || !found {
		t.Fatalf("fixture UserStatus payload missing: found=%v err=%v", found, err)
	}
	beforePayload, err := decodeBase64(beforeValue, "fixture UserStatus payload")
	if err != nil {
		t.Fatalf("decode fixture UserStatus payload: %v", err)
	}
	beforePayloadParts, err := parseWireMessage(beforePayload)
	if err != nil {
		t.Fatalf("parse fixture UserStatus payload: %v", err)
	}
	beforeEmail, found, err := stringField(beforePayloadParts, 7)
	if err != nil || !found || beforeEmail != "dimarotnoff@gmail.com" {
		t.Fatalf("fixture UserStatus email = %q, found=%v err=%v", beforeEmail, found, err)
	}

	beforeStatusParts, err := parseWireMessage(userStatusTopic)
	if err != nil {
		t.Fatalf("parse fixture UserStatus Topic: %v", err)
	}
	beforeUnrelated := beforeStatusParts[1].raw

	if err := ApplyAccountToAGYAt(path, &TokenFile{
		AccessToken:  "new-access",
		RefreshToken: "new-refresh",
		Email:        "new@example.com",
	}); err != nil {
		t.Fatalf("ApplyAccountToAGYAt() error = %v", err)
	}

	afterStatusEncoded := readAGYItem(t, path, agyUserStatusItemKey)
	afterStatusTopic, err := decodeBase64(afterStatusEncoded, "test UserStatus Topic")
	if err != nil {
		t.Fatalf("decode updated UserStatus Topic: %v", err)
	}
	afterStatusParts, err := parseWireMessage(afterStatusTopic)
	if err != nil {
		t.Fatalf("parse updated UserStatus Topic: %v", err)
	}
	if !bytes.Equal(afterStatusParts[1].raw, beforeUnrelated) {
		t.Fatalf("unrelated UserStatus Topic entry changed")
	}
	if got := rawWireField(afterStatusParts, 86, protowire.BytesType); !bytes.Equal(got, userStatusUnknown) {
		t.Fatalf("UserStatus Topic unknown field changed")
	}

	statusEntry := topicEntryByKey(t, afterStatusTopic, agyUserStatusSentinel)
	statusParts, err := parseWireMessage(statusEntry)
	if err != nil {
		t.Fatalf("parse updated UserStatus entry: %v", err)
	}
	statusRow, found, err := bytesField(statusParts, 2)
	if err != nil || !found {
		t.Fatalf("updated UserStatus row missing: found=%v err=%v", found, err)
	}
	statusRowParts, err := parseWireMessage(statusRow)
	if err != nil {
		t.Fatalf("parse updated UserStatus row: %v", err)
	}
	if got := rawWireField(statusRowParts, 2, protowire.VarintType); !bytes.Equal(got, rawWireFieldMust(t, rowFixture(oldStatus, 42, statusRowUnknown), 2, protowire.VarintType)) {
		t.Fatalf("UserStatus row eTag changed")
	}
	if got := rawWireField(statusRowParts, 83, protowire.Fixed64Type); !bytes.Equal(got, statusRowUnknown) {
		t.Fatalf("UserStatus row unknown field changed")
	}
	statusValue, found, err := stringField(statusRowParts, 1)
	if err != nil || !found {
		t.Fatalf("updated UserStatus payload missing: found=%v err=%v", found, err)
	}
	if statusValue != "" {
		t.Fatalf("updated UserStatus payload = %q, want empty protobuf payload", statusValue)
	}
	if got := rawWireField(statusRowParts, 1, protowire.BytesType); !bytes.Equal(got, appendStringField(nil, 1, "")) {
		t.Fatalf("UserStatus payload field was not replaced with an empty string")
	}
	if got := rawWireField(statusParts, 82, protowire.BytesType); !bytes.Equal(got, statusEntryUnknown) {
		t.Fatalf("UserStatus entry unknown field changed")
	}
}

func TestApplyAGYPreservesMatchingUnifiedUserStatusPayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.vscdb")
	oldInfo := oauthInfoFixture(t, "old-access", "old-refresh", "", false)
	oauthTopic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 7, nil), nil)
	userStatusTopic := topicEntryFixture(agyUserStatusSentinel, rowFixture(userStatusFixture("new@example.com"), 42, appendFixed64Field(nil, 83, 0x8877665544332211)), nil)
	createAGYFixture(t, path, map[string]string{
		agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(oauthTopic),
		agyUserStatusItemKey: base64.StdEncoding.EncodeToString(userStatusTopic),
		agyAuthStatusItemKey: `{"email":"new@example.com","apiKey":"old-api-key"}`,
	})
	beforeUserStatus := readAGYItem(t, path, agyUserStatusItemKey)

	if err := ApplyAccountToAGYAt(path, &TokenFile{AccessToken: "new-access", Email: " NEW@EXAMPLE.COM "}); err != nil {
		t.Fatalf("ApplyAccountToAGYAt() error = %v", err)
	}
	if got := readAGYItem(t, path, agyUserStatusItemKey); got != beforeUserStatus {
		t.Fatal("matching UserStatus identity was invalidated")
	}
}

func TestApplyAGYInvalidatesUnifiedUserStatusWhenIdentityIsUnknown(t *testing.T) {
	for _, testCase := range []struct {
		name          string
		storedEmail   string
		selectedEmail string
	}{
		{name: "selected email empty", storedEmail: "old@example.com"},
		{name: "stored email empty", selectedEmail: "new@example.com"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.vscdb")
			oldInfo := oauthInfoFixture(t, "old-access", "old-refresh", "", false)
			oauthTopic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 7, nil), nil)
			userStatusTopic := topicEntryFixture(agyUserStatusSentinel, rowFixture(userStatusFixture(testCase.storedEmail), 42, nil), nil)
			createAGYFixture(t, path, map[string]string{
				agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(oauthTopic),
				agyUserStatusItemKey: base64.StdEncoding.EncodeToString(userStatusTopic),
			})

			if err := ApplyAccountToAGYAt(path, &TokenFile{AccessToken: "new-access", Email: testCase.selectedEmail}); err != nil {
				t.Fatalf("ApplyAccountToAGYAt() error = %v", err)
			}
			updatedTopic, err := decodeBase64(readAGYItem(t, path, agyUserStatusItemKey), "test UserStatus Topic")
			if err != nil {
				t.Fatalf("decode updated UserStatus Topic: %v", err)
			}
			statusEntry := topicEntryByKey(t, updatedTopic, agyUserStatusSentinel)
			statusParts, err := parseWireMessage(statusEntry)
			if err != nil {
				t.Fatalf("parse updated UserStatus entry: %v", err)
			}
			row, found, err := bytesField(statusParts, 2)
			if err != nil || !found {
				t.Fatalf("updated UserStatus row missing: found=%v err=%v", found, err)
			}
			rowParts, err := parseWireMessage(row)
			if err != nil {
				t.Fatalf("parse updated UserStatus row: %v", err)
			}
			value, found, err := stringField(rowParts, 1)
			if err != nil || !found || value != "" {
				t.Fatalf("updated UserStatus payload = %q, found=%v err=%v; want empty", value, found, err)
			}
		})
	}
}

func TestApplyAGYRejectsMalformedUnifiedUserStatusWithoutChangingAnyState(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		value string
	}{
		{name: "invalid base64", value: "not-base64"},
		{name: "invalid protobuf", value: base64.StdEncoding.EncodeToString([]byte{0x0a})},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.vscdb")
			oldInfo := oauthInfoFixture(t, "old-access", "old-refresh", "", false)
			oauthTopic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 7, nil), nil)
			statusRow := appendStringField(nil, 1, testCase.value)
			statusRow = append(statusRow, appendVarintField(nil, 2, 42)...)
			userStatusTopic := topicEntryFixture(agyUserStatusSentinel, statusRow, nil)
			createAGYFixture(t, path, map[string]string{
				agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(oauthTopic),
				agyUserStatusItemKey: base64.StdEncoding.EncodeToString(userStatusTopic),
				agyAuthStatusItemKey: `{"email":"old@example.com","apiKey":"old-api-key"}`,
			})
			beforeOAuth := readAGYItem(t, path, agyOAuthTokenItemKey)
			beforeUserStatus := readAGYItem(t, path, agyUserStatusItemKey)
			beforeAuthStatus := readAGYItem(t, path, agyAuthStatusItemKey)

			if err := ApplyAccountToAGYAt(path, &TokenFile{AccessToken: "new-access", RefreshToken: "new-refresh", Email: "new@example.com"}); err == nil {
				t.Fatal("ApplyAccountToAGYAt() accepted malformed UserStatus")
			}
			if got := readAGYItem(t, path, agyOAuthTokenItemKey); got != beforeOAuth {
				t.Fatal("malformed UserStatus changed OAuth token")
			}
			if got := readAGYItem(t, path, agyUserStatusItemKey); got != beforeUserStatus {
				t.Fatal("malformed UserStatus changed UserStatus")
			}
			if got := readAGYItem(t, path, agyAuthStatusItemKey); got != beforeAuthStatus {
				t.Fatal("malformed UserStatus changed auth status")
			}
		})
	}
}

func TestApplyAGYReplacesStaleAuthStatusAndPreservesUnknownFields(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(agyStateDBEnv, "")
	path := agyFixturePath(home, "Antigravity")
	oldInfo := oauthInfoFixture(t, "old-access", "old-refresh", "", false)
	topic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 1, nil), nil)
	status := `{"name":"Old User","apiKey":"old-api-key","email":"old@example.com","userStatusProtoBinaryBase64":"old-status","unknown":{"keep":true},"unknownNumber":7}`
	createAGYFixture(t, path, map[string]string{
		agyOAuthTokenItemKey:   base64.StdEncoding.EncodeToString(topic),
		agyAuthStatusItemKey:   status,
		"unrelated.preference": "keep me",
	})

	resolved, err := ResolveAGYStateDBFor(home, "linux", "")
	if err != nil {
		t.Fatalf("ResolveAGYStateDBFor() error = %v", err)
	}
	if resolved != path {
		t.Fatalf("resolved AGY path = %q, want active profile %q", resolved, path)
	}

	if err := ApplyAccountToAGY(&TokenFile{
		AccessToken:  "new-access",
		RefreshToken: "new-refresh",
		Email:        "new@example.com",
	}); err != nil {
		t.Fatalf("ApplyAccountToAGY() error = %v", err)
	}

	var updatedStatus map[string]any
	if err := json.Unmarshal([]byte(readAGYItem(t, path, agyAuthStatusItemKey)), &updatedStatus); err != nil {
		t.Fatalf("decode updated auth status: %v", err)
	}
	if updatedStatus["apiKey"] != "new-access" || updatedStatus["email"] != "new@example.com" {
		t.Fatalf("updated auth identity = %#v", updatedStatus)
	}
	if updatedStatus["name"] != "" || updatedStatus["userStatusProtoBinaryBase64"] != "" {
		t.Fatalf("derived auth status caches were not invalidated = %#v", updatedStatus)
	}
	if unknown, ok := updatedStatus["unknown"].(map[string]any); !ok || unknown["keep"] != true {
		t.Fatalf("auth status unknown object changed = %#v", updatedStatus["unknown"])
	}
	if updatedStatus["unknownNumber"] != float64(7) {
		t.Fatalf("auth status unknown number changed = %#v", updatedStatus["unknownNumber"])
	}
	if got := readAGYItem(t, path, "unrelated.preference"); got != "keep me" {
		t.Fatalf("unrelated DB row changed: got %q", got)
	}
	credential, err := LoadAGYCredentialAt(path)
	if err != nil {
		t.Fatalf("load updated credential: %v", err)
	}
	if credential.AccessToken != "new-access" || credential.RefreshToken != "new-refresh" || credential.Email != "new@example.com" {
		t.Fatalf("updated credential = %+v", credential)
	}
}

func TestApplyAGYInvalidatesCachesWhenEmailIsUnavailable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.vscdb")
	oldInfo := oauthInfoFixture(t, "old-access", "old-refresh", "", false)
	topic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 1, nil), nil)
	createAGYFixture(t, path, map[string]string{
		agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(topic),
		agyAuthStatusItemKey: `{"name":"Old User","apiKey":"old-api-key","email":"","userStatusProtoBinaryBase64":"old-status","unknown":"keep"}`,
	})

	if err := ApplyAccountToAGYAt(path, &TokenFile{AccessToken: "new-access"}); err != nil {
		t.Fatalf("ApplyAccountToAGYAt() error = %v", err)
	}

	var updatedStatus map[string]any
	if err := json.Unmarshal([]byte(readAGYItem(t, path, agyAuthStatusItemKey)), &updatedStatus); err != nil {
		t.Fatalf("decode updated auth status: %v", err)
	}
	if updatedStatus["apiKey"] != "new-access" || updatedStatus["email"] != "" {
		t.Fatalf("updated auth identity = %#v", updatedStatus)
	}
	if updatedStatus["name"] != "" || updatedStatus["userStatusProtoBinaryBase64"] != "" {
		t.Fatalf("derived auth status caches were not invalidated = %#v", updatedStatus)
	}
	if updatedStatus["unknown"] != "keep" {
		t.Fatalf("auth status unknown field changed = %#v", updatedStatus["unknown"])
	}
}

func TestApplyAGYRejectsMalformedAuthStatusWithoutChangingOAuth(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		status string
	}{
		{name: "malformed JSON", status: `{"email":`},
		{name: "null status", status: `null`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.vscdb")
			oldInfo := oauthInfoFixture(t, "old-access", "old-refresh", "", false)
			topic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 1, nil), nil)
			createAGYFixture(t, path, map[string]string{
				agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(topic),
				agyAuthStatusItemKey: testCase.status,
			})
			beforeTopic := readAGYItem(t, path, agyOAuthTokenItemKey)
			beforeStatus := readAGYItem(t, path, agyAuthStatusItemKey)

			if err := ApplyAccountToAGYAt(path, &TokenFile{AccessToken: "new-access", Email: "new@example.com"}); err == nil {
				t.Fatal("ApplyAccountToAGYAt() accepted invalid auth status")
			}
			if got := readAGYItem(t, path, agyOAuthTokenItemKey); got != beforeTopic {
				t.Fatal("invalid auth status changed OAuth token")
			}
			if got := readAGYItem(t, path, agyAuthStatusItemKey); got != beforeStatus {
				t.Fatal("invalid auth status changed auth status")
			}
		})
	}
}

func TestApplyAGYPreservesBlankOrMalformedSelectedRefreshAndExpiry(t *testing.T) {
	for _, selectedExpiry := range []string{"", "not-an-rfc3339-time"} {
		t.Run("expiry="+selectedExpiry, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.vscdb")
			oldExpiry := "2025-02-03T04:05:06Z"
			oldInfo := oauthInfoFixture(t, "old-access", "old-refresh", oldExpiry, false)
			topic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 5, nil), nil)
			createAGYFixture(t, path, map[string]string{agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(topic)})

			account := &TokenFile{AccessToken: "new-access", Type: "", Expired: selectedExpiry}
			if err := ApplyAccountToAGYAt(path, account); err != nil {
				t.Fatalf("ApplyAccountToAGYAt() error = %v", err)
			}
			credential, err := LoadAGYCredentialAt(path)
			if err != nil {
				t.Fatalf("LoadAGYCredentialAt() error = %v", err)
			}
			if credential.RefreshToken != "old-refresh" || credential.Expired != oldExpiry || credential.TokenType != "Bearer" {
				t.Fatalf("credential = %+v, want preserved refresh/expiry and Bearer", credential)
			}
		})
	}
}

func TestApplyAGYRejectsEmptyAccessBeforeTransaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.vscdb")
	oldInfo := oauthInfoFixture(t, "old-access", "old-refresh", "", false)
	topic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 5, nil), nil)
	createAGYFixture(t, path, map[string]string{agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(topic)})
	before := readAGYItem(t, path, agyOAuthTokenItemKey)
	if err := ApplyAccountToAGYAt(path, &TokenFile{}); err == nil {
		t.Fatal("ApplyAccountToAGYAt() accepted empty access token")
	}
	if got := readAGYItem(t, path, agyOAuthTokenItemKey); got != before {
		t.Fatal("empty-access apply changed the database")
	}
}

func TestRefreshAGYAccountIfActiveMatchesIdentityWithoutReplacingOthers(t *testing.T) {
	t.Run("normalized email", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.vscdb")
		oldInfo := oauthInfoFixture(t, "old-access", "old-refresh", "2025-01-01T00:00:00Z", false)
		topic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 1, nil), nil)
		createAGYFixture(t, path, map[string]string{
			agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(topic),
			agyAuthStatusItemKey: `{"email":" Active@Example.COM ","apiKey":"ignored"}`,
		})
		updated, err := RefreshAGYAccountIfActiveAt(path, &TokenFile{AccessToken: "new-access", RefreshToken: "new-refresh", Email: "active@example.com"})
		if err != nil || !updated {
			t.Fatalf("RefreshAGYAccountIfActiveAt() = %v, %v; want true", updated, err)
		}
		credential, err := LoadAGYCredentialAt(path)
		if err != nil {
			t.Fatalf("load refreshed credential: %v", err)
		}
		if credential.AccessToken != "new-access" || credential.RefreshToken != "new-refresh" {
			t.Fatalf("credential after refresh = %+v", credential)
		}
	})

	t.Run("different explicit email is a no-op", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.vscdb")
		oldInfo := oauthInfoFixture(t, "old-access", "same-refresh", "2025-01-01T00:00:00Z", false)
		topic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 1, nil), nil)
		createAGYFixture(t, path, map[string]string{
			agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(topic),
			agyAuthStatusItemKey: `{"email":"active@example.com","apiKey":"ignored"}`,
		})
		before := readAGYItem(t, path, agyOAuthTokenItemKey)
		updated, err := RefreshAGYAccountIfActiveAt(path, &TokenFile{AccessToken: "new-access", RefreshToken: "same-refresh", Email: "other@example.com"})
		if err != nil {
			t.Fatalf("RefreshAGYAccountIfActiveAt() error = %v", err)
		}
		if updated {
			t.Fatal("RefreshAGYAccountIfActiveAt() updated a different explicit email")
		}
		if got := readAGYItem(t, path, agyOAuthTokenItemKey); got != before {
			t.Fatal("different identity refresh changed the native token")
		}
	})

	t.Run("refresh token fallback", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.vscdb")
		oldInfo := oauthInfoFixture(t, "old-access", "same-refresh", "", false)
		topic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 1, nil), nil)
		createAGYFixture(t, path, map[string]string{agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(topic)})
		updated, err := RefreshAGYAccountIfActiveAt(path, &TokenFile{AccessToken: "new-access", RefreshToken: "same-refresh"})
		if err != nil || !updated {
			t.Fatalf("refresh-token fallback = %v, %v; want true", updated, err)
		}
	})

	t.Run("access token fallback", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.vscdb")
		oldInfo := oauthInfoFixture(t, "same-access", "", "", false)
		topic := topicEntryFixture(agyOAuthTokenInfoSentinel, rowFixture(oldInfo, 1, nil), nil)
		createAGYFixture(t, path, map[string]string{agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(topic)})
		updated, err := RefreshAGYAccountIfActiveAt(path, &TokenFile{AccessToken: "same-access", RefreshToken: "new-refresh"})
		if err != nil || !updated {
			t.Fatalf("access-token fallback = %v, %v; want true", updated, err)
		}
	})
}

func TestAGYMalformedDataAndMissingDatabaseNeverCreateFiles(t *testing.T) {
	t.Run("malformed topic base64", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.vscdb")
		createAGYFixture(t, path, map[string]string{agyOAuthTokenItemKey: "%%%"})
		if _, err := LoadAGYCredentialAt(path); err == nil {
			t.Fatal("LoadAGYCredentialAt() accepted malformed Topic base64")
		}
	})

	t.Run("malformed topic protobuf", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.vscdb")
		createAGYFixture(t, path, map[string]string{agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString([]byte{0x0a, 0x05, 0x01})})
		if _, err := LoadAGYCredentialAt(path); err == nil {
			t.Fatal("LoadAGYCredentialAt() accepted malformed Topic protobuf")
		}
	})

	t.Run("malformed nested OAuthTokenInfo base64", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.vscdb")
		row := appendStringField(nil, 1, "not-base64")
		topic := topicEntryFixture(agyOAuthTokenInfoSentinel, row, nil)
		createAGYFixture(t, path, map[string]string{agyOAuthTokenItemKey: base64.StdEncoding.EncodeToString(topic)})
		if _, err := LoadAGYCredentialAt(path); err == nil {
			t.Fatal("LoadAGYCredentialAt() accepted malformed OAuthTokenInfo base64")
		}
	})

	t.Run("invalid schema", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.vscdb")
		createInvalidAGYFixture(t, path)
		err := ApplyAccountToAGYAt(path, &TokenFile{AccessToken: "new-access"})
		if err == nil {
			t.Fatal("ApplyAccountToAGYAt() accepted invalid ItemTable schema")
		}
	})

	t.Run("missing database", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing", "state.vscdb")
		if err := ApplyAccountToAGYAt(path, &TokenFile{AccessToken: "new-access"}); !errors.Is(err, ErrAGYStateDBNotFound) {
			t.Fatalf("ApplyAccountToAGYAt() missing path error = %v, want ErrAGYStateDBNotFound", err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("missing database was created, stat error = %v", err)
		}
		credential, err := LoadAGYCredentialAt(path)
		if err != nil || credential != nil {
			t.Fatalf("LoadAGYCredentialAt() missing path = %+v, %v", credential, err)
		}
		updated, err := RefreshAGYAccountIfActiveAt(path, &TokenFile{})
		if err != nil || updated {
			t.Fatalf("RefreshAGYAccountIfActiveAt() missing path = %v, %v; want false, nil", updated, err)
		}
	})
}

func agyFixturePath(home, profile string) string {
	return filepath.Join(home, ".config", profile, "User", "globalStorage", "state.vscdb")
}

func createAGYFixture(t *testing.T, path string, items map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	db, err := openFixtureDB(path)
	if err != nil {
		t.Fatalf("open fixture database: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE ItemTable (key TEXT PRIMARY KEY, value BLOB)`); err != nil {
		db.Close()
		t.Fatalf("create ItemTable: %v", err)
	}
	for key, value := range items {
		if _, err := db.Exec(`INSERT INTO ItemTable (key, value) VALUES (?, ?)`, key, value); err != nil {
			db.Close()
			t.Fatalf("insert fixture item %q: %v", key, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close fixture database: %v", err)
	}
}

func createInvalidAGYFixture(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create invalid fixture directory: %v", err)
	}
	db, err := openFixtureDB(path)
	if err != nil {
		t.Fatalf("open invalid fixture database: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE ItemTable (wrong TEXT)`); err != nil {
		db.Close()
		t.Fatalf("create invalid ItemTable: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close invalid fixture database: %v", err)
	}
}

func openFixtureDB(path string) (*sql.DB, error) {
	dsn := (&url.URL{Scheme: "file", Path: path}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func readAGYItem(t *testing.T, path, key string) string {
	t.Helper()
	db, err := openFixtureDB(path)
	if err != nil {
		t.Fatalf("open database to read %q: %v", key, err)
	}
	defer db.Close()
	value, found, err := readItemValue(db, key)
	if err != nil || !found {
		t.Fatalf("read item %q: found=%v err=%v", key, found, err)
	}
	return value
}

func decodeAGYTopic(t *testing.T, path string) []byte {
	t.Helper()
	encoded := readAGYItem(t, path, agyOAuthTokenItemKey)
	decoded, err := decodeBase64(encoded, "test Topic")
	if err != nil {
		t.Fatalf("decode Topic: %v", err)
	}
	return decoded
}

func topicEntryByKey(t *testing.T, topic []byte, wantKey string) []byte {
	t.Helper()
	parts, err := parseWireMessage(topic)
	if err != nil {
		t.Fatalf("parse Topic: %v", err)
	}
	for _, part := range parts {
		if part.number != 1 || part.typ != protowire.BytesType {
			continue
		}
		entry, err := fieldBytes(part)
		if err != nil {
			t.Fatalf("decode Topic entry: %v", err)
		}
		entryParts, err := parseWireMessage(entry)
		if err != nil {
			t.Fatalf("parse Topic entry: %v", err)
		}
		key, found, err := stringField(entryParts, 1)
		if err != nil {
			t.Fatalf("read Topic entry key: %v", err)
		}
		if found && key == wantKey {
			return entry
		}
	}
	t.Fatalf("Topic entry %q not found", wantKey)
	return nil
}

func userStatusFixture(email string) []byte {
	var status []byte
	status = appendVarintField(status, 2, 1)
	status = appendStringField(status, 3, "status-field-3")
	status = appendStringField(status, 7, email)
	status = appendBytesField(status, 33, []byte("entitlement-unknown"))
	status = appendBytesField(status, 36, []byte("project-unknown"))
	return status
}

func oauthInfoFixture(t *testing.T, access, refresh, expiry string, gcp bool) []byte {
	t.Helper()
	var timestamp []byte
	if expiry != "" {
		parsed, err := time.Parse(time.RFC3339, expiry)
		if err != nil {
			t.Fatalf("parse fixture expiry: %v", err)
		}
		timestamp = appendVarintField(nil, 1, uint64(parsed.Unix()))
		timestamp = append(timestamp, appendVarintField(nil, 2, uint64(parsed.Nanosecond()))...)
	}
	return oauthInfoFixtureWithTimestamp(access, refresh, timestamp, gcp, nil)
}

func oauthInfoFixtureWithTimestamp(access, refresh string, timestamp []byte, gcp bool, unknown []byte) []byte {
	var info []byte
	info = appendStringField(info, 1, access)
	info = appendStringField(info, 2, "OldType")
	if refresh != "" {
		info = appendStringField(info, 3, refresh)
	}
	if timestamp != nil {
		info = appendBytesField(info, 4, timestamp)
	}
	if gcp {
		info = appendVarintField(info, 6, 1)
	}
	info = append(info, unknown...)
	return info
}

func rowFixture(info []byte, etag int64, unknown []byte) []byte {
	row := appendStringField(nil, 1, base64.StdEncoding.EncodeToString(info))
	row = append(row, appendVarintField(nil, 2, uint64(etag))...)
	return append(row, unknown...)
}

func topicEntryFixture(key string, row []byte, unknown []byte) []byte {
	entry := appendStringField(nil, 1, key)
	if row != nil {
		entry = appendBytesField(entry, 2, row)
	}
	entry = append(entry, unknown...)
	return appendBytesField(nil, 1, entry)
}

func appendVarintField(data []byte, number protowire.Number, value uint64) []byte {
	data = protowire.AppendTag(data, number, protowire.VarintType)
	return protowire.AppendVarint(data, value)
}

func appendFixed64Field(data []byte, number protowire.Number, value uint64) []byte {
	data = protowire.AppendTag(data, number, protowire.Fixed64Type)
	return protowire.AppendFixed64(data, value)
}

func rawWireField(fields []wireField, number protowire.Number, typ protowire.Type) []byte {
	for _, field := range fields {
		if field.number == number && field.typ == typ {
			return field.raw
		}
	}
	return nil
}

func rawWireFieldMust(t *testing.T, data []byte, number protowire.Number, typ protowire.Type) []byte {
	t.Helper()
	fields, err := parseWireMessage(data)
	if err != nil {
		t.Fatalf("parse raw field message: %v", err)
	}
	return rawWireField(fields, number, typ)
}

func mustVarint(t *testing.T, field []byte) uint64 {
	t.Helper()
	parts, err := parseWireMessage(field)
	if err != nil || len(parts) != 1 {
		t.Fatalf("parse varint field: err=%v parts=%d", err, len(parts))
	}
	value, err := fieldVarint(parts[0])
	if err != nil {
		t.Fatalf("read varint field: %v", err)
	}
	return value
}
