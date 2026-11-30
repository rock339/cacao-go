package candy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/rock339/cacao-go/internal/geoip"
	"github.com/rock339/cacao-go/internal/store"
)

func testRuntime(t *testing.T) (*Runtime, store.User, *store.Net) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.EnsureSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	user, network, err := st.RegisterUser(context.Background(), store.User{
		Name: "alice", Password: "x", Token: "token", IP: "1.1.1.1",
	}, store.Net{Name: "@", Password: "netpass", DHCP: "192.168.202.0/24", Broadcast: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runtime := NewRuntime(st, nil, logger)
	if err := runtime.InsertNet(*network); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runtime.Stop)
	return runtime, user, network
}

func vmacMessageFor(password, vmac string) []byte {
	return vmacMessageAt(password, vmac, time.Now().Unix())
}

func vmacMessageAt(password, vmac string, timestamp int64) []byte {
	message := make([]byte, vmacMessageLen)
	message[0] = typeVMac
	copy(message[1:17], vmac)
	binary.BigEndian.PutUint64(message[17:25], uint64(timestamp))
	hash := sha256.Sum256(append(append([]byte(password), []byte(vmac)...), uint64Bytes(uint64(timestamp))...))
	copy(message[25:57], hash[:])
	return message
}

func dhcpMessageFor(password, cidr string) []byte {
	message := make([]byte, dhcpMessageLen)
	message[0] = typeDHCP
	timestamp := time.Now().Unix()
	binary.BigEndian.PutUint64(message[1:9], uint64(timestamp))
	copy(message[9:41], cidr)
	hash := sha256.Sum256(append([]byte(password), uint64Bytes(uint64(timestamp))...))
	copy(message[41:73], hash[:])
	return message
}

func authMessageFor(password string, ip uint32) []byte {
	return authMessageAt(password, ip, time.Now().Unix())
}

func authMessageAt(password string, ip uint32, timestamp int64) []byte {
	message := make([]byte, authMessageLen)
	message[0] = typeAuth
	binary.BigEndian.PutUint32(message[1:5], ip)
	binary.BigEndian.PutUint64(message[5:13], uint64(timestamp))
	payload := append([]byte(password), uint32Bytes(ip)...)
	payload = append(payload, uint64Bytes(uint64(timestamp))...)
	hash := sha256.Sum256(payload)
	copy(message[13:45], hash[:])
	return message
}

func forwardMessageFor(src, dst uint32) []byte {
	message := make([]byte, forwardMessageLen)
	message[0] = typeForward
	binary.BigEndian.PutUint32(message[13:17], src)
	binary.BigEndian.PutUint32(message[17:21], dst)
	return message
}

func multiMessageFor(kind uint8, count uint8, key [32]byte) []byte {
	message := make([]byte, multiMessageLen)
	message[0] = kind
	message[1] = count
	copy(message[2:], key[:])
	return message
}

func uint32Bytes(value uint32) []byte {
	buffer := make([]byte, 4)
	binary.BigEndian.PutUint32(buffer, value)
	return buffer
}

func uint64Bytes(value uint64) []byte {
	buffer := make([]byte, 8)
	binary.BigEndian.PutUint64(buffer, value)
	return buffer
}

