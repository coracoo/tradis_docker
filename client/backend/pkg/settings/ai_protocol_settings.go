package settings

// Public Full/Community configuration; keys remain sealed in the existing
// store. Origin bindings prevent a preset from moving a key to another service.
import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strings"

	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/secrets"
)

var ErrAIProtocolInvalid = errors.New("模型接口类型无效")
var ErrAIKeyScopeMismatch = errors.New("已保存的密钥属于其他服务，请为当前服务填写密钥")

func EffectiveAIProtocol(s Settings) string {
	if protocol := strings.TrimSpace(s.AiProtocol); protocol != "" {
		return protocol
	}
	return "openai-chat"
}

func ValidateAIProtocol(protocol string) error {
	switch strings.TrimSpace(protocol) {
	case "", "openai-chat", "openai-responses", "anthropic-messages":
		return nil
	default:
		return ErrAIProtocolInvalid
	}
}

type aiKeyScope struct {
	Origin string `json:"origin"`
	Digest string `json:"digest"`
}

const (
	aiKeyScopeSetting            = "ai_api_key_scope_v1"
	aiEnvironmentKeyScopeSetting = "ai_api_key_env_scope_v1"
)

type aiKeySnapshot struct {
	key, scope, environmentScope, baseURL string
	anonymous                             string
}

type aiKeySnapshotReader interface {
	QueryRow(string, ...any) *sql.Row
}

// One statement keeps the credential, binding and legacy endpoint in the same
// SQLite snapshot, including when another request replaces them concurrently.
func readAIKeySnapshot(reader aiKeySnapshotReader) (aiKeySnapshot, error) {
	var snapshot aiKeySnapshot
	err := reader.QueryRow(`SELECT
		COALESCE((SELECT value FROM global_settings WHERE key='ai_api_key'), ''),
		COALESCE((SELECT value FROM global_settings WHERE key='ai_api_key_scope_v1'), ''),
		COALESCE((SELECT value FROM global_settings WHERE key='ai_api_key_env_scope_v1'), ''),
		COALESCE((SELECT value FROM global_settings WHERE key='ai_base_url'), ''),
		COALESCE((SELECT value FROM global_settings WHERE key='ai_api_key_anonymous'), '')`).Scan(
		&snapshot.key, &snapshot.scope, &snapshot.environmentScope, &snapshot.baseURL, &snapshot.anonymous)
	return snapshot, err
}

func aiKeyOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", ErrAIKeyScopeMismatch
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port != "" && !((u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80")) {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return u.Scheme + "://" + host, nil
}

func aiKeyDigest(key string) string {
	digest := sha256.Sum256([]byte(key))
	return hex.EncodeToString(digest[:])
}

func resolveAIKeyScope(raw, key, legacyBaseURL string) (aiKeyScope, error) {
	var scope aiKeyScope
	if raw != "" {
		if json.Unmarshal([]byte(raw), &scope) != nil || scope.Digest != aiKeyDigest(key) {
			return scope, ErrAIKeyScopeMismatch
		}
		origin, err := aiKeyOrigin(scope.Origin)
		if err != nil || origin != scope.Origin {
			return scope, ErrAIKeyScopeMismatch
		}
		return scope, nil
	}
	// Legacy keys belong to the saved service, never to a draft request URL.
	origin, err := aiKeyOrigin(legacyBaseURL)
	return aiKeyScope{Origin: origin, Digest: aiKeyDigest(key)}, err
}

func readAIKeyScope(key string) (aiKeyScope, error) {
	db := database.GetDB()
	if db == nil {
		return aiKeyScope{}, sql.ErrConnDone
	}
	snapshot, err := readAIKeySnapshot(db)
	if err != nil {
		return aiKeyScope{}, err
	}
	return resolveAIKeyScope(snapshot.scope, key, snapshot.baseURL)
}

func openAIStoredKey(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	if !secrets.IsSealed(raw) {
		if !secrets.Available() {
			return "", ErrSensitiveValueRequiresReentry
		}
		return strings.TrimSpace(raw), nil
	}
	key, err := secrets.Open(raw, sensitiveSettingContext("ai_api_key"))
	if err != nil {
		return "", ErrSensitiveValueRequiresReentry
	}
	return strings.TrimSpace(key), nil
}

func GetAIAPIKeyForBaseURL(baseURL string) (string, error) {
	db := database.GetDB()
	if db == nil {
		return "", sql.ErrConnDone
	}
	snapshot, err := readAIKeySnapshot(db)
	if err != nil {
		return "", err
	}
	return resolveAIKeySnapshotForBaseURL(snapshot, baseURL)
}

// Shared by normal reads and the upgrade transaction. Resolving a snapshot
// never changes a credential, its origin binding, or the anonymous preference.
func resolveAIKeySnapshotForBaseURL(snapshot aiKeySnapshot, baseURL string) (string, error) {
	key, keyErr := openAIStoredKey(snapshot.key)
	if keyErr != nil {
		return "", keyErr
	}
	rawScope := snapshot.scope
	if key == "" && snapshot.anonymous == "true" {
		return "", nil
	}
	if key == "" {
		key, _ = environmentAIKey()
		rawScope = snapshot.environmentScope
		// Upgrade the previous shared environment binding without rebinding it
		// to the current endpoint after a preset change.
		if rawScope == "" && snapshot.scope != "" && strings.TrimSpace(snapshot.key) == "" {
			rawScope = snapshot.scope
		}
	}
	if key == "" {
		return "", keyErr
	}
	wanted, err := aiKeyOrigin(baseURL)
	if err != nil {
		return "", err
	}
	scope, err := resolveAIKeyScope(rawScope, key, snapshot.baseURL)
	if err != nil || scope.Origin != wanted {
		return "", ErrAIKeyScopeMismatch
	}
	return key, nil
}

// ResolveAIAPIKeyForBaseURL permits anonymous unified API connections. The
// strict getter remains available for draft requests that reuse a saved key.
// Storage and decryption failures must never become anonymous success.
func ResolveAIAPIKeyForBaseURL(baseURL string) (string, error) {
	key, err := GetAIAPIKeyForBaseURL(baseURL)
	if errors.Is(err, ErrAIKeyScopeMismatch) {
		return "", nil
	}
	return key, err
}

func prepareAIKey(value, baseURL string) (sealed, scopeJSON string, err error) {
	value = strings.TrimSpace(value)
	if value != "" {
		origin, err := aiKeyOrigin(baseURL)
		if err != nil {
			return "", "", err
		}
		sealed, err = secrets.Seal(value, sensitiveSettingContext("ai_api_key"))
		if err != nil {
			return "", "", err
		}
		raw, err := json.Marshal(aiKeyScope{Origin: origin, Digest: aiKeyDigest(value)})
		if err != nil {
			return "", "", err
		}
		scopeJSON = string(raw)
	}
	return sealed, scopeJSON, nil
}

func writeAIKeySetting(tx *sql.Tx, key, value string) error {
	_, err := tx.Exec("INSERT INTO global_settings (key,value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}

func legacyAIKeyScope(key, baseURL string) string {
	// An invalid legacy endpoint remains unusable until an explicit key save.
	origin, _ := aiKeyOrigin(baseURL)
	raw, _ := json.Marshal(aiKeyScope{Origin: origin, Digest: aiKeyDigest(key)})
	return string(raw)
}

func beginAIKeySettingsUpdate(preserveDatabaseKey bool) (*sql.Tx, error) {
	db := database.GetDB()
	if db == nil {
		return nil, sql.ErrConnDone
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*sql.Tx, error) { _ = tx.Rollback(); return nil, err }
	// Acquire the SQLite writer before the snapshot to avoid a read-to-write
	// upgrade racing another settings save under WAL.
	if _, err := tx.Exec("UPDATE global_settings SET value=value WHERE key=?", aiKeyScopeSetting); err != nil {
		return fail(err)
	}
	snapshot, err := readAIKeySnapshot(tx)
	if err != nil {
		return fail(err)
	}
	if envKey, _ := environmentAIKey(); envKey != "" && snapshot.environmentScope == "" {
		raw := legacyAIKeyScope(envKey, snapshot.baseURL)
		var previous aiKeyScope
		if snapshot.scope != "" && (strings.TrimSpace(snapshot.key) == "" ||
			(json.Unmarshal([]byte(snapshot.scope), &previous) == nil && previous.Digest == aiKeyDigest(envKey))) {
			raw = snapshot.scope
		}
		if err := writeAIKeySetting(tx, aiEnvironmentKeyScopeSetting, raw); err != nil {
			return fail(err)
		}
	}
	if preserveDatabaseKey && strings.TrimSpace(snapshot.key) != "" {
		key, err := openAIStoredKey(snapshot.key)
		if err != nil {
			return fail(err)
		}
		if snapshot.scope == "" {
			if err := writeAIKeySetting(tx, aiKeyScopeSetting, legacyAIKeyScope(key, snapshot.baseURL)); err != nil {
				return fail(err)
			}
		}
		// Migrate plaintext inside this transaction without calling a helper
		// that queries or writes through another pooled connection.
		if !secrets.IsSealed(snapshot.key) {
			sealed, err := secrets.Seal(key, sensitiveSettingContext("ai_api_key"))
			if err != nil {
				return fail(err)
			}
			if err := writeAIKeySetting(tx, "ai_api_key", sealed); err != nil {
				return fail(err)
			}
		}
	}
	return tx, nil
}

// SetAIAPIKey changes a sealed key and its service binding atomically. The
// environment credential keeps its own binding when the database key clears.
func SetAIAPIKey(value, baseURL string) error {
	sealed, scopeJSON, err := prepareAIKey(value, baseURL)
	if err != nil {
		return err
	}
	tx, err := beginAIKeySettingsUpdate(false)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := writeAIKeySetting(tx, "ai_api_key_anonymous", "false"); err != nil {
		return err
	}
	if err := writeAIKeySetting(tx, "ai_api_key", sealed); err != nil {
		return err
	}
	if err := writeAIKeySetting(tx, aiKeyScopeSetting, scopeJSON); err != nil {
		return err
	}
	return tx.Commit()
}
