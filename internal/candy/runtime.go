// Package candy implements the Candy network runtime and WebSocket protocol.
package candy

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rock339/cacao-go/internal/geoip"
	"github.com/rock339/cacao-go/internal/store"
)

var alphaNumeric = regexp.MustCompile(`^[a-zA-Z0-9]+$`)

// MaxLeaseDays bounds network leases so date arithmetic cannot overflow and
// accidental cleanup windows stay reasonable.
const MaxLeaseDays = 36500

// IsAlphaNumeric reports whether s contains only ASCII letters and digits.
func IsAlphaNumeric(s string) bool { return s != "" && alphaNumeric.MatchString(s) }

// IsValidUsername reports whether s is a valid Cacao username.
func IsValidUsername(username string) bool {
	if username == "@" {
		return true
	}
	if len(username) < 3 || len(username) > 32 {
		return false
	}
	return IsAlphaNumeric(username)
}

// ValidDHCP reports whether cidr is an IPv4 prefix with usable hosts.
func ValidDHCP(cidr string) bool {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil || !prefix.Addr().Is4() {
		return false
	}
	return prefix.Bits() <= 30 && prefix.Addr() == prefix.Masked().Addr()
}

func stringToUint32(value string) (uint32, error) {
	addr, err := netip.ParseAddr(value)
	if err != nil || !addr.Is4() {
		return 0, fmt.Errorf("invalid ipv4 address %q", value)
	}
	bytes := addr.As4()
	return binary.BigEndian.Uint32(bytes[:]), nil
}

func uint32ToIP(value uint32) net.IP {
	ip := make(net.IP, net.IPv4len)
	binary.BigEndian.PutUint32(ip, value)
	return ip
}

func uint32ToString(value uint32) string {
	return uint32ToIP(value).String()
}

// Runtime owns every live network and the background persistence jobs.
type Runtime struct {
	store  *store.Store
	geo    *geoip.Manager
	logger *slog.Logger

	// ConfigMu orders database commits and their runtime effects. It must never
	// be acquired inside a database transaction.
	ConfigMu sync.Mutex

	// TrustProxy enables X-Forwarded-For/X-Real-IP/X-Forwarded-Host handling
	// for deployments behind a reverse proxy. It is disabled by default to
	// prevent spoofing.
	TrustProxy bool

	// TrustedHosts lists extra Host values accepted when validating the Origin
	// header. It exists for reverse proxies that rewrite Host without forwarding
	// the original value, which would otherwise reject every API/WebSocket call.
	TrustedHosts []string

	mu       sync.RWMutex
	nets     map[int64]*Network
	stopping bool

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	connWG sync.WaitGroup

	offlineMu sync.Mutex
	offline   map[string]store.Device
}

// NewRuntime creates a runtime. Start must be called before serving requests.
func NewRuntime(st *store.Store, geo *geoip.Manager, logger *slog.Logger) *Runtime {
	return &Runtime{
		store:   st,
		geo:     geo,
		logger:  logger,
		nets:    make(map[int64]*Network),
		offline: make(map[string]store.Device),
	}
}

// Start resets stale online flags, loads networks and launches background jobs.
func (r *Runtime) Start(ctx context.Context) error {
	if err := r.store.ResetOnlineDevices(ctx); err != nil {
		return err
	}
	nets, err := r.store.Nets(ctx)
	if err != nil {
		return err
	}
	for i := range nets {
		if err := r.InsertNet(nets[i]); err != nil {
			// One broken legacy network must not prevent the rest of the service
			// from starting. The administrator can still edit or delete it.
			r.logger.Error("skip invalid network at startup", "network", nets[i].ID, "error", err)
		}
	}
	r.ctx, r.cancel = context.WithCancel(ctx)
	r.wg.Add(3)
	go r.periodic(time.Minute, r.flush)
	go r.periodic(time.Hour, func() {
		enabled, err := r.store.GetConfig(ctx, "autoCleanUser", "false")
		if err == nil && enabled == "true" {
			err = r.CleanInactiveUsers(ctx)
		}
		if err != nil {
			r.logger.Warn("clean inactive users", "error", err)
		}
	})
	go r.periodic(time.Hour, func() {
		if err := r.cleanInactiveDevices(ctx); err != nil {
			r.logger.Warn("clean inactive devices", "error", err)
		}
	})
	return nil
}

