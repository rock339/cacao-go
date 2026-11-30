package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.EnsureSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func defaultNet() Net {
	return Net{Name: "@", Password: "netpass", DHCP: "192.168.202.0/24", Broadcast: true}
}

func TestRegistrationAndUserManagement(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	admin, network, err := st.RegisterUser(ctx, User{Name: "admin", Password: "a", Token: "t1", IP: "1.1.1.1"}, defaultNet(), false)
	if err != nil {
		t.Fatal(err)
	}
	if admin.Role != "admin" || network != nil {
		t.Fatalf("first user: %+v %+v", admin, network)
	}
	value, err := st.GetConfig(ctx, "openreg", "true")
	if err != nil || value != "false" {
		t.Fatalf("openreg after first admin: %q %v", value, err)
	}
	if _, _, err := st.RegisterUser(ctx, User{Name: "alice", Token: "t2", IP: "2.2.2.2"}, defaultNet(), false); !errors.Is(err, ErrRegistrationOff) {
		t.Fatalf("expected registration disabled, got %v", err)
	}
	if err := st.SetConfig(ctx, "openreg", "true"); err != nil {
		t.Fatal(err)
	}
	alice, aliceNet, err := st.RegisterUser(ctx, User{Name: "alice", Password: "x", Token: "t3", IP: "2.2.2.2"}, defaultNet(), false)
	if err != nil {
		t.Fatal(err)
	}
	if alice.Role != "normal" || aliceNet == nil || aliceNet.Name != "@" {
		t.Fatalf("alice: %+v %+v", alice, aliceNet)
	}
	if _, _, err := st.RegisterUser(ctx, User{Name: "alice", Token: "t4"}, defaultNet(), false); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate user: %v", err)
	}
	if _, _, err := st.RegisterUser(ctx, User{Name: "bob", Token: "t5", IP: "2.2.2.2"}, defaultNet(), false); !errors.Is(err, ErrRegisterTooOften) {
		t.Fatalf("register interval: %v", err)
	}
	if err := st.SetConfig(ctx, "reginterval", "0"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RegisterUser(ctx, User{Name: "bob", Token: "t5", IP: "2.2.2.2"}, defaultNet(), false); err != nil {
		t.Fatal(err)
	}

	users, err := st.Users(ctx)
	if err != nil || len(users) != 3 {
		t.Fatalf("users: %+v %v", users, err)
	}
	if users[0].CreatedAt.IsZero() || users[0].UpdatedAt.IsZero() {
		t.Fatal("timestamps not scanned")
	}
	authenticated, err := st.Authenticate(ctx, alice.ID, "t3")
	if err != nil || authenticated.Name != "alice" {
		t.Fatalf("authenticate: %+v %v", authenticated, err)
	}
	if err := st.UpdateCredentials(ctx, alice.ID, alice.Password, "t3", "newpass", "t6", "3.3.3.3"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Authenticate(ctx, alice.ID, "t3"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rotated token still valid: %v", err)
	}
	if _, err := st.Authenticate(ctx, alice.ID, "t6"); err != nil {
		t.Fatalf("new token rejected: %v", err)
	}
	if err := st.UpdateCredentials(ctx, alice.ID, alice.Password, "t3", "newpass", "t7", "3.3.3.3"); !errors.Is(err, ErrCredentialsStale) {
		t.Fatalf("stale credentials: %v", err)
	}
	loginSessions.mu.Lock()
	loginSessions.tokens["t6"] = time.Now().Add(-time.Second)
	loginSessions.mu.Unlock()
	if _, err := st.Authenticate(ctx, alice.ID, "t6"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session accepted: %v", err)
	}
	if err := st.TouchUser(ctx, alice.ID); err != nil {
		t.Fatal(err)
	}

	net := *aliceNet
	net.Name = "office"
	if err := st.CreateNet(ctx, &net); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateNet(ctx, &Net{UserID: alice.ID, Name: "office"}); !errors.Is(err, ErrNetworkExists) {
		t.Fatalf("duplicate network: %v", err)
	}
	net.Lease = 7
	if err := st.UpdateNet(ctx, &net); err != nil {
		t.Fatal(err)
	}
	nets, err := st.NetsByUser(ctx, alice.ID)
	if err != nil || len(nets) != 2 {
		t.Fatalf("nets: %+v %v", nets, err)
	}
	if _, err := st.NetByID(ctx, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("zero network: %v", err)
	}
	if err := st.DeleteNet(ctx, net.ID, alice.ID); err != nil {
		t.Fatal(err)
	}

	ids, err := st.DeleteUserTree(ctx, alice.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 {
		t.Fatalf("deleted network ids: %v", ids)
	}
	if _, err := st.FindUserByName(ctx, "alice"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted user still visible: %v", err)
	}
	if _, err := st.DeleteUserTree(ctx, 9999, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user delete: %v", err)
	}
	stats, err := st.AllUserStats(ctx)
	if err != nil || len(stats) != 2 {
		t.Fatalf("stats: %+v %v", stats, err)
	}
}

func TestDeviceLifecycleAndSessions(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	user, network, err := st.RegisterUser(ctx, User{Name: "deviceuser", Password: "x", Token: "token", IP: "1.1.1.1"}, defaultNet(), true)
	if err != nil {
		t.Fatal(err)
	}
	if network == nil {
		t.Fatal("missing default network")
	}
	first := Device{NetID: network.ID, VMac: "0000000000000001", IP: "192.168.202.10", SessionID: "session-one", Country: "CN", Region: "Zhejiang"}
	if err := st.Activate(ctx, &first); err != nil {
		t.Fatal(err)
	}
	if first.ID == 0 || !first.Online {
		t.Fatalf("activation: %+v", first)
	}
	first.RX, first.TX = 100, 200
	if err := st.SaveTraffic(ctx, &first); err != nil {
		t.Fatal(err)
	}
	first.OS, first.Version, first.Hostname = "linux", "6.1.0", "laptop"
	if err := st.SaveMeta(ctx, &first); err != nil {
		t.Fatal(err)
	}
	saved, err := st.DeviceByNetVMac(ctx, network.ID, first.VMac)
	if err != nil || saved.RX != 100 || saved.TX != 200 || saved.Hostname != "laptop" || saved.SessionID != "session-one" {
		t.Fatalf("saved device: %+v %v", saved, err)
	}
	if _, _, err := st.UpdateDeviceIP(ctx, user.ID, saved.ID, "192.168.202.0", 0, 0); !errors.Is(err, ErrInvalidDeviceIP) {
		t.Fatalf("network address accepted: %v", err)
	}
	if _, _, err := st.UpdateDeviceIP(ctx, user.ID, saved.ID, "192.168.202.255", 0, 0); !errors.Is(err, ErrInvalidDeviceIP) {
		t.Fatalf("broadcast address accepted: %v", err)
	}
	if _, _, err := st.UpdateDeviceIP(ctx, user.ID, saved.ID, "10.0.0.1", 0, 0); !errors.Is(err, ErrInvalidDeviceIP) {
		t.Fatalf("outside address accepted: %v", err)
	}
	if _, _, err := st.UpdateDeviceIP(ctx, user.ID+1, saved.ID, "192.168.202.20", 0, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign user accepted: %v", err)
	}
	updated, changed, err := st.UpdateDeviceIP(ctx, user.ID, saved.ID, "192.168.202.20", 150, 250)
	if err != nil || !changed || updated.IP != "192.168.202.20" || updated.Online {
		t.Fatalf("update ip: %+v %v %v", updated, changed, err)
	}
	reloaded, err := st.DeviceByID(ctx, saved.ID)
	if err != nil || reloaded.RX != 150 || reloaded.TX != 250 {
		t.Fatalf("traffic snapshot: %+v %v", reloaded, err)
	}
	_, changed, err = st.UpdateDeviceIP(ctx, user.ID, saved.ID, "192.168.202.20", 0, 0)
	if err != nil || changed {
		t.Fatalf("unchanged ip: %v %v", changed, err)
	}
	other := Device{NetID: network.ID, VMac: "0000000000000002", IP: "192.168.202.21", SessionID: "session-two"}
	if err := st.Activate(ctx, &other); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.UpdateDeviceIP(ctx, user.ID, saved.ID, other.IP, 0, 0); !errors.Is(err, ErrDeviceIPConflict) {
		t.Fatalf("conflict: %v", err)
	}

	replacement := Device{ID: first.ID, NetID: network.ID, VMac: first.VMac, IP: first.IP, SessionID: "session-two"}
	if err := st.Activate(ctx, &replacement); err != nil {
		t.Fatal(err)
	}
	stale := first
	stale.SessionID = "session-one"
	stale.Online = false
	if err := st.SaveRxTxOnline(ctx, &stale); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale session write: %v", err)
	}
	if err := st.DeleteDevice(ctx, other.ID); !errors.Is(err, ErrDeviceOnline) {
		t.Fatalf("online delete: %v", err)
	}
	other.Online = false
	if err := st.SaveRxTxOnline(ctx, &other); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteDevice(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeviceByID(ctx, other.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted device visible: %v", err)
	}
	if _, ok := deviceSessions.Load(deviceKey{network.ID, other.VMac}); ok {
		t.Fatal("deleted device session was not cleaned up")
	}

	devices, err := st.DevicesByUser(ctx, user.ID)
	if err != nil || len(devices) != 1 {
		t.Fatalf("devices: %+v %v", devices, err)
	}
	if err := st.ResetOnlineDevices(ctx); err != nil {
		t.Fatal(err)
	}
	reloaded, err = st.DeviceByID(ctx, saved.ID)
	if err != nil || reloaded.Online {
		t.Fatalf("reset online: %+v %v", reloaded, err)
	}
	stats, err := st.GetUserStats(ctx, user.ID)
	if err != nil || stats.NetNum != 1 || stats.DevNum != 1 || stats.RX != 150 || stats.TX != 250 {
		t.Fatalf("user stats: %+v %v", stats, err)
	}
	if err := st.DeleteExpiredDevice(ctx, saved.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, ok := deviceSessions.Load(deviceKey{network.ID, saved.VMac}); ok {
		t.Fatal("expired device session was not cleaned up")
	}
}

func TestSchemaMatchesOriginalCacao(t *testing.T) {
	st := openTestStore(t)
	expectedColumns := map[string][][2]string{
		"configs": {
			{"id", "INTEGER"}, {"created_at", "datetime"}, {"updated_at", "datetime"},
			{"deleted_at", "datetime"}, {"key", "TEXT"}, {"value", "TEXT"},
		},
		"devices": {
			{"rx", "INTEGER"}, {"tx", "INTEGER"}, {"id", "INTEGER"}, {"created_at", "datetime"},
			{"updated_at", "datetime"}, {"deleted_at", "datetime"}, {"net_id", "INTEGER"},
			{"vmac", "TEXT"}, {"ip", "TEXT"}, {"online", "numeric"}, {"os", "TEXT"},
			{"version", "TEXT"}, {"hostname", "TEXT"}, {"country", "TEXT"}, {"region", "TEXT"},
		},
		"nets": {
			{"id", "INTEGER"}, {"created_at", "datetime"}, {"updated_at", "datetime"},
			{"deleted_at", "datetime"}, {"user_id", "INTEGER"}, {"name", "TEXT"},
			{"password", "TEXT"}, {"dhcp", "TEXT"}, {"broadcast", "numeric"}, {"lease", "INTEGER"},
		},
		"routes": {
			{"id", "INTEGER"}, {"created_at", "datetime"}, {"updated_at", "datetime"},
			{"deleted_at", "datetime"}, {"net_id", "INTEGER"}, {"dev_addr", "TEXT"},
			{"dev_mask", "TEXT"}, {"dst_addr", "TEXT"}, {"dst_mask", "TEXT"},
			{"next_hop", "TEXT"}, {"priority", "INTEGER"},
		},
		"users": {
			{"id", "INTEGER"}, {"created_at", "datetime"}, {"updated_at", "datetime"},
			{"deleted_at", "datetime"}, {"name", "TEXT"}, {"password", "TEXT"},
			{"token", "TEXT"}, {"role", "TEXT"}, {"ip", "TEXT"},
		},
	}
	expectedIndexes := map[string]map[string][]string{
		"configs": {"idx_configs_key": {"key"}, "idx_configs_deleted_at": {"deleted_at"}},
		"devices": {"idx_devices_deleted_at": {"deleted_at"}},
		"nets":    {"idx_net": {"user_id", "name"}, "idx_nets_deleted_at": {"deleted_at"}},
		"routes":  {"idx_routes_net_id": {"net_id"}, "idx_routes_deleted_at": {"deleted_at"}},
		"users":   {"idx_users_name": {"name"}, "idx_users_deleted_at": {"deleted_at"}},
	}
	for table, columns := range expectedColumns {
		rows, err := st.db.Query(`PRAGMA table_info(` + table + `)`)
		if err != nil {
			t.Fatal(err)
		}
		var actual [][2]string
		for rows.Next() {
			var (
				cid       int
				name      string
				ctype     string
				notNull   int
				dfltValue any
				pk        int
			)
			if err := rows.Scan(&cid, &name, &ctype, &notNull, &dfltValue, &pk); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			actual = append(actual, [2]string{name, ctype})
		}
		rows.Close()
		if len(actual) != len(columns) {
			t.Fatalf("%s columns: %+v", table, actual)
		}
		for i := range columns {
			if actual[i] != columns[i] {
				t.Fatalf("%s column %d: got %+v want %+v", table, i, actual[i], columns[i])
			}
		}

		rows, err = st.db.Query(`PRAGMA index_list(` + table + `)`)
		if err != nil {
			t.Fatal(err)
		}
		var indexNames []string
		for rows.Next() {
			var (
				seq     int
				name    string
				unique  int
				origin  string
				partial int
			)
			if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			indexNames = append(indexNames, name)
		}
		rows.Close()
		actualIndexes := make(map[string][]string)
		for _, name := range indexNames {
			indexRows, err := st.db.Query(`PRAGMA index_info(` + name + `)`)
			if err != nil {
				t.Fatal(err)
			}
			var indexColumns []string
			for indexRows.Next() {
				var (
					seqno  int
					cid    int
					column string
				)
				if err := indexRows.Scan(&seqno, &cid, &column); err != nil {
					indexRows.Close()
					t.Fatal(err)
				}
				indexColumns = append(indexColumns, column)
			}
			indexRows.Close()
			actualIndexes[name] = indexColumns
		}
		if len(actualIndexes) != len(expectedIndexes[table]) {
			t.Fatalf("%s indexes: %+v", table, actualIndexes)
		}
		for name, columns := range expectedIndexes[table] {
			got, ok := actualIndexes[name]
			if !ok || strings.Join(got, ",") != strings.Join(columns, ",") {
				t.Fatalf("%s index %s: got %+v want %+v", table, name, got, columns)
			}
		}
	}
}

func TestOpenPreservesJournalMode(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var mode string
	if err := reopened.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(mode, "wal") {
		t.Fatalf("journal mode changed on open: %s", mode)
	}
}

func TestLegacyTimestampsAndSchemaAreReadable(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	_, err := st.DB().ExecContext(ctx, `INSERT INTO users (created_at, updated_at, name, password, token, role, ip)
		VALUES ('2024-01-02 03:04:05+08:00', '2024-01-02 03:04:05.123456789+08:00', 'legacy', 'hash', 'token', 'normal', '')`)
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.FindUserByName(ctx, "legacy")
	if err != nil {
		t.Fatal(err)
	}
	if user.CreatedAt.IsZero() || user.UpdatedAt.IsZero() {
		t.Fatalf("legacy timestamps not parsed: %+v", user)
	}
	if err := st.EnsureSchema(ctx); err != nil {
		t.Fatalf("existing schema rejected: %v", err)
	}
}

func TestRoutesAndConfigs(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	user, network, err := st.RegisterUser(ctx, User{Name: "routeuser", Password: "x", Token: "t"}, defaultNet(), true)
	if err != nil {
		t.Fatal(err)
	}
	route := Route{NetID: network.ID, DevAddr: "192.168.202.0", DevMask: "255.255.255.0", DstAddr: "10.0.0.0", DstMask: "255.0.0.0", NextHop: "192.168.202.1", Priority: 5}
	if err := st.CreateRoute(ctx, &route); err != nil {
		t.Fatal(err)
	}
	routes, err := st.RoutesByUser(ctx, user.ID)
	if err != nil || len(routes) != 1 || routes[0].Priority != 5 {
		t.Fatalf("routes: %+v %v", routes, err)
	}
	if _, err := st.RouteByID(ctx, route.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRoute(ctx, route.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRoute(ctx, route.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("double delete: %v", err)
	}
	if value, err := st.GetConfig(ctx, "missing", "fallback"); err != nil || value != "fallback" {
		t.Fatalf("config fallback: %q %v", value, err)
	}
	if err := st.SetConfigs(ctx, map[string]string{"a": "1", "b": "2"}); err != nil {
		t.Fatal(err)
	}
	if value, err := st.GetConfig(ctx, "b", ""); err != nil || value != "2" {
		t.Fatalf("config value: %q %v", value, err)
	}
}

// A device that reconnects while its location cannot be resolved must keep the
// country and region saved by an earlier session.
func TestActivateKeepsLocationWhenInputEmpty(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	_, network, err := st.RegisterUser(ctx, User{Name: "deviceuser", Password: "x", Token: "token", IP: "1.1.1.1"}, defaultNet(), true)
	if err != nil || network == nil {
		t.Fatalf("register: %v", err)
	}
	first := Device{NetID: network.ID, VMac: "0000000000000001", IP: "192.168.202.10", SessionID: "session-one", Country: "JP", Region: "Tokyo"}
	if err := st.Activate(ctx, &first); err != nil {
		t.Fatal(err)
	}
	reconnect := Device{ID: first.ID, NetID: network.ID, VMac: first.VMac, IP: first.IP, SessionID: "session-two"}
	if err := st.Activate(ctx, &reconnect); err != nil {
		t.Fatal(err)
	}
	saved, err := st.DeviceByNetVMac(ctx, network.ID, first.VMac)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Country != "JP" || saved.Region != "Tokyo" {
		t.Fatalf("reconnect cleared location: %+v", saved)
	}
	if saved.SessionID != "session-two" || !saved.Online {
		t.Fatalf("reconnect did not activate device: %+v", saved)
	}
}
