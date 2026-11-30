// Package geoip manages IPDB/MMDB databases and resolves client locations.
package geoip

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	ipdb "github.com/ipipdotnet/ipdb-go"
	"github.com/oschwald/geoip2-golang"
)

const versionLayout = "20060102T150405.000000000Z"

// ErrBusy is returned when an update for the same database is already running.
var ErrBusy = errors.New("database update already in progress")

type state struct {
	update  sync.Mutex
	query   sync.RWMutex
	current string
	ipdb    *ipdb.City
	mmdb    *geoip2.Reader
	pending *time.Time
}

type cacheEntry struct {
	country string
	region  string
	expires time.Time
}

// Manager owns downloadable geographic databases and location lookups.
type Manager struct {
	root   string
	store  ConfigStore
	logger *slog.Logger
	client *http.Client

	states map[string]*state

	ipinfo *http.Client

	cacheMu sync.Mutex
	cache   map[string]cacheEntry
}

// New creates a manager rooted at storageDir.
func New(storageDir string, st ConfigStore, logger *slog.Logger) *Manager {
	return &Manager{
		root:   storageDir,
		store:  st,
		logger: logger,
		client: &http.Client{
			Timeout: 5 * time.Minute,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many download redirects")
				}
				if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
					return errors.New("unsupported redirect scheme")
				}
				if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
					return errors.New("insecure download redirect")
				}
				return nil
			},
		},
		states: map[string]*state{"ipdb": {}, "mmdb": {}},
		ipinfo: &http.Client{Timeout: 8 * time.Second},
		cache:  make(map[string]cacheEntry),
	}
}

func (m *Manager) directory(kind string) string { return filepath.Join(m.root, "geodb", kind) }

// Start recovers published databases synchronously, then schedules hourly checks.
func (m *Manager) Start(ctx context.Context) {
	for _, kind := range []string{"ipdb", "mmdb"} {
		s := m.states[kind]
		s.update.Lock()
		if err := m.recoverType(kind); err != nil {
			m.logger.Warn("recover geographic database", "type", kind, "error", err)
		}
		s.update.Unlock()
		go m.loop(ctx, kind)
	}
}

func (m *Manager) loop(ctx context.Context, kind string) {
	m.check(ctx, kind)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.check(ctx, kind)
		}
	}
}

func (m *Manager) check(ctx context.Context, kind string) {
	if err := m.update(ctx, kind, true); err != nil && !errors.Is(err, ErrBusy) {
		m.logger.Warn("update geographic database", "type", kind, "error", err)
	}
}

// Update downloads and publishes a database immediately.
func (m *Manager) Update(ctx context.Context, kind string) error {
	return m.update(ctx, kind, false)
}

// Shutdown closes open database handles.
func (m *Manager) Shutdown() {
	for _, kind := range []string{"ipdb", "mmdb"} {
		s := m.states[kind]
		s.query.Lock()
		s.closeLocked()
		s.query.Unlock()
	}
}

func (m *Manager) recoverType(kind string) error {
	s := m.states[kind]
	s.query.Lock()
	defer s.query.Unlock()

	entries, err := os.ReadDir(m.directory(kind))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	selected := ""
	if err == nil {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() > entries[j].Name() })
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() {
				continue
			}
			if strings.HasPrefix(name, ".download-") && strings.HasSuffix(name, ".tmp") {
				if err := os.Remove(filepath.Join(m.directory(kind), name)); err != nil {
					m.logger.Warn("remove temporary geographic database", "error", err)
				}
				continue
			}
			if selected != "" || filepath.Ext(name) != "."+kind {
				continue
			}
			if _, err := versionTime(name, kind); err != nil {
				continue
			}
			filename := filepath.Join(m.directory(kind), name)
			if filename == s.current {
				selected = filename
				break
			}
			if err := validateDatabase(kind, filename); err != nil {
				m.logger.Warn("ignore invalid published database", "type", kind, "file", name, "error", err)
				continue
			}
			selected = filename
			break
		}
	}
	if selected == "" {
		fallback, err := findFallback(m.root, kind)
		if err != nil {
			if !os.IsNotExist(err) {
				return err
			}
			return nil
		}
		if fallback == s.current {
			return nil
		}
		if err := validateDatabase(kind, fallback); err != nil {
			m.logger.Warn("ignore invalid fallback database", "type", kind, "error", err)
			return nil
		}
		return s.openLocked(kind, fallback)
	}
	if selected != s.current {
		if err := s.openLocked(kind, selected); err != nil {
			return err
		}
	}
	name := filepath.Base(selected)
	at, err := versionTime(name, kind)
	if err != nil {
		return err
	}
	c, err := LoadConfig(context.Background(), m.store, kind)
	if err != nil {
		return err
	}
	previous, _ := time.Parse(time.RFC3339Nano, c.LastSuccessAt)
	if at.After(previous) {
		if err := SaveSuccess(context.Background(), m.store, kind, at); err != nil {
			s.pending = &at
			return err
		}
		s.pending = nil
	}
	m.cleanup(kind, selected)
	return nil
}