// Stop closes all client connections and waits for background jobs.
func (r *Runtime) Stop() {
	if r.cancel != nil {
		r.cancel()
	}
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		return
	}
	r.stopping = true
	nets := make([]*Network, 0, len(r.nets))
	for _, network := range r.nets {
		nets = append(nets, network)
	}
	r.nets = make(map[int64]*Network)
	r.mu.Unlock()
	for _, network := range nets {
		network.close(true)
	}
	r.wg.Wait()
	r.connWG.Wait()
}

func (r *Runtime) periodic(interval time.Duration, fn func()) {
	defer r.wg.Done()
	fn()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
			fn()
		}
	}
}

// Network is a live network with its address pool and connected devices.
type Network struct {
	rt *Runtime

	mu     sync.RWMutex
	closed bool
	model  store.Net
	ips    map[uint32]*candySocket
	ipsMu  sync.RWMutex

	net, mask, host uint32
	revisions       map[string]uint64
}

// InsertNet registers a network in the runtime. Legacy databases may contain a
// CIDR with host bits (for example 192.168.202.1/24); those are normalized to the
// masked network so startup remains compatible.
func (r *Runtime) InsertNet(model store.Net) error {
	prefix, ok := parseNetworkPrefix(model.DHCP)
	if !ok {
		return fmt.Errorf("invalid network cidr %q", model.DHCP)
	}
	networkAddr := ipToUint32Net(prefix.Masked().Addr())
	maskValue := prefixMask(prefix)
	network := &Network{
		rt:        r,
		model:     model,
		ips:       make(map[uint32]*candySocket),
		net:       networkAddr,
		mask:      maskValue,
		host:      rand.Uint32() & ^maskValue,
		revisions: make(map[string]uint64),
	}
	network.updateHost()
	r.mu.Lock()
	r.nets[model.ID] = network
	r.mu.Unlock()
	return nil
}

// parseNetworkPrefix accepts IPv4 prefixes with host bits for reading existing
// databases. New user input is validated separately by ValidDHCP.
func parseNetworkPrefix(cidr string) (netip.Prefix, bool) {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil || !prefix.Addr().Is4() || prefix.Bits() > 30 {
		return netip.Prefix{}, false
	}
	return prefix.Masked(), true
}

func ipToUint32Net(addr netip.Addr) uint32 {
	bytes := addr.As4()
	return binary.BigEndian.Uint32(bytes[:])
}

func prefixMask(prefix netip.Prefix) uint32 {
	bits := prefix.Bits()
	if bits == 0 {
		return 0
	}
	return ^uint32(0) << (32 - bits)
}

// UpdateNet replaces a live network after its database record changed.
func (r *Runtime) UpdateNet(model store.Net) error {
	r.DeleteNet(model.ID)
	return r.InsertNet(model)
}

// DeleteNet removes a network and disconnects its devices.
func (r *Runtime) DeleteNet(id int64) {
	r.mu.Lock()
	network, ok := r.nets[id]
	delete(r.nets, id)
	r.mu.Unlock()
	if ok {
		network.close(true)
	}
}

// ReloadNet disconnects devices but keeps the network registered.
func (r *Runtime) ReloadNet(id int64) {
	r.mu.RLock()
	network, ok := r.nets[id]
	r.mu.RUnlock()
	if ok {
		network.close(false)
	}
}

// NetByID returns a live network.
func (r *Runtime) NetByID(id int64) *Network {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.nets[id]
}

