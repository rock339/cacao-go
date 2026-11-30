package candy

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/rock339/cacao-go/internal/auth"
	"github.com/rock339/cacao-go/internal/store"
)

type deviceState struct {
	model store.Device
	ip    uint32
}

type candySocket struct {
	rt         *Runtime
	net        *Network
	conn       *websocket.Conn
	requestCtx context.Context
	remoteIP   net.IP

	writeMu sync.Mutex

	dev *deviceState

	country          string
	region           string
	locationResolved bool

	forwardQueue chan []byte
	forwardDone  chan struct{}

	relay *relay
	data  bool

	dhcpRequested bool
	dhcpRevision  uint64
}

const (
	// maxClientFrameSize bounds a single WebSocket frame. The largest valid
	// protocol frame is a forwarded IPv4 packet (64 KiB + 21-byte header).
	maxClientFrameSize      = 128 << 10
	controlForwardQueueSize = 1024
)

// ServeWS upgrades an HTTP request to a Candy client connection.
func (r *Runtime) ServeWS(w http.ResponseWriter, req *http.Request) {
	// Register before the upgrade so Stop can never miss an in-flight handler.
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		http.Error(w, "server is shutting down", http.StatusServiceUnavailable)
		return
	}
	r.connWG.Add(1)
	r.mu.Unlock()
	defer r.connWG.Done()

	if !OriginAllowed(req, r.TrustProxy, r.TrustedHosts) {
		r.logger.Warn("reject cross-origin websocket request",
			"origin", req.Header.Get("Origin"), "host", req.Host)
		http.Error(w, "cross-origin websocket request rejected", http.StatusForbidden)
		return
	}
	network := r.NetByPath(req.Context(), req.URL.Path)
	if network == nil {
		http.NotFound(w, req)
		return
	}
	upgrader := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin:     func(*http.Request) bool { return true },
	}
	conn, err := upgrader.Upgrade(w, req, nil)
	if err != nil {
		r.logger.Debug("websocket upgrade failed", "error", err)
		return
	}
	defer conn.Close()
	conn.SetReadLimit(maxClientFrameSize)

	socket := &candySocket{
		rt:           r,
		net:          network,
		conn:         conn,
		requestCtx:   req.Context(),
		remoteIP:     ClientIP(req, r.TrustProxy),
		forwardQueue: make(chan []byte, controlForwardQueueSize),
		forwardDone:  make(chan struct{}),
	}
	defer socket.disconnect()

	var writerWG sync.WaitGroup
	writerWG.Add(1)
	go func() {
		defer writerWG.Done()
		socket.writeForwardQueue()
	}()
	defer func() {
		close(socket.forwardDone)
		writerWG.Wait()
	}()

	conn.SetPingHandler(func(buffer string) error {
		return socket.handlePing(buffer)
	})

	for {
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		messageType, buffer, err := conn.ReadMessage()
		if err != nil {
			r.logger.Debug("read websocket failed", "error", err)
			return
		}
		if messageType != websocket.BinaryMessage {
			continue
		}
		if err := socket.handleMessage(buffer); err != nil {
			var skew *clockSkewError
			if errors.As(err, &skew) {
				// A device with an unsynchronised clock cannot authenticate. Log it
				// at warn level and close with an explicit reason so the failure is
				// visible instead of looking like a random reconnect loop.
				r.logger.Warn("reject client message: system clock mismatch",
					"remote", socket.remoteIP,
					"message", skew.kind,
					"client_timestamp", skew.timestamp,
					"server_timestamp", time.Now().Unix(),
					"window", messageTimeWindow,
					"error", err)
				_ = socket.writeCloseMessage("clock out of sync: set the device time (NTP) and reconnect")
			} else {
				r.logger.Debug("handle client message failed", "error", err)
			}
			return
		}
		if buffer[0] == typeVMac && socket.dev != nil && !socket.locationResolved && r.geo != nil {
			// Only a client that proved knowledge of the network password can reach
			// this point. Resolve outside all network locks to keep the optional
			// ipinfo fallback from stalling other devices. An empty result (no local
			// database, ipinfo unreachable, private client address) is not cached so
			// a later message can retry.
			country, region := r.geo.Location(socket.remoteIP)
			if country != "" || region != "" {
				socket.country, socket.region = country, region
				socket.locationResolved = true
			}
		}
		if socket.data {
			socket.serveRelay()
			return
		}
	}
}

