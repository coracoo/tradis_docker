package settings

// Public shared code: optional local GHCR acceleration in Full and Community.
import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/registryprobe"
)

type GHCRAcceleration struct {
	Enabled bool   `json:"enabled"`
	Mirror  string `json:"mirror"`
}

func NormalizeGHCRAcceleration(config GHCRAcceleration) (GHCRAcceleration, error) {
	config.Mirror = strings.TrimSpace(config.Mirror)
	if config.Mirror == "" && !config.Enabled {
		return config, nil
	}
	if len(config.Mirror) > 512 {
		return GHCRAcceleration{}, errors.New("GHCR 加速地址过长")
	}
	mirror, err := registryprobe.NormalizeURL(config.Mirror)
	if err != nil {
		return GHCRAcceleration{}, err
	}
	u, _ := url.Parse(mirror)
	if u.Hostname() == "ghcr.io" {
		return GHCRAcceleration{}, errors.New("请选择 GHCR 加速源；使用官方源请关闭加速")
	}
	config.Mirror = mirror
	return config, nil
}

func (config GHCRAcceleration) Resolve(image string) string {
	if !config.Enabled || config.Mirror == "" || !strings.HasPrefix(image, "ghcr.io/") {
		return image
	}
	return strings.TrimPrefix(config.Mirror, "https://") + strings.TrimPrefix(image, "ghcr.io")
}

func GetGHCRAcceleration(ctx context.Context) (GHCRAcceleration, error) {
	var config GHCRAcceleration
	db := database.GetDB()
	if db == nil {
		return config, nil
	}
	var raw string
	err := db.QueryRowContext(ctx, "SELECT value FROM global_settings WHERE key = ?", "ghcr_acceleration").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return config, nil
	}
	if err != nil {
		return config, err
	}
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return GHCRAcceleration{}, errors.New("GHCR 加速配置无效，请重新保存")
	}
	return NormalizeGHCRAcceleration(config)
}

func SaveGHCRAcceleration(ctx context.Context, config GHCRAcceleration) (GHCRAcceleration, error) {
	config, err := NormalizeGHCRAcceleration(config)
	if err != nil {
		return GHCRAcceleration{}, err
	}
	db := database.GetDB()
	if db == nil {
		return GHCRAcceleration{}, errors.New("设置数据库不可用")
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return GHCRAcceleration{}, err
	}
	_, err = db.ExecContext(ctx, "INSERT INTO global_settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", "ghcr_acceleration", string(raw))
	return config, err
}