func versionTime(name, kind string) (time.Time, error) {
	return time.Parse(versionLayout, strings.TrimSuffix(name, "."+kind))
}

func findFallback(root, kind string) (string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	names := make([]string, 0)
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) == "."+kind {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		return "", os.ErrNotExist
	}
	sort.Strings(names)
	return filepath.Join(root, names[0]), nil
}

func (s *state) openLocked(kind, filename string) error {
	s.closeLocked()
	switch kind {
	case "ipdb":
		db, err := ipdb.NewCity(filename)
		if err != nil {
			return err
		}
		s.ipdb = db
	case "mmdb":
		db, err := geoip2.Open(filename)
		if err != nil {
			return err
		}
		s.mmdb = db
	default:
		return errors.New("unsupported database type")
	}
	s.current = filename
	return nil
}

func (s *state) closeLocked() {
	s.ipdb = nil
	if s.mmdb != nil {
		_ = s.mmdb.Close()
		s.mmdb = nil
	}
	s.current = ""
}

func (m *Manager) update(ctx context.Context, kind string, scheduled bool) error {
	s, ok := m.states[kind]
	if !ok {
		return errors.New("unsupported database type")
	}
	if !s.update.TryLock() {
		return ErrBusy
	}
	defer s.update.Unlock()

	if s.pending != nil {
		if err := SaveSuccess(ctx, m.store, kind, *s.pending); err != nil {
			return err
		}
		s.pending = nil
	}
	c, err := LoadConfig(ctx, m.store, kind)
	if err != nil {
		return err
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if scheduled && !due(c, time.Now()) {
		return nil
	}
	if c.DownloadURL == "" {
		return errors.New("download URL is empty")
	}
	if err := os.MkdirAll(m.directory(kind), 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(m.directory(kind), ".download-*.tmp")
	if err != nil {
		return err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	defer file.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.DownloadURL, nil)
	if err != nil {
		return err
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxDatabaseSize {
		return errors.New("database exceeds 256 MiB")
	}
	written, err := io.Copy(file, io.LimitReader(resp.Body, maxDatabaseSize+1))
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	if written == 0 || written > maxDatabaseSize {
		return errors.New("database is empty or exceeds 256 MiB")
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := validateDatabase(kind, temporary); err != nil {
		return fmt.Errorf("invalid %s database: %w", kind, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	at := time.Now().UTC()
	filename := filepath.Join(m.directory(kind), at.Format(versionLayout)+"."+kind)
	s.query.Lock()
	if err := os.Rename(temporary, filename); err != nil {
		s.query.Unlock()
		return err
	}
	if err := s.openLocked(kind, filename); err != nil {
		s.query.Unlock()
		return err
	}
	s.query.Unlock()
	if dir, err := os.Open(m.directory(kind)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	s.pending = &at
	if err := SaveSuccess(ctx, m.store, kind, at); err != nil {
		return fmt.Errorf("database published, but saving update time failed: %w", err)
	}
	s.pending = nil
	m.cleanup(kind, filename)
	m.logger.Info("updated geographic database", "type", kind)
	return nil
}

func due(c Config, now time.Time) bool {
	if c.DownloadURL == "" || c.UpdateIntervalHours <= 0 {
		return false
	}
	last, err := time.Parse(time.RFC3339Nano, c.LastSuccessAt)
	return err != nil || now.Sub(last) >= time.Duration(c.UpdateIntervalHours)*time.Hour
}

func (m *Manager) cleanup(kind, current string) {
	entries, err := os.ReadDir(m.directory(kind))
	if err != nil {
		return
	}
	for _, entry := range entries {
		filename := filepath.Join(m.directory(kind), entry.Name())
		if entry.IsDir() || filename == current || filepath.Ext(entry.Name()) != "."+kind {
			continue
		}
		if _, err := versionTime(entry.Name(), kind); err != nil {
			continue
		}
		if err := os.Remove(filename); err != nil {
			m.logger.Warn("remove old geographic database", "error", err)
		}
	}
}

// Location resolves a public IP through IPDB, then MMDB, then ipinfo.
func (m *Manager) Location(ip net.IP) (country, region string) {
	addr, ok := publicAddr(ip)
	if !ok {
		return "", ""
	}
	if country, region, ok := m.ipdbLocation(addr); ok {
		return country, region
	}
	if country, region, ok := m.mmdbLocation(addr); ok {
		return country, region
	}
	return m.ipinfoLocation(addr)
}

// LocationLocal resolves a public IP only from locally managed databases. It
// performs no network I/O and is safe for packet-triggered lookups.
func (m *Manager) LocationLocal(ip net.IP) (country, region string) {
	addr, ok := publicAddr(ip)
	if !ok {
		return "", ""
	}
	if country, region, ok := m.ipdbLocation(addr); ok {
		return country, region
	}
	if country, region, ok := m.mmdbLocation(addr); ok {
		return country, region
	}
	return "", ""
}

func publicAddr(ip net.IP) (netip.Addr, bool) {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return netip.Addr{}, false
	}
	addr = addr.Unmap()
	if !addr.IsValid() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() {
		return netip.Addr{}, false
	}
	return addr, true
}

func (m *Manager) ipdbLocation(addr netip.Addr) (country, region string, ok bool) {
	s := m.states["ipdb"]
	s.query.RLock()
	defer s.query.RUnlock()
	if s.ipdb == nil {
		return "", "", false
	}
	info, err := s.ipdb.FindInfo(addr.String(), "CN")
	if err != nil {
		return "", "", false
	}
	country = info.CountryCode
	region = info.RegionName
	if region == "" {
		region = info.CityName
	}
	return country, region, true
}

func (m *Manager) mmdbLocation(addr netip.Addr) (country, region string, ok bool) {
	s := m.states["mmdb"]
	s.query.RLock()
	defer s.query.RUnlock()
	if s.mmdb == nil {
		return "", "", false
	}
	record, err := s.mmdb.City(net.IP(addr.AsSlice()))
	if err != nil {
		return "", "", false
	}
	country = record.Country.IsoCode
	if len(record.Subdivisions) > 0 {
		region = record.Subdivisions[0].Names["en"]
		if region == "" {
			for _, name := range record.Subdivisions[0].Names {
				region = name
				break
			}
		}
	}
	return country, region, true
}

type ipinfoResponse struct {
	Country string `json:"country"`
	Region  string `json:"region"`
	Bogon   bool   `json:"bogon"`
}

func (m *Manager) ipinfoLocation(addr netip.Addr) (country, region string) {
	key := addr.String()
	now := time.Now()
	m.cacheMu.Lock()
	if entry, ok := m.cache[key]; ok && now.Before(entry.expires) {
		m.cacheMu.Unlock()
		return entry.country, entry.region
	}
	m.cacheMu.Unlock()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://ipinfo.io/"+key+"/json", nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "cacao/0.2.0")
	resp, err := m.ipinfo.Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", ""
	}
	var result ipinfoResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil {
		return "", ""
	}
	if result.Bogon {
		return "", ""
	}
	m.cacheMu.Lock()
	if len(m.cache) > 4096 {
		m.cache = make(map[string]cacheEntry)
	}
	m.cache[key] = cacheEntry{country: result.Country, region: result.Region, expires: now.Add(time.Hour)}
	m.cacheMu.Unlock()
	return result.Country, result.Region
}