// OriginAllowed reports whether a browser request originates from this site.
// A reverse proxy that rewrites the Host header would otherwise fail the strict
// comparison: when trustProxy is enabled the X-Forwarded-Host value is accepted
// too, and operators can pin extra hostnames with trustedHosts.
func OriginAllowed(req *http.Request, trustProxy bool, trustedHosts []string) bool {
	origin := req.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	if strings.EqualFold(parsed.Host, req.Host) {
		return true
	}
	candidates := append([]string(nil), trustedHosts...)
	if trustProxy {
		if forwarded := req.Header.Get("X-Forwarded-Host"); forwarded != "" {
			candidates = append(candidates, strings.TrimSpace(strings.Split(forwarded, ",")[0]))
		}
	}
	for _, host := range candidates {
		if host != "" && strings.EqualFold(parsed.Host, host) {
			return true
		}
	}
	return false
}

// ClientIP returns the remote client address, optionally trusting proxy headers.
func ClientIP(req *http.Request, trustProxy bool) net.IP {
	if trustProxy {
		if forwarded := req.Header.Get("X-Forwarded-For"); forwarded != "" {
			first := strings.TrimSpace(strings.Split(forwarded, ",")[0])
			if ip := net.ParseIP(first); ip != nil {
				return ip
			}
		}
		if realIP := strings.TrimSpace(req.Header.Get("X-Real-IP")); realIP != "" {
			if ip := net.ParseIP(realIP); ip != nil {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		host = req.RemoteAddr
	}
	return net.ParseIP(host)
}

func (s *candySocket) disconnect() {
	if s.data {
		return
	}
	s.stopRelay()
	s.net.mu.Lock()
	var disconnected *store.Device
	if s.dev != nil && s.dev.model.Online {
		s.dev.model.Online = false
		snapshot := snapshotDevice(s.dev)
		disconnected = &snapshot
		s.net.ipsMu.Lock()
		if s.net.ips[s.dev.ip] == s {
			delete(s.net.ips, s.dev.ip)
		}
		s.net.ipsMu.Unlock()
	}
	s.net.mu.Unlock()
	if disconnected != nil {
		s.rt.persistDisconnect(*disconnected)
	}
}

func (s *candySocket) handleMessage(buffer []byte) error {
	if len(buffer) == 0 {
		return nil
	}
	shared := buffer[0] == typeForward || buffer[0] == typeGeneral || buffer[0] == typeDiscovery
	if shared {
		s.net.mu.RLock()
		defer s.net.mu.RUnlock()
	} else {
		s.net.mu.Lock()
		defer s.net.mu.Unlock()
	}
	if s.net.closed {
		return fmt.Errorf("network was removed or replaced")
	}
	switch buffer[0] {
	case typeAuth:
		return s.handleAuth(buffer)
	case typeForward:
		return s.handleForward(buffer)
	case typeDHCP:
		return s.handleDHCP(buffer)
	case typePeer:
		return s.handlePeer(buffer)
	case typeVMac:
		return s.handleVMac(buffer)
	case typeDiscovery:
		return s.handleDiscovery(buffer)
	case typeMulti:
		return s.handleMulti(buffer)
	case typeJoin:
		return s.handleJoin(buffer)
	case typeGeneral:
		return s.handleGeneral(buffer)
	default:
		return nil
	}
}

func (s *candySocket) writeCloseMessage(text string) error {
	return s.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, text), time.Now().Add(time.Second))
}

func (s *candySocket) writeMessage(buffer []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	return s.conn.WriteMessage(websocket.BinaryMessage, buffer)
}

func (s *candySocket) writePong(buffer []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	return s.conn.WriteMessage(websocket.PongMessage, buffer)
}

