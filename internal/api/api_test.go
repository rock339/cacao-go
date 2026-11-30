package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rock339/cacao-go/internal/auth"
	"github.com/rock339/cacao-go/internal/candy"
	"github.com/rock339/cacao-go/internal/store"
)

type testEnv struct {
	server  *httptest.Server
	store   *store.Store
	runtime *candy.Runtime
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.EnsureSchema(t.Context()); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runtime := candy.NewRuntime(st, nil, logger)
	t.Cleanup(runtime.Stop)
	server := &Server{Store: st, Runtime: runtime, Logger: logger, Web: http.NotFoundHandler()}
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	return &testEnv{server: httpServer, store: st, runtime: runtime}
}

func newClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

func call(t *testing.T, client *http.Client, base, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequest(http.MethodPost, base+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var decoded struct {
		Status int            `json:"status"`
		Msg    string         `json:"msg"`
		Data   map[string]any `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	return decoded.Status, decoded.Data
}

func TestAuthenticationAndAdminFlow(t *testing.T) {
	env := newTestEnv(t)
	admin := newClient(t)
	if status, data := call(t, admin, env.server.URL, "/api/user/register", map[string]string{"username": "admin", "password": "secret123"}); status != Success || data["role"] != "admin" {
		t.Fatalf("register admin: %d %+v", status, data)
	}
	if status, _ := call(t, admin, env.server.URL, "/api/user/info", nil); status != Success {
		t.Fatalf("admin info: %d", status)
	}
	if status, _ := call(t, admin, env.server.URL, "/api/net/show", nil); status != PermissionDenied {
		t.Fatalf("admin must not use user endpoints: %d", status)
	}
	if status, data := call(t, admin, env.server.URL, "/api/admin/addUser", map[string]string{"username": "alice", "password": "pass1234"}); status != Success || data["role"] != "normal" {
		t.Fatalf("add user: %d %+v", status, data)
	}
	usersStatus, users := call(t, admin, env.server.URL, "/api/admin/showUsers", nil)
	if usersStatus != Success {
		t.Fatalf("show users: %d", usersStatus)
	}
	list, _ := users["users"].([]any)
	if len(list) != 2 {
		t.Fatalf("users: %+v", users)
	}

	alice := newClient(t)
	if status, _ := call(t, alice, env.server.URL, "/api/user/login", map[string]string{"username": "alice", "password": "wrong"}); status != IncorrectUsernameOrPassword {
		t.Fatalf("wrong password: %d", status)
	}
	if status, data := call(t, alice, env.server.URL, "/api/user/login", map[string]string{"username": "alice", "password": "pass1234"}); status != Success || data["role"] != "normal" {
		t.Fatalf("login alice: %d %+v", status, data)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/admin/showUsers", nil); status != PermissionDenied {
		t.Fatalf("normal user reached admin endpoint: %d", status)
	}
	status, nets := call(t, alice, env.server.URL, "/api/net/show", nil)
	if status != Success {
		t.Fatalf("net show: %d", status)
	}
	netList, _ := nets["nets"].([]any)
	if len(netList) != 1 {
		t.Fatalf("nets: %+v", nets)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/user/statistics", nil); status != Success {
		t.Fatalf("statistics: %d", status)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/user/changePassword", map[string]string{"old": "pass1234", "new": "newpass1234"}); status != Success {
		t.Fatalf("change password: %d", status)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/user/logout", nil); status != Success {
		t.Fatalf("logout: %d", status)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/user/info", nil); status != NotLoggedIn {
		t.Fatalf("logout did not invalidate session: %d", status)
	}
}

func TestRequestValidationAndOrigin(t *testing.T) {
	env := newTestEnv(t)
	client := newClient(t)
	if status, _ := call(t, client, env.server.URL, "/api/user/info", nil); status != NotLoggedIn {
		t.Fatalf("anonymous info: %d", status)
	}
	if status, _ := call(t, client, env.server.URL, "/api/user/login", "not-an-object"); status != InvalidRequest {
		t.Fatalf("malformed login: %d", status)
	}
	if status, _ := call(t, client, env.server.URL, "/api/user/register", map[string]string{"username": "@", "password": "x"}); status != InvalidUsername {
		t.Fatalf("reserved username: %d", status)
	}

	// Cross-origin browser requests are rejected before authentication.
	request, _ := http.NewRequest(http.MethodPost, env.server.URL+"/api/user/login", bytes.NewReader([]byte(`{}`)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://evil.example")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var decoded responseEnvelope
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Status != PermissionDenied {
		t.Fatalf("cross-origin request: %d", decoded.Status)
	}
}

type responseEnvelope struct {
	Status int `json:"status"`
}

func TestNetworkRouteAndDeviceEndpoints(t *testing.T) {
	env := newTestEnv(t)
	admin := newClient(t)
	if status, _ := call(t, admin, env.server.URL, "/api/user/register", map[string]string{"username": "admin", "password": "secret123"}); status != Success {
		t.Fatal("register admin")
	}
	if status, _ := call(t, admin, env.server.URL, "/api/admin/addUser", map[string]string{"username": "alice", "password": "pass1234"}); status != Success {
		t.Fatal("add alice")
	}
	alice := newClient(t)
	status, nets := call(t, alice, env.server.URL, "/api/user/login", map[string]string{"username": "alice", "password": "pass1234"})
	if status != Success {
		t.Fatalf("login: %d %+v", status, nets)
	}
	_, netData := call(t, alice, env.server.URL, "/api/net/show", nil)
	netList, _ := netData["nets"].([]any)
	if len(netList) != 1 {
		t.Fatalf("nets: %+v", netData)
	}
	netInfo := netList[0].(map[string]any)
	netID := netInfo["netid"].(float64)

	if status, _ := call(t, alice, env.server.URL, "/api/net/insert", map[string]any{"netname": "office", "password": "password123", "dhcp": "192.168.203.0/24", "broadcast": true, "lease": 7}); status != Success {
		t.Fatalf("insert net: %d", status)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/net/insert", map[string]any{"netname": "weakpass", "password": "short", "dhcp": "192.168.204.0/24"}); status != InvalidPassword {
		t.Fatalf("short network password accepted: %d", status)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/net/insert", map[string]any{"netname": "biglease", "password": "password123", "dhcp": "192.168.205.0/24", "lease": 999999}); status != InvalidRequest {
		t.Fatalf("excessive lease accepted: %d", status)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/net/insert", map[string]any{"netname": "bad name", "dhcp": "192.168.203.0/24"}); status != InvalidNetworkName {
		t.Fatalf("invalid netname: %d", status)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/net/insert", map[string]any{"netname": "broken", "dhcp": "192.168.203.1/24"}); status != InvalidDhcp {
		t.Fatalf("invalid dhcp: %d", status)
	}

	if status, _ := call(t, alice, env.server.URL, "/api/route/insert", map[string]any{
		"netid": netID, "devaddr": "192.168.202.0", "devmask": "255.0.255.0",
		"dstaddr": "10.0.0.0", "dstmask": "255.0.0.0", "nexthop": "192.168.202.1",
	}); status != InvalidIPAddress {
		t.Fatalf("non-contiguous mask: %d", status)
	}
	status, route := call(t, alice, env.server.URL, "/api/route/insert", map[string]any{
		"netid": netID, "devaddr": "192.168.202.0", "devmask": "255.255.255.0",
		"dstaddr": "10.0.0.0", "dstmask": "255.0.0.0", "nexthop": "192.168.202.1", "priority": 1,
	})
	if status != Success {
		t.Fatalf("route insert: %d", status)
	}
	routeID := route["routeid"].(float64)
	if status, _ := call(t, alice, env.server.URL, "/api/route/show", nil); status != Success {
		t.Fatalf("route show: %d", status)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/route/delete", map[string]any{"routeid": routeID}); status != Success {
		t.Fatalf("route delete: %d", status)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/device/update", map[string]any{"devid": 1, "ip": "192.168.202.10"}); status != DeviceNotExists {
		t.Fatalf("unknown device: %d", status)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/device/delete", map[string]any{"devid": 9999}); status != DeviceNotExists {
		t.Fatalf("missing device delete: %d", status)
	}
	if status, _ := call(t, alice, env.server.URL, "/api/device/show", nil); status != Success {
		t.Fatalf("device show: %d", status)
	}
}

func TestLegacyDatabaseLoginMigration(t *testing.T) {
	env := newTestEnv(t)
	legacyHash := auth.LegacyHash("legacy", "secret123")
	statements := []string{
		`INSERT INTO users (id, created_at, updated_at, name, password, token, role, ip)
			VALUES (1, datetime('now'), datetime('now'), 'legacy', '` + legacyHash + `', 'oldtoken', 'normal', '')`,
		`INSERT INTO nets (id, created_at, updated_at, user_id, name, password, dhcp, broadcast, lease)
			VALUES (1, datetime('now'), datetime('now'), 1, '@', 'netpass', '192.168.202.0/24', 1, 0)`,
		`INSERT INTO devices (rx, tx, id, created_at, updated_at, net_id, vmac, ip, online, os, version, hostname, country, region)
			VALUES (123, 456, 1, datetime('now'), datetime('now'), 1, '0000000000000011', '192.168.202.10', 0, 'linux', '6.1', 'host', 'CN', 'Zhejiang')`,
	}
	for _, statement := range statements {
		if _, err := env.store.DB().Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	client := newClient(t)
	if status, _ := call(t, client, env.server.URL, "/api/user/login", map[string]string{"username": "legacy", "password": "secret123"}); status != Success {
		t.Fatalf("legacy login: %d", status)
	}
	status, data := call(t, client, env.server.URL, "/api/device/show", nil)
	if status != Success {
		t.Fatalf("legacy device show: %d", status)
	}
	devices, _ := data["devices"].([]any)
	if len(devices) != 1 || devices[0].(map[string]any)["ip"] != "192.168.202.10" {
		t.Fatalf("legacy devices: %+v", data)
	}
	var password string
	if err := env.store.DB().QueryRow(`SELECT password FROM users WHERE id = 1`).Scan(&password); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(password, "$2") {
		t.Fatalf("password was not upgraded: %s", password)
	}
}

func TestGeoDBConfigEndpoints(t *testing.T) {
	env := newTestEnv(t)
	client := newClient(t)
	if status, _ := call(t, client, env.server.URL, "/api/user/register", map[string]string{"username": "admin", "password": "secret123"}); status != Success {
		t.Fatal("register admin")
	}
	status, data := call(t, client, env.server.URL, "/api/admin/getGeoDBConfig", nil)
	if status != Success {
		t.Fatalf("get geo config: %d", status)
	}
	configs, _ := data["configs"].([]any)
	if len(configs) != 2 {
		t.Fatalf("configs: %+v", data)
	}
	status, _ = call(t, client, env.server.URL, "/api/admin/setGeoDBConfig", map[string]any{
		"type": "ipdb", "downloadURL": "ftp://example.com/city.ipdb", "updateIntervalHours": 0,
	})
	if status != InvalidRequest {
		t.Fatalf("invalid geo url: %d", status)
	}
	if status, _ := call(t, client, env.server.URL, "/api/admin/setGeoDBConfig", map[string]any{
		"type": "ipdb", "downloadURL": "https://example.com/city.ipdb", "updateIntervalHours": 24,
	}); status != Success {
		t.Fatalf("set geo config: %d", status)
	}
	if status, _ := call(t, client, env.server.URL, "/api/admin/updateGeoDB", map[string]any{"type": "nope"}); status != InvalidRequest {
		t.Fatalf("invalid geo type: %d", status)
	}
}
