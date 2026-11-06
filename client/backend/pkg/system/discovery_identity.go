package system

// PUBLIC: shared local Docker navigation persistence for Full and Community.
import (
	"context"
	"database/sql"
	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/settings"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

type composeNavigationRecord struct {
	id                                      int
	key, advertised, lan, wan, hiddenReason string
}

const navHiddenReasonMerged = "navigation_merged"

type automaticNavigationIconKey struct{}

func automaticNavigationIconContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, automaticNavigationIconKey{}, true)
}

func navigationIconRedirectPolicy(ctx context.Context) func(*http.Request, []*http.Request) error {
	if blocked, _ := ctx.Value(automaticNavigationIconKey{}).(bool); blocked {
		return func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return nil
}

func aggregateComposeNavigationCandidates(candidates []navigationContainerCandidate) []navigationContainerCandidate {
	var grouped []navigationContainerCandidate
	indexes := make(map[string]int)
	for _, c := range candidates {
		service := composeServiceNavigationLabel(c)
		i, exists := indexes[service]
		if !exists {
			indexes[service] = len(grouped)
			c.ContainerAliases = []string{c.ContainerID}
			grouped = append(grouped, c)
			continue
		}
		previous := grouped[i]
		aliases := append(previous.ContainerAliases, c.ContainerID)
		running := c.State == "" || strings.EqualFold(c.State, "running")
		previousRunning := previous.State == "" || strings.EqualFold(previous.State, "running")
		if running && !previousRunning {
			grouped[i] = c
		} else if running && previousRunning {
			grouped[i].Ports = append(grouped[i].Ports, c.Ports...)
			grouped[i].PortSchemes = mergeNavigationPortSchemes(grouped[i].PortSchemes, c.PortSchemes)
		} else if !previousRunning {
			grouped[i].Ports = append(grouped[i].Ports, c.Ports...)
			grouped[i].PortSchemes = mergeNavigationPortSchemes(grouped[i].PortSchemes, c.PortSchemes)
			if strings.EqualFold(c.State, "paused") {
				grouped[i].State = c.State
			}
		}
		grouped[i].ContainerAliases = aliases
	}
	for i := range grouped {
		sort.Ints(grouped[i].Ports)
		grouped[i].Ports = dedupeSortedInts(grouped[i].Ports)
	}
	return grouped
}

func mergeNavigationPortSchemes(first, second map[int]string) map[int]string {
	merged := make(map[int]string, len(first)+len(second))
	for number, scheme := range first {
		merged[number] = scheme
	}
	for number, scheme := range second {
		if merged[number] == "" {
			merged[number] = scheme
		}
	}
	return merged
}

func navigationCandidateHasAlias(c navigationContainerCandidate, key string) bool {
	if key != "" && c.ContainerID == key {
		return true
	}
	for _, alias := range c.ContainerAliases {
		if key != "" && alias == key {
			return true
		}
	}
	return false
}

func composeNavigationRecords(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, project string, candidates []navigationContainerCandidate) ([]composeNavigationRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,COALESCE(container_id,''),COALESCE(url,''),COALESCE(lan_url,''),COALESCE(wan_url,''),COALESCE(hidden_reason,'') FROM navigation_items WHERE is_auto=1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	base := navigationComposeSourceKey(project)
	var records []composeNavigationRecord
	for rows.Next() {
		var r composeNavigationRecord
		if err = rows.Scan(&r.id, &r.key, &r.advertised, &r.lan, &r.wan, &r.hiddenReason); err != nil {
			return nil, err
		}
		belongs := base != "" && (r.key == base || strings.HasPrefix(r.key, base+":"))
		for _, c := range candidates {
			if navigationCandidateHasAlias(c, r.key) {
				belongs = true
			}
		}
		if belongs {
			records = append(records, r)
		}
	}
	return records, rows.Err()
}

func composeRecordCandidate(r composeNavigationRecord, project string, candidates []navigationContainerCandidate) int {
	if r.hiddenReason == navHiddenReasonMerged {
		return -1
	}
	for i, c := range candidates {
		if r.key == composeServiceNavigationSourceKey(project, composeServiceNavigationLabel(c)) || navigationCandidateHasAlias(c, r.key) {
			return i
		}
	}
	if r.key != navigationComposeSourceKey(project) {
		return -1
	}
	match := -1
	for i, c := range candidates {
		found := false
		for _, raw := range []string{r.lan, r.wan, r.advertised} {
			u, err := url.Parse(raw)
			if err != nil {
				continue
			}
			port, _ := strconv.Atoi(u.Port())
			for _, p := range c.Ports {
				if p == port {
					found = true
				}
			}
		}
		if found {
			if match >= 0 {
				return -1
			}
			match = i
		}
	}
	if match < 0 && len(candidates) == 1 {
		return 0
	}
	return match
}

func composeRecordPort(r composeNavigationRecord, c navigationContainerCandidate) int {
	knownMappedPort := false
	for index, raw := range []string{r.lan, r.wan, r.advertised} {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		p, _ := strconv.Atoi(u.Port())
		if index < 2 && p > 0 {
			knownMappedPort = true
		}
		for _, current := range c.Ports {
			if p == current {
				return p
			}
		}
	}
	// A custom reverse-proxy URL does not encode Docker's published port.
	// Without a persisted mapped endpoint, retain the already identified service.
	if !knownMappedPort && len(c.Ports) > 0 {
		return c.Ports[0]
	}
	return 0
}

// Prefer an established service key, then the earliest legacy ID. The retained
// endpoint must come from this same record; aliases cannot mask its removed port.
func composeCanonicalRecords(records []composeNavigationRecord, project string, candidates []navigationContainerCandidate) map[int]composeNavigationRecord {
	canonical := make(map[int]composeNavigationRecord)
	for _, r := range records {
		i := composeRecordCandidate(r, project, candidates)
		if i < 0 {
			continue
		}
		current, exists := canonical[i]
		key := composeServiceNavigationSourceKey(project, composeServiceNavigationLabel(candidates[i]))
		if !exists || (r.key == key && current.key != key) || ((r.key == key) == (current.key == key) && r.id < current.id) {
			canonical[i] = r
		}
	}
	return canonical
}

func navigationEndpoint(base string, port int) string {
	if strings.TrimSpace(base) == "" {
		return ""
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return stripTrailingPort(strings.TrimRight(base, "/")) + ":" + strconv.Itoa(port)
	}
	u.Host = net.JoinHostPort(u.Hostname(), strconv.Itoa(port))
	return u.String()
}

func navigationEndpointWithScheme(base string, port int, scheme string) string {
	endpoint := navigationEndpoint(base, port)
	if endpoint == "" || (scheme != "http" && scheme != "https") {
		return endpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" {
		return endpoint
	}
	u.Scheme = scheme
	return u.String()
}

func persistComposeNavigation(ctx context.Context, project string, candidates []navigationContainerCandidate, s settings.Settings, allowAsyncAI bool) bool {
	candidates = aggregateComposeNavigationCandidates(candidates)
	db := database.GetDB()
	if db == nil || ctx.Err() != nil {
		return false
	}
	policy, err := database.LoadNavigationPolicy(ctx, db)
	if err != nil {
		return false
	}
	for i := range candidates {
		var available []int
		if !policy.SourceSuppressed(navigationCandidateSources(candidates[i])...) {
			for _, port := range candidates[i].Ports {
				if !policy.PortOccupied(port) {
					available = append(available, port)
				}
			}
		}
		candidates[i].Ports = available
	}
	old, err := composeNavigationRecords(ctx, db, project, candidates)
	if err != nil {
		return false
	}
	ports := make([]int, len(candidates))
	schemes := make([]string, len(candidates))
	icons := make([]string, len(candidates))
	oldCanonical := composeCanonicalRecords(old, project, candidates)
	for i, c := range candidates {
		if c.State != "" && !strings.EqualFold(c.State, "running") {
			continue
		}
		r, identified := oldCanonical[i]
		if identified {
			ports[i] = composeRecordPort(r, c)
			schemes[i] = c.PortSchemes[ports[i]]
		}
		if ports[i] == 0 && !identified {
			if choice, ok := selectServiceWebPortChoiceContext(ctx, c, s); ok {
				ports[i] = choice.Port
				schemes[i] = choice.Scheme
			}
		}
	}
	// Preserve the legacy non-probing project fallback, without accepting failed HTTP probes.
	anyPort := false
	for _, p := range ports {
		anyPort = anyPort || p > 0
	}
	if !anyPort && len(old) == 0 && !shouldProbeWebPorts(s) {
		var running []navigationContainerCandidate
		for _, c := range candidates {
			if c.State == "" || strings.EqualFold(c.State, "running") {
				running = append(running, c)
			}
		}
		if choice, ok := selectBestNavigationPortChoiceContext(ctx, running, s); ok {
			for i, c := range candidates {
				if c.ContainerID == choice.Candidate.ContainerID {
					ports[i] = choice.Port
					schemes[i] = choice.Scheme
					break
				}
			}
		}
	}
	for i, c := range candidates {
		if ports[i] > 0 {
			existing := false
			for _, r := range old {
				existing = existing || composeRecordCandidate(r, project, candidates) == i
			}
			if !existing {
				iconCtx := automaticNavigationIconContext(ctx)
				icons[i] = cacheNavigationIconContext(iconCtx, normalizeAndResolveNavigationIconContext(iconCtx, "", navigationEndpointWithScheme(s.LanUrl, ports[i], schemes[i]), navigationEndpointWithScheme(s.WanUrl, ports[i], schemes[i])), composeServiceNavigationSourceKey(project, composeServiceNavigationLabel(c)))
			}
		}
	}
	if ctx.Err() != nil {
		return false
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false
	}
	defer tx.Rollback()
	records, err := composeNavigationRecords(ctx, tx, project, candidates)
	if err != nil {
		return false
	}
	// Re-evaluate existing endpoints from the transactional snapshot. User edits
	// made while probes ran must determine retention, not the earlier snapshot.
	canonical := composeCanonicalRecords(records, project, candidates)
	for i, r := range canonical {
		if candidates[i].State != "" && !strings.EqualFold(candidates[i].State, "running") {
			continue
		}
		ports[i] = composeRecordPort(r, candidates[i])
	}
	policy, err = database.LoadNavigationPolicy(ctx, tx)
	if err != nil {
		return false
	}
	for i, c := range candidates {
		r := canonical[i]
		if policy.SourceSuppressed(navigationCandidateSources(c)...) || policy.PortOccupied(ports[i]) || policy.URLOccupied(r.advertised, r.lan, r.wan) {
			ports[i] = 0
		}
	}
	seen := make([]bool, len(candidates))
	created := make(map[int]int)
	canonicalIDs := make(map[int]int)
	for i, r := range canonical {
		canonicalIDs[i] = r.id
	}
	manualServices := make(map[int]bool)
	for _, r := range records {
		i := composeRecordCandidate(r, project, candidates)
		if i >= 0 {
			if r.hiddenReason == navHiddenReasonManual {
				manualServices[i] = true
			}
		}
	}
	for _, r := range records {
		if r.hiddenReason == navHiddenReasonMerged {
			continue
		}
		i := composeRecordCandidate(r, project, candidates)
		reason := navHiddenReasonContainerMissing
		if i >= 0 {
			reason = navHiddenReasonContainerUnavailable
			if candidates[i].State != "" && !strings.EqualFold(candidates[i].State, "running") {
				reason = navigationHiddenReasonForContainerState(candidates[i].State)
			}
		}
		if i >= 0 && r.id != canonicalIDs[i] {
			_, err = tx.ExecContext(ctx, `UPDATE navigation_items SET is_deleted=1,hidden_reason=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`, navHiddenReasonMerged, r.id)
		} else if i < 0 || ports[i] == 0 {
			if i >= 0 {
				seen[i] = true
				if manualServices[i] {
					reason = navHiddenReasonManual
				}
				_, err = tx.ExecContext(ctx, `UPDATE navigation_items SET container_id=?,is_deleted=1,hidden_reason=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`, composeServiceNavigationSourceKey(project, composeServiceNavigationLabel(candidates[i])), reason, r.id)
			} else {
				_, err = tx.ExecContext(ctx, `UPDATE navigation_items SET is_deleted=1,hidden_reason=?,updated_at=CURRENT_TIMESTAMP WHERE id=? AND COALESCE(hidden_reason,'')!=?`, reason, r.id, navHiddenReasonManual)
			}
		} else {
			seen[i] = true
			if manualServices[i] {
				_, err = tx.ExecContext(ctx, `UPDATE navigation_items SET container_id=?,is_deleted=1,hidden_reason=? WHERE id=?`, composeServiceNavigationSourceKey(project, composeServiceNavigationLabel(candidates[i])), navHiddenReasonManual, r.id)
				if err != nil {
					return false
				}
				continue
			}
			// Preserve user presentation and URLs; only identity and lifecycle belong to discovery.
			_, err = tx.ExecContext(ctx, `UPDATE navigation_items SET container_id=?,is_deleted=CASE WHEN COALESCE(hidden_reason,'')=? THEN is_deleted ELSE 0 END,hidden_reason=CASE WHEN COALESCE(hidden_reason,'')=? THEN hidden_reason ELSE '' END,updated_at=CURRENT_TIMESTAMP WHERE id=?`, composeServiceNavigationSourceKey(project, composeServiceNavigationLabel(candidates[i])), navHiddenReasonManual, navHiddenReasonManual, r.id)
		}
		if err != nil {
			return false
		}
	}
	entryCount := 0
	for _, port := range ports {
		if port > 0 {
			entryCount++
		}
	}
	for i, c := range candidates {
		if seen[i] || ports[i] == 0 {
			continue
		}
		title := normalizeNavigationTitle(project)
		if entryCount > 1 {
			title = normalizeNavigationTitle(project + "-" + composeServiceNavigationLabel(c))
		}
		lan, wan := navigationEndpointWithScheme(s.LanUrl, ports[i], schemes[i]), navigationEndpointWithScheme(s.WanUrl, ports[i], schemes[i])
		endpoint := lan
		if endpoint == "" {
			endpoint = wan
		}
		result, insertErr := tx.ExecContext(ctx, `INSERT INTO navigation_items(title,url,lan_url,wan_url,icon,category,is_auto,container_id) VALUES(?,?,?,?,?,'未分类',1,?)`, title, endpoint, lan, wan, icons[i], composeServiceNavigationSourceKey(project, composeServiceNavigationLabel(c)))
		if insertErr != nil {
			return false
		}
		id, _ := result.LastInsertId()
		created[i] = int(id)
		for j, other := range candidates {
			if composeServiceNavigationLabel(other) == composeServiceNavigationLabel(c) {
				seen[j] = true
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return false
	}
	if allowAsyncAI {
		for i, id := range created {
			editionScheduleNavigationAIEnrichment(id, candidates[i].Labels, candidates[i].Image, s, false)
		}
	}
	return true
}
