package database

// Public Full/Community: automatic local navigation follows panel addresses.
import (
	"context"
	"database/sql"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// RefreshNavigationAddressesTx keeps the entry itself intact, including manual
// hides. Manually edited entries and independently configured URLs are retained.
func RefreshNavigationAddressesTx(ctx context.Context, tx *sql.Tx, lan, wan string) error {
	var oldLAN, oldWAN string
	for key, value := range map[string]*string{"lan_url": &oldLAN, "wan_url": &oldWAN} {
		if err := tx.QueryRowContext(ctx, `SELECT value FROM global_settings WHERE key=?`, key).Scan(value); err != nil && err != sql.ErrNoRows {
			return err
		}
	}
	type entry struct {
		id            int
		url, lan, wan string
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,COALESCE(url,''),COALESCE(lan_url,''),COALESCE(wan_url,'') FROM navigation_items WHERE is_auto=1`)
	if err != nil {
		return err
	}
	var entries []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.id, &e.url, &e.lan, &e.wan); err != nil {
			rows.Close()
			return err
		}
		entries = append(entries, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, e := range entries {
		port := 0
		for _, candidate := range []struct{ value, base string }{{e.lan, oldLAN}, {e.wan, oldWAN}, {e.url, oldLAN}, {e.url, oldWAN}} {
			if navigationAddressFollowsBase(candidate.value, candidate.base) {
				u, _ := url.Parse(candidate.value)
				port, _ = strconv.Atoi(u.Port())
				break
			}
		}
		if port == 0 {
			continue
		}
		newLAN := rebaseNavigationAddress(e.lan, oldLAN, lan, port)
		newWAN := rebaseNavigationAddress(e.wan, oldWAN, wan, port)
		advertised := e.url
		if advertised == "" || navigationAddressFollowsBase(advertised, oldLAN) || navigationAddressFollowsBase(advertised, oldWAN) {
			advertised = newLAN
			if advertised == "" {
				advertised = newWAN
			}
		}
		if advertised == e.url && newLAN == e.lan && newWAN == e.wan {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE navigation_items SET url=?,lan_url=?,wan_url=?,updated_at=CURRENT_TIMESTAMP WHERE id=? AND is_auto=1`, advertised, newLAN, newWAN, e.id); err != nil {
			return err
		}
	}
	return nil
}

func navigationAddressFollowsBase(value, base string) bool {
	u := navigationAddressURL(value)
	if u == nil {
		return false
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return false
	}
	// Old installations generated these before the LAN address was configured.
	ip := net.ParseIP(u.Hostname())
	if (strings.EqualFold(u.Hostname(), "localhost") || ip != nil && ip.IsLoopback()) && (u.Path == "" || u.Path == "/") && u.RawQuery == "" {
		return true
	}
	b := navigationAddressURL(base)
	return b != nil && strings.EqualFold(u.Hostname(), b.Hostname()) && strings.TrimRight(u.EscapedPath(), "/") == strings.TrimRight(b.EscapedPath(), "/") && u.RawQuery == b.RawQuery
}

func navigationAddressURL(value string) *url.URL {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}
	return u
}

func rebaseNavigationAddress(value, oldBase, newBase string, port int) string {
	if value != "" && !navigationAddressFollowsBase(value, oldBase) {
		return value
	}
	if strings.TrimSpace(newBase) == "" {
		return ""
	}
	b := navigationAddressURL(newBase)
	if b == nil {
		return value
	}
	if u := navigationAddressURL(value); u != nil {
		port, _ = strconv.Atoi(u.Port())
		// Keep the protocol discovered for the service when only the host changes.
		if old := navigationAddressURL(oldBase); old != nil && old.Scheme == b.Scheme {
			b.Scheme = u.Scheme
		}
	}
	b.Host = net.JoinHostPort(b.Hostname(), strconv.Itoa(port))
	return b.String()
}