func dial(t *testing.T, serverURL, path string) *websocket.Conn {
	t.Helper()
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(serverURL, "http")+path, nil)
	if err != nil {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		t.Fatalf("dial %s: %v (status %d)", path, err, status)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func send(t *testing.T, conn *websocket.Conn, message []byte) {
	t.Helper()
	if err := conn.WriteMessage(websocket.BinaryMessage, message); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, conn *websocket.Conn) []byte {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	messageType, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if messageType != websocket.BinaryMessage {
		t.Fatalf("unexpected message type %d", messageType)
	}
	return data
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

func TestWebsocketDeviceSession(t *testing.T) {
	runtime, _, network := testRuntime(t)
	server := httptest.NewServer(http.HandlerFunc(runtime.ServeWS))
	defer server.Close()

	conn := dial(t, server.URL, "/alice/@")
	vmac := "0000000000000011"
	send(t, conn, vmacMessageFor(network.Password, vmac))
	send(t, conn, dhcpMessageFor(network.Password, "192.168.202.10/24"))
	reply := read(t, conn)
	decoded, err := decodeDHCP(reply)
	if err != nil {
		t.Fatal(err)
	}
	if cidr := strings.TrimRight(string(decoded.Cidr[:]), "\x00"); cidr != "192.168.202.10/24" {
		t.Fatalf("dhcp reply: %q", cidr)
	}
	ip := uint32(0xC0A8CA0A)
	send(t, conn, authMessageFor(network.Password, ip))
	var device store.Device
	waitFor(t, func() bool {
		value, err := runtime.store.DeviceByNetVMac(context.Background(), network.ID, vmac)
		device = value
		return err == nil && value.Online
	})
	if device.IP != "192.168.202.10" {
		t.Fatalf("device ip: %s", device.IP)
	}
	// Traffic to self is delivered on the control connection.
	send(t, conn, forwardMessageFor(ip, ip))
	if echo := read(t, conn); !bytes.Equal(echo, forwardMessageFor(ip, ip)) {
		t.Fatalf("forward echo: %x", echo)
	}
	waitFor(t, func() bool {
		live := runtime.NetByID(network.ID)
		if live == nil {
			return false
		}
		live.ipsMu.RLock()
		defer live.ipsMu.RUnlock()
		socket := live.ips[ip]
		return socket != nil && socket.dev != nil && atomic.LoadUint64(&socket.dev.model.RX) == forwardMessageLen
	})
	runtime.flush()
	waitFor(t, func() bool {
		value, err := runtime.store.DeviceByID(context.Background(), device.ID)
		return err == nil && value.RX == forwardMessageLen && value.TX == forwardMessageLen
	})

	// Metadata is accepted over ping/pong.
	conn.SetPongHandler(func(value string) error {
		if value != "candy::linux::6.10::laptop" {
			t.Errorf("unexpected pong: %q", value)
		}
		return nil
	})
	if err := conn.WriteControl(websocket.PingMessage, []byte("candy::linux::6.10::laptop"), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		value, err := runtime.store.DeviceByID(context.Background(), device.ID)
		return err == nil && value.Hostname == "laptop"
	})

	if err := conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		value, err := runtime.store.DeviceByID(context.Background(), device.ID)
		return err == nil && !value.Online
	})
}

func TestWebsocketRejectsStaleTimestamp(t *testing.T) {
	runtime, _, network := testRuntime(t)
	server := httptest.NewServer(http.HandlerFunc(runtime.ServeWS))
	defer server.Close()

	conn := dial(t, server.URL, "/alice/@")
	send(t, conn, vmacMessageAt(network.Password, "0000000000000023", time.Now().Add(-10*time.Minute).Unix()))
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, err := conn.ReadMessage()
	var closeErr *websocket.CloseError
	if !errors.As(err, &closeErr) || !strings.Contains(closeErr.Text, "clock out of sync") {
		t.Fatalf("stale timestamp rejected without an explicit close reason: %v", err)
	}
}

func TestWebsocketRejectsWrongSecret(t *testing.T) {
	runtime, _, network := testRuntime(t)
	_ = network
	server := httptest.NewServer(http.HandlerFunc(runtime.ServeWS))
	defer server.Close()

	conn := dial(t, server.URL, "/alice/@")
	send(t, conn, vmacMessageFor("wrong-password", "0000000000000022"))
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("connection with wrong password stayed open")
	}
}

func TestWebsocketMultiConnectionRelay(t *testing.T) {
	runtime, _, network := testRuntime(t)
	server := httptest.NewServer(http.HandlerFunc(runtime.ServeWS))
	defer server.Close()

	control := dial(t, server.URL, "/alice/@")
	vmac := "0000000000000031"
	send(t, control, vmacMessageFor(network.Password, vmac))
	send(t, control, dhcpMessageFor(network.Password, "192.168.202.30/24"))
	_ = read(t, control)
	ip := uint32(0xC0A8CA1E)
	send(t, control, authMessageFor(network.Password, ip))
	waitFor(t, func() bool {
		device, err := runtime.store.DeviceByNetVMac(context.Background(), network.ID, vmac)
		return err == nil && device.Online
	})

	send(t, control, multiMessageFor(typeMulti, 2, [32]byte{}))
	echo := read(t, control)
	if len(echo) != multiMessageLen || echo[0] != typeMulti || echo[1] != 2 {
		t.Fatalf("multi echo: %x", echo)
	}
	var key [32]byte
	copy(key[:], echo[2:])

	data1 := dial(t, server.URL, "/alice/@")
	send(t, data1, multiMessageFor(typeJoin, 2, key))
	if reply := read(t, data1); !bytes.Equal(reply, multiMessageFor(typeJoin, 2, key)) {
		t.Fatalf("join reply: %x", reply)
	}
	data2 := dial(t, server.URL, "/alice/@")
	send(t, data2, multiMessageFor(typeJoin, 2, key))
	_ = read(t, data2)

	waitFor(t, func() bool {
		live := runtime.NetByID(network.ID)
		if live == nil {
			return false
		}
		live.ipsMu.RLock()
		defer live.ipsMu.RUnlock()
		controlSocket := live.ips[ip]
		return controlSocket != nil && controlSocket.relay != nil && controlSocket.relay.live.Load() == 2
	})
	time.Sleep(50 * time.Millisecond)

	// A packet sent on the control connection to itself is delivered through the
	// relay queue to one of the live data connections.
	type readResult struct {
		payload []byte
		err     error
	}
	results := make(chan readResult, 2)
	for _, data := range []*websocket.Conn{data1, data2} {
		go func(conn *websocket.Conn) {
			_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			_, payload, err := conn.ReadMessage()
			results <- readResult{payload: payload, err: err}
		}(data)
	}
	send(t, control, forwardMessageFor(ip, ip))
	received := false
	for i := 0; i < 2; i++ {
		result := <-results
		if result.err == nil && len(result.payload) == forwardMessageLen {
			received = true
		}
	}
	if !received {
		t.Fatal("relay did not deliver the packet over a data connection")
	}

	// Closing all data connections makes traffic fall back to the control
	// connection instead of breaking the session.
	_ = data1.Close()
	_ = data2.Close()
	time.Sleep(150 * time.Millisecond)
	send(t, control, forwardMessageFor(ip, ip))
	_ = control.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := control.ReadMessage(); err != nil {
		t.Fatalf("control fallback failed after data connections were lost: %v", err)
	}
	_ = control.Close()
}