func (s *candySocket) handlePing(buffer string) error {
	_ = s.conn.SetReadDeadline(time.Now().Add(60 * time.Second))

	s.net.mu.Lock()
	if s.net.closed {
		s.net.mu.Unlock()
		return fmt.Errorf("network was removed or replaced")
	}
	if s.dev == nil {
		s.net.mu.Unlock()
		return nil
	}
	info := strings.Split(buffer, "::")
	if len(info) < 3 || info[0] != "candy" {
		s.net.mu.Unlock()
		return nil
	}
	s.dev.model.OS = info[1]
	s.dev.model.Version = info[2]
	if len(info) > 3 {
		s.dev.model.Hostname = info[3]
	}
	var snapshot *store.Device
	if s.dev.model.Online {
		deviceCopy := snapshotDevice(s.dev)
		snapshot = &deviceCopy
	}
	s.net.mu.Unlock()

	// Database and socket I/O happen outside the network state lock.
	if snapshot != nil {
		if err := s.rt.store.SaveMeta(s.requestCtx, snapshot); err != nil {
			return err
		}
	}
	return s.writePong([]byte(buffer))
}

// writeForwardQueue drains packets addressed to a control connection without
// blocking packet forwarding under the network state lock.
func (s *candySocket) writeForwardQueue() {
	for {
		select {
		case <-s.forwardDone:
			return
		case buffer := <-s.forwardQueue:
			if err := s.writeMessage(buffer); err != nil {
				_ = s.conn.Close()
				return
			}
			if s.dev != nil {
				atomic.AddUint64(&s.dev.model.RX, uint64(len(buffer)))
			}
		}
	}
}

// messageTimeWindow bounds how old or how far in the future a signed protocol
// timestamp may be. It prevents captured AUTH/VMAC/DHCP frames from being
// replayed indefinitely while tolerating ordinary clock skew.
const messageTimeWindow = 5 * time.Minute

func validMessageTimestamp(timestamp int64) bool {
	if timestamp == 0 {
		return false
	}
	delta := time.Now().Unix() - timestamp
	window := int64(messageTimeWindow / time.Second)
	return delta <= window && delta >= -window
}

// clockSkewError reports a signed frame whose timestamp is outside the allowed
// window. It carries enough detail for the server to explain the rejection to
// the client instead of dropping the connection silently.
type clockSkewError struct {
	kind      string
	timestamp int64
}

func (e *clockSkewError) Error() string {
	delta := time.Duration(time.Now().Unix()-e.timestamp) * time.Second
	if delta < 0 {
		return fmt.Sprintf("%s check failed: timestamp outside allowed window (client clock %s ahead)", e.kind, -delta)
	}
	return fmt.Sprintf("%s check failed: timestamp outside allowed window (client clock %s behind)", e.kind, delta)
}

func (s *candySocket) checkAuth(message authMessage) error {
	var data []byte
	data = append(data, s.net.model.Password...)
	data = binary.BigEndian.AppendUint32(data, message.IP)
	data = binary.BigEndian.AppendUint64(data, uint64(message.Timestamp))
	sum := sha256.Sum256(data)
	if subtle.ConstantTimeCompare(sum[:], message.Hash[:]) != 1 {
		return fmt.Errorf("auth check failed: hash does not match")
	}
	if !validMessageTimestamp(message.Timestamp) {
		return &clockSkewError{kind: "auth", timestamp: message.Timestamp}
	}
	return nil
}

func (s *candySocket) checkDHCP(message dhcpMessage) error {
	var data []byte
	data = append(data, s.net.model.Password...)
	data = binary.BigEndian.AppendUint64(data, uint64(message.Timestamp))
	sum := sha256.Sum256(data)
	if subtle.ConstantTimeCompare(sum[:], message.Hash[:]) != 1 {
		return fmt.Errorf("dhcp check failed: hash does not match")
	}
	if !validMessageTimestamp(message.Timestamp) {
		return &clockSkewError{kind: "dhcp", timestamp: message.Timestamp}
	}
	return nil
}

func (s *candySocket) checkVMac(message vmacMessage) error {
	if message.VMac == "" {
		return fmt.Errorf("vmac check failed: invalid vmac")
	}
	if _, err := strconv.ParseUint(message.VMac, 16, 64); err != nil {
		return fmt.Errorf("vmac check failed: invalid vmac")
	}
	var data []byte
	data = append(data, s.net.model.Password...)
	data = append(data, message.VMac...)
	data = binary.BigEndian.AppendUint64(data, uint64(message.Timestamp))
	sum := sha256.Sum256(data)
	if subtle.ConstantTimeCompare(sum[:], message.Hash[:]) != 1 {
		return fmt.Errorf("vmac check failed: hash does not match")
	}
	if !validMessageTimestamp(message.Timestamp) {
		return &clockSkewError{kind: "vmac", timestamp: message.Timestamp}
	}
	return nil
}

