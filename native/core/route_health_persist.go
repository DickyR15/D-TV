package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Route health persistence (phase 11): host success/failure is consistent
// across titles for the same source, so the in-memory providerEndpointHealth
// table is mirrored to <dataDir>/route_health.json. Only the
// "source|role|host" key and aggregate counters are stored — never a full
// URL, path, query or token. Entries decay away after 7 days without a new
// observation and the table is capped at 512 hosts.
const (
	routeHealthFileName    = "route_health.json"
	routeHealthMaxEntries  = 512
	routeHealthMaxAge      = 7 * 24 * time.Hour
	routeHealthDebounce    = 1500 * time.Millisecond
	routeHealthFileVersion = 1
)

type routeHealthEntry struct {
	AverageLatencyMs   int64  `json:"avgLatencyMs,omitempty"`
	Successes          uint64 `json:"successes,omitempty"`
	Failures           uint64 `json:"failures,omitempty"`
	ConsecutiveFailure uint32 `json:"consecutiveFailure,omitempty"`
	CooldownUntilUnix  int64  `json:"cooldownUntil,omitempty"`
	LastSuccessUnix    int64  `json:"lastSuccess,omitempty"`
	LastSeenUnix       int64  `json:"lastSeen,omitempty"`
}

type routeHealthFile struct {
	Version int                         `json:"version"`
	Entries map[string]routeHealthEntry `json:"entries"`
}

// routeHealthStore tracks load/debounce state per Downloader without adding
// fields to the Downloader struct (owned by app_runtime.go). One engine owns
// one Downloader for the process lifetime, so the registry stays tiny.
type routeHealthStore struct {
	mu     sync.Mutex
	loaded bool
	timer  *time.Timer
}

var routeHealthStores sync.Map // map[*Downloader]*routeHealthStore

func (d *Downloader) routeHealth() *routeHealthStore {
	if d == nil {
		return nil
	}
	store, _ := routeHealthStores.LoadOrStore(d, &routeHealthStore{})
	return store.(*routeHealthStore)
}

func (d *Downloader) routeHealthPath() string {
	if d == nil || strings.TrimSpace(d.cfg.dataDir) == "" {
		return ""
	}
	return filepath.Join(d.cfg.dataDir, routeHealthFileName)
}

// ensureRouteHealthLoaded lazily loads persisted health on first use
// (ordering or recording), which is effectively startup for playback.
// In-memory observations made before the load win over the file.
func (d *Downloader) ensureRouteHealthLoaded() {
	store := d.routeHealth()
	path := d.routeHealthPath()
	if store == nil || path == "" {
		return
	}
	store.mu.Lock()
	if store.loaded {
		store.mu.Unlock()
		return
	}
	store.loaded = true
	store.mu.Unlock()

	entries := loadRouteHealthFile(path, time.Now())
	if len(entries) == 0 {
		return
	}
	d.providerHealthMu.Lock()
	if d.providerHealth == nil {
		d.providerHealth = make(map[string]providerEndpointHealth)
	}
	for key, state := range entries {
		if _, exists := d.providerHealth[key]; !exists {
			d.providerHealth[key] = state
		}
	}
	pruneProviderHealthLocked(d.providerHealth, time.Now())
	d.providerHealthMu.Unlock()
}

// scheduleRouteHealthPersist debounces writes so a burst of probe results
// produces one file write.
func (d *Downloader) scheduleRouteHealthPersist() {
	store := d.routeHealth()
	if store == nil || d.routeHealthPath() == "" {
		return
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.timer != nil {
		store.timer.Stop()
	}
	store.timer = time.AfterFunc(routeHealthDebounce, func() {
		d.persistRouteHealth()
	})
}

// persistRouteHealth writes the current table atomically (tmp + rename,
// 0600). Errors are best-effort: health is a ranking hint, never a reason
// to fail playback.
func (d *Downloader) persistRouteHealth() {
	path := d.routeHealthPath()
	if path == "" {
		return
	}
	d.providerHealthMu.Lock()
	pruneProviderHealthLocked(d.providerHealth, time.Now())
	snapshot := make(map[string]providerEndpointHealth, len(d.providerHealth))
	for key, state := range d.providerHealth {
		snapshot[key] = state
	}
	d.providerHealthMu.Unlock()

	body, err := json.Marshal(routeHealthFile{
		Version: routeHealthFileVersion,
		Entries: routeHealthEntries(snapshot, time.Now()),
	})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0600); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
	}
}

