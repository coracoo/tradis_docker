package settings

// Public Full/Community. Saved connections contain origin-bound encrypted keys;
// verification is authored only by a server-side probe of the saved revision.
import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"dockerpanel/backend/pkg/aihttp"
	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/secrets"
)

const aiSavedConnectionsKey = "ai_saved_connections_v1"

var ErrAIConnectionConflict = errors.New("连接已更新，请重新打开后再保存")
var ErrAIConnectionInvalid = errors.New("请检查连接名称、服务地址和模型配置")
var ErrAIConnectionUnavailable = errors.New("模型连接不可用，请在设置中保存并测试连接")
var ErrAIConnectionDefault = errors.New("请先选择另一个默认连接")

type SavedAIConnection struct {
	ID            string  `json:"id"`
	Revision      string  `json:"revision"`
	Name          string  `json:"name"`
	BaseURL       string  `json:"baseUrl"`
	Protocol      string  `json:"protocol"`
	Model         string  `json:"model"`
	UtilityModel  string  `json:"utilityModel"`
	Temperature   float64 `json:"temperature"`
	MaxTokens     int     `json:"maxTokens"`
	APIKeySet     bool    `json:"apiKeySet"`
	Verified      bool    `json:"verified"`
	ToolsVerified bool    `json:"toolsVerified"`
	VerifiedAt    string  `json:"verifiedAt,omitempty"`
}
type SavedAIConnections struct {
	Revision  string              `json:"revision"`
	DefaultID string              `json:"defaultId"`
	Items     []SavedAIConnection `json:"items"`
}
type SavedAIConnectionUpdate struct {
	SavedAIConnection
	ExpectedRevision string  `json:"expectedRevision"`
	APIKey           *string `json:"apiKey"`
}
type savedAIRecord struct {
	SavedAIConnection
	Sealed string `json:"sealed,omitempty"`
	Origin string `json:"origin,omitempty"`
}
type savedAICatalog struct {
	Revision  string          `json:"revision"`
	DefaultID string          `json:"defaultId"`
	Items     []savedAIRecord `json:"items"`
}