// NetByPath resolves "/username/network" (both optional) to a live network.
func (r *Runtime) NetByPath(ctx context.Context, path string) *Network {
	username, networkName := "@", "@"
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) > 0 && parts[0] != "" {
		if !IsValidUsername(parts[0]) {
			return nil
		}
		username = parts[0]
	}
	if len(parts) > 1 {
		if parts[1] != "@" && !IsAlphaNumeric(parts[1]) {
			return nil
		}
		networkName = parts[1]
	}
	id, err := r.store.NetIDByName(ctx, username, networkName)
	if err != nil {
		r.logger.Debug("resolve network", "path", path, "error", err)
		return nil
	}
	return r.NetByID(id)
}

// updateHost allocates the next usable host address. Callers hold network.mu.
func (n *Network) updateHost() string {
	for {
		n.host = (n.host + 1) & ^n.mask
		if n.host != 0 && n.host != ^n.mask {
			break
		}
	}
	return uint32ToString(n.net | n.host)
}

func (n *Network) close(retire bool) {
	n.mu.Lock()
	if retire {
		n.closed = true
	}
	n.ipsMu.Lock()
	sockets := make([]*candySocket, 0, len(n.ips))
	for _, socket := range n.ips {
		sockets = append(sockets, socket)
	}
	n.ips = make(map[uint32]*candySocket)
	n.ipsMu.Unlock()
	n.mu.Unlock()

	// Closing sockets can block on a slow peer; never hold the network locks
	// while doing it.
	for _, socket := range sockets {
		socket.stopRelay()
		_ = socket.writeCloseMessage("net close")
		_ = socket.conn.Close()
	}
}

func (r *Runtime) flush() {
	ctx := context.Background()
	r.retryDisconnects(ctx)
	r.mu.RLock()
	nets := make([]*Network, 0, len(r.nets))
	for _, network := range r.nets {
		nets = append(nets, network)
	}
	r.mu.RUnlock()
	type target struct {
		device store.Device
		userID int64
	}
	targets := make([]target, 0)
	for _, network := range nets {
		network.mu.RLock()
		network.ipsMu.RLock()
		for _, socket := range network.ips {
			if socket.dev == nil || !socket.dev.model.Online {
				continue
			}
			targets = append(targets, target{
				device: snapshotDevice(socket.dev),
				userID: network.model.UserID,
			})
		}
		network.ipsMu.RUnlock()
		network.mu.RUnlock()
	}
	// No application lock is held while waiting for SQLite.
	users := make(map[int64]bool)
	for _, item := range targets {
		if err := r.store.SaveTraffic(ctx, &item.device); err != nil && !errors.Is(err, store.ErrNotFound) {
			r.logger.Warn("flush device", "device", item.device.ID, "error", err)
		}
		users[item.userID] = true
	}
	for id := range users {
		if err := r.store.TouchUser(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
			r.logger.Warn("refresh user activity", "user", id, "error", err)
		}
	}
}

func (r *Runtime) persistDisconnect(device store.Device) {
	if err := r.store.SaveRxTxOnline(context.Background(), &device); err != nil && !errors.Is(err, store.ErrNotFound) {
		r.logger.Warn("persist disconnected device; queued for retry", "device", device.ID, "error", err)
		r.offlineMu.Lock()
		r.offline[device.SessionID] = device
		r.offlineMu.Unlock()
	}
}

func (r *Runtime) retryDisconnects(ctx context.Context) {
	r.offlineMu.Lock()
	snapshot := make(map[string]store.Device, len(r.offline))
	for key, device := range r.offline {
		snapshot[key] = device
	}
	r.offlineMu.Unlock()
	for key, device := range snapshot {
		err := r.store.SaveRxTxOnline(ctx, &device)
		if err == nil || errors.Is(err, store.ErrNotFound) {
			r.offlineMu.Lock()
			delete(r.offline, key)
			r.offlineMu.Unlock()
		} else {
			r.logger.Warn("retry disconnected device", "device", device.ID, "error", err)
		}
	}
}