// Peer messages carry a public endpoint address. When no local geographic
// database is configured, resolving that address yields empty values; those
// must not overwrite the location resolved during authentication.
func TestPeerMessageKeepsLocationWithoutLocalDatabase(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}
	_, network, err := st.RegisterUser(ctx, store.User{
		Name: "alice", Password: "x", Token: "token", IP: "1.1.1.1",
	}, store.Net{Name: "@", Password: "netpass", DHCP: "192.168.202.0/24", Broadcast: true}, true)
	if err != nil {
		t.Fatal(err)
	}

	device := store.Device{NetID: network.ID, VMac: "0011223344556677", IP: "192.168.202.10", SessionID: "session-1"}
	if err := st.Activate(ctx, &device); err != nil {
		t.Fatal(err)
	}
	device.Country, device.Region = "JP", "Tokyo"
	if err := st.SaveLocation(ctx, &device); err != nil {
		t.Fatal(err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	rt := &Runtime{store: st, geo: geoip.New(t.TempDir(), st, logger)}
	source, err := stringToUint32(device.IP)
	if err != nil {
		t.Fatal(err)
	}
	socket := &candySocket{
		rt:         rt,
		net:        &Network{ips: make(map[uint32]*candySocket)},
		requestCtx: ctx,
		dev:        &deviceState{model: device, ip: source},
	}
	message := make([]byte, peerMessageLen)
	message[0] = typePeer
	binary.BigEndian.PutUint32(message[1:5], source)
	binary.BigEndian.PutUint32(message[5:9], source)
	binary.BigEndian.PutUint32(message[9:13], uint32(0x08080808))
	if err := socket.handlePeer(message); err != nil {
		t.Fatal(err)
	}

	devices, err := st.DevicesByNet(ctx, network.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 || devices[0].Country != "JP" || devices[0].Region != "Tokyo" {
		t.Fatalf("peer message cleared location: %+v", devices)
	}
}

// A device whose clock is far from the server's must get an explicit rejection
// instead of a silent disconnect.
func TestClockSkewReturnsExplicitError(t *testing.T) {
	socket := &candySocket{net: &Network{model: store.Net{Password: "netpass"}}}
	ip := uint32(0xC0A8CA0A)
	message, err := decodeAuth(authMessageAt("netpass", ip, time.Now().Add(-10*time.Minute).Unix()))
	if err != nil {
		t.Fatal(err)
	}
	err = socket.checkAuth(message)
	var skew *clockSkewError
	if !errors.As(err, &skew) {
		t.Fatalf("expected clock skew error, got %v", err)
	}
	if skew.kind != "auth" || !strings.Contains(err.Error(), "behind") {
		t.Fatalf("unexpected clock skew error: %v", err)
	}
}

func TestOriginAllowed(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "http://10.0.0.2/api/user/info", nil)
	req.Host = "10.0.0.2"
	if !OriginAllowed(req, false, nil) {
		t.Fatal("request without Origin rejected")
	}
	req.Header.Set("Origin", "https://candy.example.com")
	if OriginAllowed(req, false, nil) {
		t.Fatal("cross-origin request accepted")
	}
	req.Header.Set("X-Forwarded-Host", "candy.example.com")
	if OriginAllowed(req, false, nil) {
		t.Fatal("X-Forwarded-Host trusted without trust-proxy")
	}
	if !OriginAllowed(req, true, nil) {
		t.Fatal("forwarded host rejected behind trusted proxy")
	}
	if !OriginAllowed(req, false, []string{"candy.example.com"}) {
		t.Fatal("configured trusted host rejected")
	}
	req.Header.Del("X-Forwarded-Host")
	if OriginAllowed(req, true, []string{"other.example.com"}) {
		t.Fatal("unlisted host accepted")
	}
}