func newAIConnectionRevision() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(value[:])
}
func readSavedAICatalog(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (savedAICatalog, error) {
	value := savedAICatalog{Revision: "initial", Items: []savedAIRecord{}}
	if database.GetDB() == nil {
		return value, sql.ErrConnDone
	}
	var raw string
	err := q.QueryRowContext(ctx, `SELECT value FROM global_settings WHERE key=?`, aiSavedConnectionsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return value, nil
	}
	if err != nil {
		return value, err
	}
	if json.Unmarshal([]byte(raw), &value) != nil || value.Revision == "" {
		return value, ErrAIConnectionUnavailable
	}
	return value, nil
}
func savedAIKey(record savedAIRecord) (string, error) {
	if record.Sealed == "" {
		return "", nil
	}
	origin, err := aiKeyOrigin(record.BaseURL)
	if err != nil || origin != record.Origin {
		return "", ErrAIConnectionUnavailable
	}
	key, err := secrets.Open(record.Sealed, aiSavedConnectionsKey+":"+record.ID+":"+origin)
	if err != nil {
		return "", ErrAIConnectionUnavailable
	}
	return key, nil
}
func legacySavedAIConnection() (SavedAIConnection, error) {
	s, err := GetSettings()
	return SavedAIConnection{ID: "legacy", Revision: "legacy", Name: "默认连接", BaseURL: s.AiBaseUrl, Protocol: EffectiveAIProtocol(s), Model: s.AiModel, UtilityModel: s.AiUtilityModel, Temperature: s.AiTemperature, MaxTokens: s.AiMaxTokens, APIKeySet: s.AiApiKeySet}, err
}

// MigrateLegacySavedAIConnection materializes the previous scalar configuration
// once at startup. It never probes a provider or changes an existing default.
// All reads and writes share the writer transaction, including plaintext key
// encryption, so a failed upgrade leaves the old configuration usable on retry.
func MigrateLegacySavedAIConnection(ctx context.Context) error {
	tx, value, err := savedAIWriter(ctx, "")
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if value.DefaultID != "" {
		return nil
	}
	snapshot, err := readAIKeySnapshot(tx)
	if err != nil {
		return err
	}
	item := SavedAIConnection{Name: "默认连接", BaseURL: strings.TrimSpace(snapshot.baseURL)}
	var temperature, maxTokens, enabled string
	err = tx.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT value FROM global_settings WHERE key='ai_protocol'), ''),
		COALESCE((SELECT value FROM global_settings WHERE key='ai_model'), ''),
		COALESCE((SELECT value FROM global_settings WHERE key='ai_utility_model'), ''),
		COALESCE((SELECT value FROM global_settings WHERE key='ai_temperature'), ''),
		COALESCE((SELECT value FROM global_settings WHERE key='ai_max_tokens'), ''),
		COALESCE((SELECT value FROM global_settings WHERE key='ai_enabled'), '')`).Scan(
		&item.Protocol, &item.Model, &item.UtilityModel, &temperature, &maxTokens, &enabled)
	if err != nil {
		return err
	}
	item.Protocol, item.Model, item.UtilityModel = strings.TrimSpace(item.Protocol), strings.TrimSpace(item.Model), strings.TrimSpace(item.UtilityModel)
	// An environment variable alone does not make a fresh install an existing
	// user configuration; import it only alongside saved connection settings.
	configured := item.Model != "" || item.UtilityModel != "" || strings.TrimSpace(snapshot.key) != "" || snapshot.anonymous == "true" || enabled == "true" || (item.BaseURL != "" && item.BaseURL != "https://api.openai.com/v1")
	if !configured {
		return nil
	}
	if item.Protocol == "" {
		item.Protocol = "openai-chat"
	}
	item.Temperature, err = strconv.ParseFloat(strings.TrimSpace(temperature), 64)
	if err != nil {
		item.Temperature = 0.7
	}
	item.MaxTokens, err = strconv.Atoi(strings.TrimSpace(maxTokens))
	if err != nil || item.MaxTokens <= 0 {
		item.MaxTokens = DefaultAIMaxTokens
	}
	origin, err := validateSavedAIProbe(item, nil)
	if err != nil {
		return err
	}
	key, err := resolveAIKeySnapshotForBaseURL(snapshot, item.BaseURL)
	if err != nil {
		return err
	}
	item.ID, item.Revision = "connection-"+newAIConnectionRevision(), newAIConnectionRevision()
	record := savedAIRecord{SavedAIConnection: item}
	if key != "" {
		record.Origin = origin
		record.Sealed, err = secrets.Seal(key, aiSavedConnectionsKey+":"+item.ID+":"+origin)
		if err != nil {
			return err
		}
		record.APIKeySet = true
	}
	// Old releases could store plaintext. Encrypt it within the same commit,
	// retaining any preexisting binding and every scalar connection setting.
	if strings.TrimSpace(snapshot.key) != "" && !secrets.IsSealed(snapshot.key) {
		sealed, scope, err := prepareAIKey(key, item.BaseURL)
		if err != nil {
			return err
		}
		if err := writeAIKeySetting(tx, "ai_api_key", sealed); err != nil {
			return err
		}
		if snapshot.scope == "" {
			if err := writeAIKeySetting(tx, aiKeyScopeSetting, scope); err != nil {
				return err
			}
		}
	}
	value.Items = append(value.Items, record)
	value.DefaultID = record.ID
	if err := writeSavedAICatalog(ctx, tx, value); err != nil {
		return err
	}
	return tx.Commit()
}

// validateSavedAIProbe validates only fields used by a harmless draft probe;
// display names and output budgets are not prerequisites for fetching models.
func validateSavedAIProbe(item SavedAIConnection, key *string) (string, error) {
	u, urlErr := url.Parse(item.BaseURL)
	_, endpointErr := aihttp.CompletionURL(item.BaseURL, item.Protocol)
	if len(item.BaseURL) > 2048 || len(item.Model) > 256 || len(item.UtilityModel) > 256 || strings.ContainsFunc(item.Model+item.UtilityModel, unicode.IsControl) || urlErr != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || endpointErr != nil || ValidateAIProtocol(item.Protocol) != nil || math.IsNaN(item.Temperature) || item.Temperature < 0 || item.Temperature > 2 {
		return "", ErrAIConnectionInvalid
	}
	if key != nil && (len(*key) > 8192 || strings.ContainsFunc(*key, unicode.IsControl)) {
		return "", ErrAIConnectionInvalid
	}
	origin, err := aiKeyOrigin(item.BaseURL)
	if err != nil {
		return "", ErrAIConnectionInvalid
	}
	return origin, nil
}

// ResolveSavedAIConnectionDraft never saves or verifies anything. A new draft
// is anonymous unless a key is provided explicitly. An existing draft may
// borrow only its own unchanged revision's credential at the bound origin.
func ResolveSavedAIConnectionDraft(ctx context.Context, input SavedAIConnectionUpdate) (Settings, string, error) {
	item := input.SavedAIConnection
	item.BaseURL, item.Model, item.UtilityModel, item.Protocol = strings.TrimSpace(item.BaseURL), strings.TrimSpace(item.Model), strings.TrimSpace(item.UtilityModel), strings.TrimSpace(item.Protocol)
	if item.Protocol == "" {
		item.Protocol = "openai-chat"
	}
	configured := Settings{AiBaseUrl: item.BaseURL, AiProtocol: item.Protocol, AiModel: item.Model, AiUtilityModel: item.UtilityModel, AiTemperature: item.Temperature, AiMaxTokens: item.MaxTokens}
	origin, err := validateSavedAIProbe(item, input.APIKey)
	if err != nil {
		return configured, "", err
	}
	var previous savedAIRecord
	if item.ID != "" {
		catalog, err := readSavedAICatalog(ctx, database.GetDB())
		if err != nil {
			return configured, "", err
		}
		for _, record := range catalog.Items {
			if record.ID == item.ID {
				previous = record
				break
			}
		}
		if item.ID == "legacy" && catalog.DefaultID == "" && item.Revision == "legacy" {
			if input.APIKey != nil {
				return configured, strings.TrimSpace(*input.APIKey), nil
			}
			key, err := GetAIAPIKeyForBaseURL(item.BaseURL)
			return configured, key, err
		}
		if previous.ID == "" || item.Revision == "" || previous.Revision != item.Revision {
			return configured, "", ErrAIConnectionConflict
		}
	}
	if input.APIKey != nil {
		return configured, strings.TrimSpace(*input.APIKey), nil
	}
	if previous.Sealed != "" && previous.Origin != origin {
		return configured, "", ErrAIKeyScopeMismatch
	}
	key, err := savedAIKey(previous)
	return configured, key, err
}
func ListSavedAIConnections(ctx context.Context) (SavedAIConnections, error) {
	value, err := readSavedAICatalog(ctx, database.GetDB())
	public := SavedAIConnections{Revision: value.Revision, DefaultID: value.DefaultID, Items: []SavedAIConnection{}}
	if err != nil {
		return public, err
	}
	if value.DefaultID == "" {
		legacy, err := legacySavedAIConnection()
		if err != nil {
			return public, err
		}
		if legacy.Model != "" || legacy.APIKeySet {
			public.DefaultID = "legacy"
			public.Items = append(public.Items, legacy)
		}
	}
	for _, record := range value.Items {
		item := record.SavedAIConnection
		item.APIKeySet = record.Sealed != ""
		public.Items = append(public.Items, item)
	}
	return public, nil
}
func ResolveSavedAIConnection(ctx context.Context, id string, verified bool) (Settings, string, SavedAIConnection, error) {
	s, err := GetSettings()
	if err != nil {
		return s, "", SavedAIConnection{}, err
	}
	value, err := readSavedAICatalog(ctx, database.GetDB())
	if err != nil {
		return s, "", SavedAIConnection{}, err
	}
	for _, record := range value.Items {
		if record.ID != id {
			continue
		}
		if verified && (!record.Verified || record.Model == "") {
			break
		}
		key, err := savedAIKey(record)
		s.AiBaseUrl, s.AiProtocol, s.AiModel, s.AiUtilityModel = record.BaseURL, record.Protocol, record.Model, record.UtilityModel
		s.AiTemperature, s.AiMaxTokens = record.Temperature, record.MaxTokens
		return s, key, record.SavedAIConnection, err
	}
	return s, "", SavedAIConnection{}, ErrAIConnectionUnavailable
}
func writeSavedAICatalog(ctx context.Context, tx *sql.Tx, value savedAICatalog) error {
	value.Revision = newAIConnectionRevision()
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO global_settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, aiSavedConnectionsKey, string(raw))
	return err
}
func savedAIWriter(ctx context.Context, expected string) (*sql.Tx, savedAICatalog, error) {
	tx, err := database.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, savedAICatalog{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE global_settings SET value=value WHERE key=?`, aiSavedConnectionsKey); err != nil {
		tx.Rollback()
		return nil, savedAICatalog{}, err
	}
	value, err := readSavedAICatalog(ctx, tx)
	if err == nil && expected != "" && value.Revision != expected {
		err = ErrAIConnectionConflict
	}
	if err != nil {
		tx.Rollback()
		return nil, value, err
	}
	return tx, value, nil
}
func writeDefaultSavedAI(tx *sql.Tx, record savedAIRecord) error {
	key, err := savedAIKey(record)
	if err != nil {
		return err
	}
	sealed, scope, err := prepareAIKey(key, record.BaseURL)
	if err != nil {
		return err
	}
	for _, pair := range [][2]string{
		{"ai_base_url", record.BaseURL}, {"ai_protocol", record.Protocol}, {"ai_model", record.Model}, {"ai_utility_model", record.UtilityModel},
		{"ai_temperature", strconv.FormatFloat(record.Temperature, 'f', -1, 64)}, {"ai_max_tokens", strconv.Itoa(record.MaxTokens)}, {"ai_api_key", sealed}, {aiKeyScopeSetting, scope}, {"ai_api_key_anonymous", strconv.FormatBool(key == "")},
	} {
		if err = writeAIKeySetting(tx, pair[0], pair[1]); err != nil {
			return err
		}
	}
	return nil
}
func SaveSavedAIConnection(ctx context.Context, input SavedAIConnectionUpdate) (SavedAIConnections, error) {
	item := input.SavedAIConnection
	item.Name, item.BaseURL, item.Model, item.UtilityModel = strings.TrimSpace(item.Name), strings.TrimSpace(item.BaseURL), strings.TrimSpace(item.Model), strings.TrimSpace(item.UtilityModel)
	origin, err := validateSavedAIProbe(item, input.APIKey)
	if err != nil || input.ExpectedRevision == "" || item.Name == "" || len(item.Name) > 120 || strings.ContainsFunc(item.Name, unicode.IsControl) || item.MaxTokens < 1 || item.MaxTokens > 2097152 {
		return SavedAIConnections{}, ErrAIConnectionInvalid
	}
	// Legacy credentials are copied only on an explicit save, never on a read.
	if item.ID == "legacy" && input.APIKey == nil {
		key, err := GetAIAPIKeyForBaseURL(item.BaseURL)
		if err != nil {
			return SavedAIConnections{}, err
		}
		input.APIKey = &key
	}
	tx, value, err := savedAIWriter(ctx, input.ExpectedRevision)
	if err != nil {
		return SavedAIConnections{}, err
	}
	defer tx.Rollback()
	index := -1
	previous := savedAIRecord{}
	for i, record := range value.Items {
		if record.ID == item.ID {
			index, previous = i, record
			break
		}
	}
	if item.ID != "" && item.ID != "legacy" && index < 0 {
		return SavedAIConnections{}, ErrAIConnectionConflict
	}
	if item.ID == "legacy" && value.DefaultID != "" {
		return SavedAIConnections{}, ErrAIConnectionConflict
	}
	wasLegacy := item.ID == "legacy"
	if index < 0 {
		if len(value.Items) >= 64 {
			return SavedAIConnections{}, ErrAIConnectionInvalid
		}
		item.ID = "connection-" + newAIConnectionRevision()
	}
	record := savedAIRecord{SavedAIConnection: item, Sealed: previous.Sealed, Origin: previous.Origin}
	if input.APIKey != nil {
		key := strings.TrimSpace(*input.APIKey)
		record.Sealed, record.Origin = "", ""
		if key != "" {
			record.Origin = origin
			record.Sealed, err = secrets.Seal(key, aiSavedConnectionsKey+":"+item.ID+":"+origin)
			if err != nil {
				return SavedAIConnections{}, err
			}
		}
	} else if record.Sealed != "" && record.Origin != origin {
		return SavedAIConnections{}, ErrAIKeyScopeMismatch
	}
	oldKey, _ := savedAIKey(previous)
	newKey, err := savedAIKey(record)
	if err != nil {
		return SavedAIConnections{}, err
	}
	unchanged := index >= 0 && oldKey == newKey && previous.BaseURL == record.BaseURL && previous.Protocol == record.Protocol && previous.Model == record.Model && previous.UtilityModel == record.UtilityModel && previous.Temperature == record.Temperature && previous.MaxTokens == record.MaxTokens
	record.Verified, record.ToolsVerified, record.VerifiedAt = false, false, ""
	if unchanged {
		record.Verified, record.ToolsVerified, record.VerifiedAt = previous.Verified, previous.ToolsVerified, previous.VerifiedAt
	}
	record.Revision = newAIConnectionRevision()
	if unchanged {
		record.Revision = previous.Revision
	}
	record.APIKeySet = record.Sealed != ""
	if index < 0 {
		value.Items = append(value.Items, record)
	} else {
		value.Items[index] = record
	}
	if wasLegacy {
		value.DefaultID = record.ID
	}
	if value.DefaultID == record.ID {
		if err = writeDefaultSavedAI(tx, record); err != nil {
			return SavedAIConnections{}, err
		}
	}
	if err = writeSavedAICatalog(ctx, tx, value); err != nil {
		return SavedAIConnections{}, err
	}
	if err = tx.Commit(); err != nil {
		return SavedAIConnections{}, err
	}
	return ListSavedAIConnections(ctx)
}
func VerifySavedAIConnection(ctx context.Context, id, revision string, verified, tools bool) error {
	tx, value, err := savedAIWriter(ctx, "")
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := range value.Items {
		record := &value.Items[i]
		if record.ID != id {
			continue
		}
		if record.Revision != revision {
			return ErrAIConnectionConflict
		}
		record.Verified, record.ToolsVerified, record.VerifiedAt = verified, verified && tools, ""
		if verified {
			record.VerifiedAt = time.Now().UTC().Format(time.RFC3339)
		}
		if err = writeSavedAICatalog(ctx, tx, value); err != nil {
			return err
		}
		return tx.Commit()
	}
	return ErrAIConnectionUnavailable
}
func ChangeSavedAIConnection(ctx context.Context, id, revision string, remove bool) (SavedAIConnections, error) {
	if revision == "" {
		return SavedAIConnections{}, ErrAIConnectionConflict
	}
	tx, value, err := savedAIWriter(ctx, revision)
	if err != nil {
		return SavedAIConnections{}, err
	}
	defer tx.Rollback()
	found := false
	for i, record := range value.Items {
		if record.ID != id {
			continue
		}
		found = true
		if remove {
			if value.DefaultID == id {
				return SavedAIConnections{}, ErrAIConnectionDefault
			}
			value.Items = append(value.Items[:i], value.Items[i+1:]...)
		} else {
			if !record.Verified {
				return SavedAIConnections{}, ErrAIConnectionUnavailable
			}
			if err = writeDefaultSavedAI(tx, record); err != nil {
				return SavedAIConnections{}, err
			}
			value.DefaultID = id
		}
		break
	}
	if !found {
		return SavedAIConnections{}, ErrAIConnectionUnavailable
	}
	if err = writeSavedAICatalog(ctx, tx, value); err != nil {
		return SavedAIConnections{}, err
	}
	if err = tx.Commit(); err != nil {
		return SavedAIConnections{}, err
	}
	return ListSavedAIConnections(ctx)
}
