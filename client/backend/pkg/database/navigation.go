package database

// Public Full/Community: local navigation ownership and lifecycle only.
import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type NavigationQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type NavigationPolicy struct {
	ports   map[int]struct{}
	sources map[string]struct{}
}

// ExplicitNavigationPorts intentionally excludes implicit HTTP/HTTPS defaults.
// URL hosts may be LAN or WAN; navigation belongs to this panel's local scope.
func ExplicitNavigationPorts(rawURLs ...string) []int {
	var ports []int
	seen := make(map[int]bool)
	for _, raw := range rawURLs {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || u.Hostname() == "" {
			continue
		}
		port, err := strconv.Atoi(u.Port())
		if err == nil && port >= 1 && port <= 65535 && !seen[port] {
			ports = append(ports, port)
			seen[port] = true
		}
	}
	return ports
}

func (p NavigationPolicy) PortOccupied(port int) bool { _, occupied := p.ports[port]; return occupied }

func (p NavigationPolicy) SourceSuppressed(sources ...string) bool {
	for _, source := range sources {
		if _, blocked := p.sources[strings.TrimSpace(source)]; blocked {
			return true
		}
	}
	return false
}

func (p NavigationPolicy) URLOccupied(rawURLs ...string) bool {
	for _, port := range ExplicitNavigationPorts(rawURLs...) {
		if p.PortOccupied(port) {
			return true
		}
	}
	return false
}

func LoadNavigationPolicy(ctx context.Context, q NavigationQuery) (NavigationPolicy, error) {
	p := NavigationPolicy{ports: make(map[int]struct{}), sources: make(map[string]struct{})}
	rows, err := q.QueryContext(ctx, `SELECT COALESCE(url,''),COALESCE(lan_url,''),COALESCE(wan_url,'') FROM navigation_items WHERE is_auto=0`)
	if err != nil {
		return p, err
	}
	for rows.Next() {
		var advertised, lan, wan string
		if err = rows.Scan(&advertised, &lan, &wan); err != nil {
			rows.Close()
			return p, err
		}
		for _, port := range ExplicitNavigationPorts(advertised, lan, wan) {
			p.ports[port] = struct{}{}
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return p, err
	}
	rows, err = q.QueryContext(ctx, `SELECT source_key FROM navigation_hidden_sources`)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var source string
		if err = rows.Scan(&source); err != nil {
			return p, err
		}
		p.sources[source] = struct{}{}
	}
	return p, rows.Err()
}

func SuppressManualNavigationDuplicatesTx(ctx context.Context, tx *sql.Tx) error {
	policy, err := LoadNavigationPolicy(ctx, tx)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,COALESCE(url,''),COALESCE(lan_url,''),COALESCE(wan_url,''),COALESCE(container_id,'') FROM navigation_items WHERE is_auto=1 AND COALESCE(hidden_reason,'') NOT IN ('manual','navigation_merged')`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		var advertised, lan, wan, source string
		if err = rows.Scan(&id, &advertised, &lan, &wan, &source); err != nil {
			rows.Close()
			return err
		}
		if policy.URLOccupied(advertised, lan, wan) || policy.SourceSuppressed(source) {
			ids = append(ids, id)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err = tx.ExecContext(ctx, `UPDATE navigation_items SET is_deleted=1,hidden_reason='manual_port',updated_at=CURRENT_TIMESTAMP WHERE id=? AND is_auto=1`, id); err != nil {
			return err
		}
	}
	return nil
}

// MaintainNavigationItems uses the same IMMEDIATE transaction as manual writes
// and late AI commits. It never removes a manual or currently visible item.
func MaintainNavigationItems(ctx context.Context, days int) error {
	if days < 1 || days > 365 {
		return fmt.Errorf("navigation retention must be between 1 and 365 days")
	}
	if db == nil {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = SuppressManualNavigationDuplicatesTx(ctx, tx); err != nil {
		return err
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour).Format(time.RFC3339Nano)
	// Only deliberate user hides remain suppressed after their display record
	// expires. Lifecycle failures may recover, and port ownership is rechecked.
	if _, err = tx.ExecContext(ctx, `INSERT INTO navigation_hidden_sources(source_key,hidden_at)
		SELECT container_id,hidden_at FROM navigation_items WHERE is_auto=1 AND is_deleted=1 AND hidden_reason='manual'
		AND trim(COALESCE(container_id,''))!='' AND julianday(hidden_at)<julianday(?)
		ON CONFLICT(source_key) DO NOTHING`, cutoff); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM navigation_items WHERE is_auto=1 AND is_deleted=1 AND julianday(hidden_at)<julianday(?)`, cutoff); err != nil {
		return err
	}
	return tx.Commit()
}

func createNavigationMaintenanceSchema() error {
	_, err := db.Exec(`UPDATE navigation_items SET hidden_at=COALESCE(updated_at,created_at,CURRENT_TIMESTAMP) WHERE is_deleted=1 AND hidden_at IS NULL;
		CREATE TABLE IF NOT EXISTS navigation_hidden_sources(source_key TEXT PRIMARY KEY,hidden_at DATETIME NOT NULL);
		CREATE INDEX IF NOT EXISTS idx_navigation_hidden_retention ON navigation_items(is_auto,is_deleted,hidden_at);
		CREATE TRIGGER IF NOT EXISTS navigation_hidden_at_insert AFTER INSERT ON navigation_items WHEN NEW.is_deleted=1
		BEGIN UPDATE navigation_items SET hidden_at=COALESCE(NEW.hidden_at,NEW.updated_at,NEW.created_at,CURRENT_TIMESTAMP) WHERE id=NEW.id; END;
		CREATE TRIGGER IF NOT EXISTS navigation_hidden_at_transition AFTER UPDATE OF is_deleted ON navigation_items WHEN NEW.is_deleted!=OLD.is_deleted
		BEGIN UPDATE navigation_items SET hidden_at=CASE WHEN NEW.is_deleted=1 THEN CURRENT_TIMESTAMP ELSE NULL END WHERE id=NEW.id; END;`)
	return err
}