func routeHealthEntries(states map[string]providerEndpointHealth, now time.Time) map[string]routeHealthEntry {
	entries := make(map[string]routeHealthEntry, len(states))
	for key, state := range states {
		if !validRouteHealthKey(key) {
			continue
		}
		lastSeen := state.LastSeen
		if lastSeen.IsZero() {
			lastSeen = state.LastSuccess
		}
		if !lastSeen.IsZero() && now.Sub(lastSeen) > routeHealthMaxAge {
			continue
		}
		entry := routeHealthEntry{
			AverageLatencyMs:   state.AverageLatency.Milliseconds(),
			Successes:          state.Successes,
			Failures:           state.Failures,
			ConsecutiveFailure: state.ConsecutiveFailure,
		}
		if state.CooldownUntil.After(now) {
			entry.CooldownUntilUnix = state.CooldownUntil.Unix()
		}
		if !state.LastSuccess.IsZero() {
			entry.LastSuccessUnix = state.LastSuccess.Unix()
		}
		if !lastSeen.IsZero() {
			entry.LastSeenUnix = lastSeen.Unix()
		}
		entries[key] = entry
	}
	return entries
}

func loadRouteHealthFile(path string, now time.Time) map[string]providerEndpointHealth {
	body, err := os.ReadFile(path)
	if err != nil || len(body) > 1<<20 {
		return nil
	}
	var file routeHealthFile
	if json.Unmarshal(body, &file) != nil || file.Version != routeHealthFileVersion {
		return nil
	}
	states := make(map[string]providerEndpointHealth, len(file.Entries))
	for key, entry := range file.Entries {
		if !validRouteHealthKey(key) {
			continue
		}
		state := providerEndpointHealth{
			AverageLatency:     time.Duration(max(entry.AverageLatencyMs, 0)) * time.Millisecond,
			Successes:          entry.Successes,
			Failures:           entry.Failures,
			ConsecutiveFailure: entry.ConsecutiveFailure,
		}
		if entry.LastSuccessUnix > 0 {
			state.LastSuccess = time.Unix(entry.LastSuccessUnix, 0)
		}
		if entry.LastSeenUnix > 0 {
			state.LastSeen = time.Unix(entry.LastSeenUnix, 0)
		} else {
			state.LastSeen = state.LastSuccess
		}
		// Decay: stale observations are dropped entirely; an expired
		// cooldown no longer suppresses the host.
		if state.LastSeen.IsZero() || now.Sub(state.LastSeen) > routeHealthMaxAge {
			continue
		}
		if entry.CooldownUntilUnix > now.Unix() {
			state.CooldownUntil = time.Unix(entry.CooldownUntilUnix, 0)
		}
		states[key] = state
	}
	pruneProviderHealthLocked(states, now)
	return states
}

// validRouteHealthKey accepts only "source|role|host" with a bare hostname,
// so a corrupted/hand-edited file can never smuggle a URL or token back in.
func validRouteHealthKey(key string) bool {
	parts := strings.Split(key, "|")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" || strings.ContainsAny(part, "/?#@:\\ \t") {
			return false
		}
	}
	return true
}

// pruneProviderHealthLocked drops entries older than the decay window and
// caps the table at routeHealthMaxEntries, keeping the most recently seen.
// Caller must hold providerHealthMu (or own the map exclusively).
func pruneProviderHealthLocked(states map[string]providerEndpointHealth, now time.Time) {
	for key, state := range states {
		lastSeen := state.LastSeen
		if lastSeen.IsZero() {
			lastSeen = state.LastSuccess
		}
		if !lastSeen.IsZero() && now.Sub(lastSeen) > routeHealthMaxAge {
			delete(states, key)
		}
	}
	if len(states) <= routeHealthMaxEntries {
		return
	}
	type row struct {
		key      string
		lastSeen time.Time
	}
	rows := make([]row, 0, len(states))
	for key, state := range states {
		lastSeen := state.LastSeen
		if lastSeen.IsZero() {
			lastSeen = state.LastSuccess
		}
		rows = append(rows, row{key, lastSeen})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].lastSeen.After(rows[j].lastSeen) })
	for _, extra := range rows[routeHealthMaxEntries:] {
		delete(states, extra.key)
	}
}