func (s *candySocket) handleAuth(buffer []byte) error {
	message, err := decodeAuth(buffer)
	if err != nil {
		return err
	}
	if err := s.checkAuth(message); err != nil {
		return err
	}
	if s.dev == nil {
		return fmt.Errorf("auth failed: vmac not received")
	}
	if s.dhcpRequested && s.dhcpRevision != s.net.revisions[s.dev.model.VMac] {
		return fmt.Errorf("auth failed: DHCP address changed; reconnect")
	}
	if s.net.net != s.net.mask&message.IP || (^s.net.mask)&message.IP == 0 || (^s.net.mask)&(message.IP+1) == 0 {
		_ = s.writeCloseMessage("ip invalid")
		return fmt.Errorf("auth failed: network does not match")
	}
	ctx := s.requestCtx
	ipString := uint32ToString(message.IP)
	conflict, err := s.net.ipConflict(ctx, ipString, s.dev.model.VMac)
	if err != nil {
		return err
	}
	if conflict {
		_ = s.writeCloseMessage("ip conflict")
		return fmt.Errorf("auth failed: ip conflict: %s", ipString)
	}

	s.net.ipsMu.Lock()
	defer s.net.ipsMu.Unlock()

	// Flush affected sessions before replacing them.
	for _, old := range s.net.ips {
		if old.dev != nil && (old.dev.model.VMac == s.dev.model.VMac || old.dev.ip == message.IP) {
			snapshot := snapshotDevice(old.dev)
			if err := s.rt.store.SaveTraffic(ctx, &snapshot); err != nil && !errorsIsNotFound(err) {
				return err
			}
		}
	}
	candidate := snapshotDevice(s.dev)
	candidate.IP = ipString
	candidate.Online = true
	candidate.SessionID = newSessionToken()
	candidate.Country, candidate.Region = s.country, s.region
	if err := s.rt.store.Activate(ctx, &candidate); err != nil {
		return err
	}
	if old, ok := s.net.ips[message.IP]; ok && old != s {
		old.dev.model.Online = false
		old.stopRelay()
		_ = old.writeCloseMessage("vmac conflict")
		_ = old.conn.Close()
	}
	for ip, old := range s.net.ips {
		if old != s && old.dev != nil && old.dev.model.ID == candidate.ID {
			old.dev.model.Online = false
			old.stopRelay()
			_ = old.writeCloseMessage("vmac conflict")
			_ = old.conn.Close()
			delete(s.net.ips, ip)
		}
	}
	if s.dev.model.Online {
		delete(s.net.ips, s.dev.ip)
	}
	// Never overwrite atomic traffic counters with the snapshot.
	assignDevice(&s.dev.model, candidate)
	s.dev.ip = message.IP
	s.net.ips[message.IP] = s
	return s.updateSystemRoute()
}

func (s *candySocket) handleForward(buffer []byte) error {
	if s.dev == nil {
		return fmt.Errorf("forward failed: conn is not logged in")
	}
	if !s.dev.model.Online {
		return nil
	}
	message, err := decodeForward(buffer)
	if err != nil {
		return err
	}
	atomic.AddUint64(&s.dev.model.TX, uint64(len(buffer)))

	s.net.ipsMu.RLock()
	defer s.net.ipsMu.RUnlock()
	if destination, ok := s.net.ips[message.Dst]; ok {
		destination.sendPacket(buffer)
	}
	broadcast := false
	if s.net.model.Broadcast {
		switch {
		case s.net.net|^s.net.mask == message.Dst:
			broadcast = true
		case message.Dst&0xF0000000 == 0xE0000000:
			broadcast = true
		case message.Dst == 0xFFFFFFFF:
			broadcast = true
		}
	}
	if broadcast {
		for _, destination := range s.net.ips {
			if destination.dev != nil && destination.dev.model.ID != s.dev.model.ID && destination.dev.model.Online {
				destination.sendPacket(buffer)
			}
		}
	}
	return nil
}