// CleanInactiveUsers deletes normal users whose last activity predates the
// configured threshold.
func (r *Runtime) CleanInactiveUsers(ctx context.Context) error {
	r.ConfigMu.Lock()
	defer r.ConfigMu.Unlock()
	value, err := r.store.GetConfig(ctx, "inactiveUserThreshold", "7")
	if err != nil {
		return err
	}
	days, err := strconv.Atoi(value)
	if err != nil || days <= 0 {
		return fmt.Errorf("invalid inactive user threshold %q", value)
	}
	users, err := r.store.Users(ctx)
	if err != nil {
		return err
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	for _, user := range users {
		if user.Role != "normal" || !user.UpdatedAt.Before(cutoff) {
			continue
		}
		ids, err := r.store.DeleteUserTree(ctx, user.ID, &cutoff)
		if err != nil {
			return err
		}
		for _, id := range ids {
			r.DeleteNet(id)
		}
	}
	return nil
}

func (r *Runtime) cleanInactiveDevices(ctx context.Context) error {
	nets, err := r.store.Nets(ctx)
	if err != nil {
		return err
	}
	for _, network := range nets {
		if network.Lease == 0 {
			continue
		}
		if network.Lease > MaxLeaseDays {
			r.logger.Warn("skip network with excessive lease", "network", network.ID, "lease", network.Lease)
			continue
		}
		devices, err := r.store.DevicesByNet(ctx, network.ID)
		if err != nil {
			return err
		}
		cutoff := time.Now().AddDate(0, 0, -int(network.Lease))
		for _, device := range devices {
			if !device.Online && device.UpdatedAt.Before(cutoff) {
				if err := r.store.DeleteExpiredDevice(ctx, device.ID, cutoff); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// UpdateDeviceIP validates and applies an administrative virtual-IP change and
// disconnects only the affected device.
func (r *Runtime) UpdateDeviceIP(ctx context.Context, userID, deviceID int64, address string) (store.Device, error) {
	r.ConfigMu.Lock()
	defer r.ConfigMu.Unlock()
	device, err := r.store.DeviceByID(ctx, deviceID)
	if err != nil {
		return store.Device{}, err
	}
	network := r.NetByID(device.NetID)
	var rx, tx uint64
	if network != nil {
		network.mu.Lock()
		defer network.mu.Unlock()
		for _, socket := range network.ips {
			if socket.dev != nil && socket.dev.model.ID == deviceID {
				rx = atomic.LoadUint64(&socket.dev.model.RX)
				tx = atomic.LoadUint64(&socket.dev.model.TX)
			}
		}
	}
	saved, updated, err := r.store.UpdateDeviceIP(ctx, userID, deviceID, address, rx, tx)
	if err != nil || !updated || network == nil {
		return saved, err
	}
	network.revisions[saved.VMac]++
	network.ipsMu.Lock()
	defer network.ipsMu.Unlock()
	for ip, socket := range network.ips {
		if socket.dev != nil && socket.dev.model.ID == deviceID {
			socket.dev.model.Online = false
			socket.stopRelay()
			delete(network.ips, ip)
			_ = socket.writeCloseMessage("ip changed")
			_ = socket.conn.Close()
		}
	}
	return saved, nil
}

func snapshotDevice(device *deviceState) store.Device {
	model := &device.model
	return store.Device{
		ID:        model.ID,
		CreatedAt: model.CreatedAt,
		UpdatedAt: model.UpdatedAt,
		NetID:     model.NetID,
		VMac:      model.VMac,
		SessionID: model.SessionID,
		IP:        model.IP,
		Online:    model.Online,
		OS:        model.OS,
		Version:   model.Version,
		Hostname:  model.Hostname,
		Country:   model.Country,
		Region:    model.Region,
		RX:        atomic.LoadUint64(&model.RX),
		TX:        atomic.LoadUint64(&model.TX),
	}
}

// assignDevice copies every field except the atomic traffic counters.
func assignDevice(dst *store.Device, src store.Device) {
	dst.ID = src.ID
	dst.CreatedAt = src.CreatedAt
	dst.UpdatedAt = src.UpdatedAt
	dst.NetID = src.NetID
	dst.VMac = src.VMac
	dst.SessionID = src.SessionID
	dst.IP = src.IP
	dst.Online = src.Online
	dst.OS = src.OS
	dst.Version = src.Version
	dst.Hostname = src.Hostname
	dst.Country = src.Country
	dst.Region = src.Region
}
