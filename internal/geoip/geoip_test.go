package geoip

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	ipdb "github.com/ipipdotnet/ipdb-go"
)

type memoryConfig struct {
	values map[string]string
}

func (m *memoryConfig) GetConfig(_ context.Context, key, fallback string) (string, error) {
	if value, ok := m.values[key]; ok {
		return value, nil
	}
	return fallback, nil
}

func (m *memoryConfig) SetConfig(_ context.Context, key, value string) error {
	m.values[key] = value
	return nil
}

func (m *memoryConfig) SetConfigs(_ context.Context, values map[string]string) error {
	for key, value := range values {
		m.values[key] = value
	}
	return nil
}

// syntheticIPDB mirrors the fixture used by the original Cacao tests.
func syntheticIPDB(t *testing.T) []byte {
	t.Helper()
	record := []byte("CN\tTest Region")
	data := make([]byte, 11+len(record))
	binary.BigEndian.PutUint32(data[:4], 2)
	binary.BigEndian.PutUint32(data[4:8], 2)
	binary.BigEndian.PutUint16(data[9:11], uint16(len(record)))
	copy(data[11:], record)
	meta, err := json.Marshal(ipdb.MetaData{
		IPVersion: 3,
		Languages: map[string]int{"CN": 0},
		NodeCount: 1,
		TotalSize: len(data),
		Fields:    []string{"country_code", "region_name"},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := make([]byte, 4)
	binary.BigEndian.PutUint32(body, uint32(len(meta)))
	return append(append(body, meta...), data...)
}

func TestFallbackIPDBLocation(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "city.ipdb")
	if err := os.WriteFile(filename, syntheticIPDB(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateDatabase("ipdb", filename); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager := New(dir, &memoryConfig{values: map[string]string{}}, logger)
	if err := manager.recoverType("ipdb"); err != nil {
		t.Fatal(err)
	}
	country, region := manager.LocationLocal(net.ParseIP("1.1.1.1"))
	if country != "CN" || region != "Test Region" {
		t.Fatalf("location: %q %q", country, region)
	}
	manager.Shutdown()

	if err := os.WriteFile(filename, []byte("not a database"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateDatabase("ipdb", filename); err == nil {
		t.Fatal("invalid IPDB accepted")
	}
}

func TestRecoverySkipsInvalidNewestVersion(t *testing.T) {
	dir := t.TempDir()
	kindDir := filepath.Join(dir, "geodb", "ipdb")
	if err := os.MkdirAll(kindDir, 0o755); err != nil {
		t.Fatal(err)
	}
	invalid := filepath.Join(kindDir, "20260102T000000.000000000Z.ipdb")
	valid := filepath.Join(kindDir, "20260101T000000.000000000Z.ipdb")
	if err := os.WriteFile(invalid, []byte("not an ipdb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(valid, syntheticIPDB(t), 0o644); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager := New(dir, &memoryConfig{values: map[string]string{}}, logger)
	defer manager.Shutdown()
	if err := manager.recoverType("ipdb"); err != nil {
		t.Fatal(err)
	}
	if country, region := manager.LocationLocal(net.ParseIP("1.1.1.1")); country != "CN" || region != "Test Region" {
		t.Fatalf("recovered location: %q %q", country, region)
	}
	entries, err := os.ReadDir(kindDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(valid) {
		t.Fatalf("recovery cleanup: %+v %v", entries, err)
	}
}

func TestManagedIPDBUpdateAndFailureRetention(t *testing.T) {
	body := syntheticIPDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer server.Close()

	dir := t.TempDir()
	config := &memoryConfig{values: map[string]string{
		"ipdbDownloadURL":         server.URL,
		"ipdbUpdateIntervalHours": "24",
	}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager := New(dir, config, logger)
	defer manager.Shutdown()
	if err := manager.Update(context.Background(), "ipdb"); err != nil {
		t.Fatal(err)
	}
	if country, region := manager.LocationLocal(net.ParseIP("1.1.1.1")); country != "CN" || region != "Test Region" {
		t.Fatalf("location after update: %q %q", country, region)
	}
	if config.values["ipdbLastSuccessAt"] == "" {
		t.Fatal("last success time not saved")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "geodb", "ipdb"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("published versions: %+v %v", entries, err)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer failing.Close()
	config.values["ipdbDownloadURL"] = failing.URL
	if err := manager.Update(context.Background(), "ipdb"); err == nil {
		t.Fatal("failed download reported success")
	}
	if country, _ := manager.LocationLocal(net.ParseIP("1.1.1.1")); country != "CN" {
		t.Fatal("failed download replaced the current database")
	}

	invalid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not an ipdb"))
	}))
	defer invalid.Close()
	config.values["ipdbDownloadURL"] = invalid.URL
	if err := manager.Update(context.Background(), "ipdb"); err == nil {
		t.Fatal("invalid database reported success")
	}
	if country, _ := manager.LocationLocal(net.ParseIP("1.1.1.1")); country != "CN" {
		t.Fatal("invalid database replaced the current database")
	}
	entries, err = os.ReadDir(filepath.Join(dir, "geodb", "ipdb"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("published versions changed after failures: %+v %v", entries, err)
	}
}

func TestConfigValidation(t *testing.T) {
	valid := Config{Type: "ipdb", DownloadURL: "https://example.com/city.ipdb", UpdateIntervalHours: 24}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, config := range []Config{
		{Type: "other"},
		{Type: "ipdb", UpdateIntervalHours: -1},
		{Type: "ipdb", UpdateIntervalHours: MaxIntervalHours + 1},
		{Type: "ipdb", DownloadURL: "ftp://example.com/city.ipdb"},
		{Type: "ipdb", DownloadURL: "https://user:pass@example.com/city.ipdb"},
		{Type: "ipdb", DownloadURL: "https://example.com/city.ipdb#fragment"},
		{Type: "ipdb", DownloadURL: "https:///city.ipdb"},
	} {
		if err := config.Validate(); err == nil {
			t.Fatalf("config accepted: %+v", config)
		}
	}
	if !ValidType("mmdb") || ValidType("city") {
		t.Fatal("type validation mismatch")
	}
}

func TestDueCalculation(t *testing.T) {
	now := time.Now()
	if due(Config{DownloadURL: "https://example.com/a", UpdateIntervalHours: 0}, now) {
		t.Fatal("zero interval must be disabled")
	}
	if due(Config{DownloadURL: "", UpdateIntervalHours: 1}, now) {
		t.Fatal("empty url must be disabled")
	}
	if !due(Config{DownloadURL: "https://example.com/a", UpdateIntervalHours: 1}, now) {
		t.Fatal("missing last-success time must be due")
	}
	recent := Config{DownloadURL: "https://example.com/a", UpdateIntervalHours: 24, LastSuccessAt: now.Add(-time.Hour).Format(time.RFC3339Nano)}
	if due(recent, now) {
		t.Fatal("recent update must not be due")
	}
	old := Config{DownloadURL: "https://example.com/a", UpdateIntervalHours: 1, LastSuccessAt: now.Add(-2 * time.Hour).Format(time.RFC3339Nano)}
	if !due(old, now) {
		t.Fatal("old update must be due")
	}
}

func TestPublicAddr(t *testing.T) {
	if _, ok := publicAddr(net.ParseIP("192.168.1.1")); ok {
		t.Fatal("private address treated as public")
	}
	if _, ok := publicAddr(net.ParseIP("127.0.0.1")); ok {
		t.Fatal("loopback treated as public")
	}
	if _, ok := publicAddr(net.ParseIP("::ffff:1.1.1.1")); !ok {
		t.Fatal("mapped public address rejected")
	}
}