func (s *candySocket) handleDHCP(buffer []byte) error {
	message, err := decodeDHCP(buffer)
	if err != nil {
		return err
	}
	if err := s.checkDHCP(message); err != nil {
		return err
	}
	if s.dev == nil {
		return fmt.Errorf("dhcp failed: vmac not received")
	}
	ctx := s.requestCtx
	latestUsable := false
	if device, err := s.rt.store.DeviceByNetVMac(ctx, s.net.model.ID, s.dev.model.VMac); err == nil {
		if addr, err := netip.ParseAddr(device.IP); err == nil && addr.Is4() {
			value := ipToUint32Net(addr)
			if value&s.net.mask == s.net.net && usableHost(value, s.net.mask) {
				conflict, err := s.net.ipConflict(ctx, device.IP, s.dev.model.VMac)
				if err != nil {
					return err
				}
				if !conflict {
					message.Cidr = cidrField(device.IP, s.net.mask)
					latestUsable = true
				}
			}
		}
	} else if !errorsIsNotFound(err) {
		return err
	}

	needNewAddress := false
	if !latestUsable {
		cidr := strings.TrimRight(string(message.Cidr[:]), "\x00")
		if index := strings.IndexByte(cidr, 0); index >= 0 {
			cidr = cidr[:index]
		}
		prefix, err := netip.ParsePrefix(cidr)
		if err != nil || !prefix.Addr().Is4() || ipToUint32Net(prefix.Masked().Addr()) != s.net.net ||
			prefixMask(prefix) != s.net.mask || !usableHost(ipToUint32Net(prefix.Addr()), s.net.mask) {
			needNewAddress = true
		} else {
			ipString := prefix.Addr().String()
			vmac, err := s.rt.store.DeviceVMacAtIP(ctx, s.net.model.ID, ipString)
			switch {
			case err == nil && vmac == s.dev.model.VMac:
				needNewAddress = false
			case errorsIsNotFound(err):
				needNewAddress = false
				message.Cidr = cidrField(ipString, s.net.mask)
			case err != nil:
				return err
			default:
				needNewAddress = true
			}
		}
	}

	if needNewAddress {
		oldHost := s.net.host
		for {
			ipString := s.net.updateHost()
			_, err := s.rt.store.DeviceVMacAtIP(ctx, s.net.model.ID, ipString)
			if errorsIsNotFound(err) {
				message.Cidr = cidrField(ipString, s.net.mask)
				break
			}
			if err != nil {
				return err
			}
			if oldHost == s.net.host {
				_ = s.writeCloseMessage("not enough address")
				return fmt.Errorf("dhcp failed: not enough address")
			}
		}
	}

	s.dhcpRequested = true
	s.dhcpRevision = s.net.revisions[s.dev.model.VMac]
	return s.writeMessage(message.encode())
}

func usableHost(value, mask uint32) bool {
	host := value & ^mask
	return host != 0 && host != ^mask
}

func cidrField(ip string, mask uint32) [cidrFieldLen]byte {
	var field [cidrFieldLen]byte
	ipNet := net.IPNet{IP: net.ParseIP(ip).To4(), Mask: net.IPMask(make([]byte, 4))}
	binary.BigEndian.PutUint32(ipNet.Mask, mask)
	copy(field[:], ipNet.String())
	return field
}

func (s *candySocket) handlePeer(buffer []byte) error {
	if s.dev == nil {
		return fmt.Errorf("peer conn failed: conn is not logged in")
	}
	message, err := decodePeer(buffer)
	if err != nil {
		return err
	}
	if s.dev.ip != message.Src {
		return fmt.Errorf("peer conn failed: source address does not match login information")
	}
	s.net.ipsMu.RLock()
	defer s.net.ipsMu.RUnlock()
	if destination, ok := s.net.ips[message.Dst]; ok {
		_ = destination.writeMessage(buffer)
	}
	if s.rt.geo != nil {
		// LocationLocal only queries locally managed databases. Without one it
		// returns empty values, which must not overwrite a location resolved
		// during authentication; otherwise peer traffic erases the country and
		// region shown in the console.
		country, region := s.rt.geo.LocationLocal(uint32ToIP(message.IP))
		if country != "" || region != "" {
			if country != s.dev.model.Country || region != s.dev.model.Region {
				s.dev.model.Country, s.dev.model.Region = country, region
				if err := s.rt.store.SaveLocation(s.requestCtx, &s.dev.model); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *candySocket) handleVMac(buffer []byte) error {
	if s.dev != nil && s.dev.model.Online {
		return fmt.Errorf("cannot change device identity while online")
	}
	message, err := decodeVMac(buffer)
	if err != nil {
		return err
	}
	if err := s.checkVMac(message); err != nil {
		return err
	}
	s.dev = &deviceState{model: store.Device{NetID: s.net.model.ID, VMac: message.VMac}}
	s.dhcpRequested = false
	s.dhcpRevision = 0
	return nil
}

func (s *candySocket) handleDiscovery(buffer []byte) error {
	if s.dev == nil || !s.dev.model.Online {
		return nil
	}
	message, err := decodeDiscovery(buffer)
	if err != nil {
		return err
	}
	if s.dev.ip != message.Src {
		return fmt.Errorf("discovery failed: source address does not match login information")
	}
	atomic.AddUint64(&s.dev.model.TX, uint64(len(buffer)))
	s.net.ipsMu.RLock()
	defer s.net.ipsMu.RUnlock()
	if destination, ok := s.net.ips[message.Dst]; ok {
		_ = destination.writeMessage(buffer)
		if destination.dev != nil {
			atomic.AddUint64(&destination.dev.model.RX, uint64(len(buffer)))
		}
	}
	if message.Dst == 0xFFFFFFFF {
		for _, destination := range s.net.ips {
			if destination != s && destination.dev != nil && destination.dev.model.Online {
				_ = destination.writeMessage(buffer)
				atomic.AddUint64(&destination.dev.model.RX, uint64(len(buffer)))
			}
		}
	}
	return nil
}

func (s *candySocket) handleGeneral(buffer []byte) error {
	if s.dev == nil || !s.dev.model.Online {
		return nil
	}
	message, err := decodeGeneral(buffer)
	if err != nil {
		return err
	}
	if s.dev.ip != message.Src {
		return fmt.Errorf("general failed: source address does not match login information")
	}
	atomic.AddUint64(&s.dev.model.TX, uint64(len(buffer)))
	s.net.ipsMu.RLock()
	defer s.net.ipsMu.RUnlock()
	if destination, ok := s.net.ips[message.Dst]; ok {
		_ = destination.writeMessage(buffer)
		if destination.dev != nil {
			atomic.AddUint64(&destination.dev.model.RX, uint64(len(buffer)))
		}
	}
	if s.net.model.Broadcast && message.Dst == 0xFFFFFFFF {
		for _, destination := range s.net.ips {
			if destination != s && destination.dev != nil && destination.dev.model.Online {
				_ = destination.writeMessage(buffer)
				atomic.AddUint64(&destination.dev.model.RX, uint64(len(buffer)))
			}
		}
	}
	return nil
}

func (s *candySocket) updateSystemRoute() error {
	routes, err := s.rt.store.RoutesByNet(s.requestCtx, s.net.model.ID)
	if err != nil {
		return err
	}
	entries := make([]routeEntry, 0, len(routes))
	for _, route := range routes {
		deviceAddr, err := stringToUint32(route.DevAddr)
		deviceMask, err2 := stringToUint32(route.DevMask)
		destAddr, err3 := stringToUint32(route.DstAddr)
		destMask, err4 := stringToUint32(route.DstMask)
		nextHop, err5 := stringToUint32(route.NextHop)
		if err != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil {
			s.rt.logger.Warn("skip route with invalid address", "route", route.ID)
			continue
		}
		if deviceAddr != deviceMask&s.dev.ip {
			continue
		}
		entries = append(entries, routeEntry{Dest: destAddr, Mask: destMask, NextHop: nextHop})
		if len(entries) == 255 {
			break
		}
	}
	if len(entries) == 0 {
		return nil
	}
	return s.writeMessage(encodeRoute(entries))
}

func (n *Network) ipConflict(ctx context.Context, ip, vmac string) (bool, error) {
	existing, err := n.rt.store.DeviceVMacAtIP(ctx, n.model.ID, ip)
	if errorsIsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return existing != vmac, nil
}

func newSessionToken() string { return auth.NewToken() }

func errorsIsNotFound(err error) bool { return errors.Is(err, store.ErrNotFound) }
