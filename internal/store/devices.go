package store

import (
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"sync"
	"time"
)

// Device sessions live in memory only; the SQLite schema is unchanged. Each
// identity has an operation lock that orders activation with delayed writes.
type deviceKey struct {
	netID int64
	vmac  string
}

type sessionState struct {
	sync.Mutex
	token string
}

var deviceSessions sync.Map

func sessionFor(netID int64, vmac string) *sessionState {
	value, _ := deviceSessions.LoadOrStore(deviceKey{netID, vmac}, &sessionState{})
	return value.(*sessionState)
}

func forgetDeviceSession(netID int64, vmac string) {
	deviceSessions.Delete(deviceKey{netID, vmac})
}

func forgetNetDeviceSessions(netID int64) {
	deviceSessions.Range(func(key, _ any) bool {
		if identity, ok := key.(deviceKey); ok && identity.netID == netID {
			deviceSessions.Delete(key)
		}
		return true
	})
}

// AttachSession adds the current in-memory session token to d.
func AttachSession(d *Device) {
	if d == nil {
		return
	}
	if value, ok := deviceSessions.Load(deviceKey{d.NetID, d.VMac}); ok {
		state := value.(*sessionState)
		state.Lock()
		d.SessionID = state.token
		state.Unlock()
	}
}

const deviceColumns = `id, created_at, updated_at, net_id, vmac, ip, online, os, version, hostname, country, region, rx, tx`

func scanDevice(scanner interface{ Scan(...any) error }) (Device, error) {
	var (
		d                Device
		created, updated sql.NullTime
	)
	err := scanner.Scan(&d.ID, &created, &updated, &d.NetID, &d.VMac, &d.IP, &d.Online,
		&d.OS, &d.Version, &d.Hostname, &d.Country, &d.Region, &d.RX, &d.TX)
	if err != nil {
		return Device{}, err
	}
	d.CreatedAt, d.UpdatedAt = scanTime(created), scanTime(updated)
	return d, nil
}

// DeviceByID returns one active device and attaches its session.
func (s *Store) DeviceByID(ctx context.Context, id int64) (Device, error) {
	if id == 0 {
		return Device{}, ErrNotFound
	}
	d, err := scanDevice(s.db.QueryRowContext(ctx, `SELECT `+deviceColumns+` FROM devices
		WHERE id = ? AND deleted_at IS NULL`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Device{}, ErrNotFound
	}
	if err != nil {
		return Device{}, err
	}
	AttachSession(&d)
	return d, nil
}

// DeviceByNetVMac returns a device identified by network and virtual MAC.
func (s *Store) DeviceByNetVMac(ctx context.Context, netID int64, vmac string) (Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+deviceColumns+` FROM devices
		WHERE net_id = ? AND vmac = ? AND deleted_at IS NULL LIMIT 2`, netID, vmac)
	if err != nil {
		return Device{}, err
	}
	defer rows.Close()
	var devices []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return Device{}, err
		}
		devices = append(devices, d)
	}
	if err := rows.Err(); err != nil {
		return Device{}, err
	}
	switch len(devices) {
	case 0:
		return Device{}, ErrNotFound
	case 1:
		AttachSession(&devices[0])
		return devices[0], nil
	default:
		return Device{}, ErrAmbiguousData
	}
}

// DeviceVMacAtIP returns the virtual MAC reserving ip in a network.
func (s *Store) DeviceVMacAtIP(ctx context.Context, netID int64, ip string) (string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT vmac FROM devices
		WHERE net_id = ? AND ip = ? AND deleted_at IS NULL LIMIT 2`, netID, ip)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var vmaces []string
	for rows.Next() {
		var vmac string
		if err := rows.Scan(&vmac); err != nil {
			return "", err
		}
		vmaces = append(vmaces, vmac)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	switch len(vmaces) {
	case 0:
		return "", ErrNotFound
	case 1:
		return vmaces[0], nil
	default:
		return "", ErrAmbiguousData
	}
}

// DevicesByNet returns all active devices of a network.
func (s *Store) DevicesByNet(ctx context.Context, netID int64) ([]Device, error) {
	return s.queryDevices(ctx, `SELECT `+deviceColumns+` FROM devices
		WHERE net_id = ? AND deleted_at IS NULL ORDER BY id`, netID)
}

// DevicesByUser returns active devices belonging to a user.
func (s *Store) DevicesByUser(ctx context.Context, userID int64) ([]Device, error) {
	return s.queryDevices(ctx, `SELECT `+prefixedDeviceColumns+` FROM devices
		JOIN nets ON nets.id = devices.net_id AND nets.deleted_at IS NULL
		WHERE nets.user_id = ? AND devices.deleted_at IS NULL ORDER BY devices.id`, userID)
}

const prefixedDeviceColumns = `devices.id, devices.created_at, devices.updated_at, devices.net_id, devices.vmac,
	devices.ip, devices.online, devices.os, devices.version, devices.hostname, devices.country, devices.region,
	devices.rx, devices.tx`

func (s *Store) queryDevices(ctx context.Context, query string, args ...any) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var devices []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		AttachSession(&d)
		devices = append(devices, d)
	}
	return devices, rows.Err()
}

// Activate persists a device session. The in-memory token is published only
// after the transaction commits.
func (s *Store) Activate(ctx context.Context, d *Device) error {
	input := *d
	state := sessionFor(input.NetID, input.VMac)
	state.Lock()
	defer state.Unlock()
	var saved Device
	err := s.WithTx(ctx, func(tx *Tx) error {
		saved = Device{}
		var parent int64
		err := tx.QueryRow(ctx, `SELECT id FROM nets WHERE id = ? AND deleted_at IS NULL`, input.NetID).Scan(&parent)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+deviceColumns+` FROM devices
			WHERE net_id = ? AND vmac = ? AND deleted_at IS NULL LIMIT 2`, input.NetID, input.VMac)
		if err != nil {
			return err
		}
		var devices []Device
		for rows.Next() {
			device, err := scanDevice(rows)
			if err != nil {
				rows.Close()
				return err
			}
			devices = append(devices, device)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(devices) > 1 {
			return ErrAmbiguousData
		}
		if len(devices) == 1 {
			saved = devices[0]
		}
		now := time.Now()
		nowValue := databaseTime(now)
		saved.NetID = input.NetID
		saved.VMac = input.VMac
		saved.SessionID = input.SessionID
		saved.IP = input.IP
		saved.Online = true
		// A reconnecting device may authenticate before its location can be
		// resolved (no local GeoIP database, ipinfo unreachable, private address).
		// Empty values must not erase the location saved by an earlier session.
		if input.Country != "" {
			saved.Country = input.Country
		}
		if input.Region != "" {
			saved.Region = input.Region
		}
		if _, err := tx.Exec(ctx, `UPDATE devices SET online = 0, updated_at = ?
			WHERE net_id = ? AND ip = ? AND online = 1 AND deleted_at IS NULL`, nowValue, input.NetID, input.IP); err != nil {
			return err
		}
		if saved.ID == 0 {
			result, err := tx.Exec(ctx, `INSERT INTO devices (created_at, updated_at, net_id, vmac, ip, online, os, version, hostname, country, region, rx, tx)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0)`,
				nowValue, nowValue, saved.NetID, saved.VMac, saved.IP, true, saved.OS, saved.Version, saved.Hostname, saved.Country, saved.Region)
			if err != nil {
				return err
			}
			saved.ID, _ = result.LastInsertId()
			saved.CreatedAt = now
		} else {
			if _, err := tx.Exec(ctx, `UPDATE devices SET ip = ?, online = 1, country = ?, region = ?, updated_at = ?
				WHERE id = ? AND deleted_at IS NULL`, saved.IP, saved.Country, saved.Region, nowValue, saved.ID); err != nil {
				return err
			}
		}
		saved.UpdatedAt = now
		return nil
	})
	if err != nil {
		return err
	}
	state.token = input.SessionID
	*d = saved
	return nil
}

func (s *Store) sessionWrite(d *Device, ctx context.Context, fn func(*Tx) error) error {
	if d == nil || d.ID == 0 || d.SessionID == "" {
		return ErrNotFound
	}
	value, ok := deviceSessions.Load(deviceKey{d.NetID, d.VMac})
	if !ok {
		return ErrNotFound
	}
	state := value.(*sessionState)
	state.Lock()
	defer state.Unlock()
	if state.token != d.SessionID {
		return ErrNotFound
	}
	return s.WithTx(ctx, fn)
}

// SaveTraffic persists monotonic traffic counters for a live session.
func (s *Store) SaveTraffic(ctx context.Context, d *Device) error {
	return s.sessionWrite(d, ctx, func(tx *Tx) error {
		result, err := tx.Exec(ctx, `UPDATE devices SET rx = max(rx, ?), tx = max(tx, ?), updated_at = ?
			WHERE id = ? AND net_id = ? AND vmac = ? AND deleted_at IS NULL`,
			d.RX, d.TX, databaseTime(time.Now()), d.ID, d.NetID, d.VMac)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// SaveRxTxOnline persists traffic and the online flag after a disconnect.
func (s *Store) SaveRxTxOnline(ctx context.Context, d *Device) error {
	return s.sessionWrite(d, ctx, func(tx *Tx) error {
		result, err := tx.Exec(ctx, `UPDATE devices SET rx = max(rx, ?), tx = max(tx, ?), online = ?, updated_at = ?
			WHERE id = ? AND net_id = ? AND vmac = ? AND deleted_at IS NULL`,
			d.RX, d.TX, d.Online, databaseTime(time.Now()), d.ID, d.NetID, d.VMac)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// SaveLocation persists a device's geographic location.
func (s *Store) SaveLocation(ctx context.Context, d *Device) error {
	return s.sessionWrite(d, ctx, func(tx *Tx) error {
		result, err := tx.Exec(ctx, `UPDATE devices SET country = ?, region = ?, updated_at = ?
			WHERE id = ? AND net_id = ? AND vmac = ? AND deleted_at IS NULL`,
			d.Country, d.Region, databaseTime(time.Now()), d.ID, d.NetID, d.VMac)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// SaveMeta persists client OS, version and hostname.
func (s *Store) SaveMeta(ctx context.Context, d *Device) error {
	return s.sessionWrite(d, ctx, func(tx *Tx) error {
		result, err := tx.Exec(ctx, `UPDATE devices SET os = ?, version = ?, hostname = ?, updated_at = ?
			WHERE id = ? AND net_id = ? AND vmac = ? AND deleted_at IS NULL`,
			d.OS, d.Version, d.Hostname, databaseTime(time.Now()), d.ID, d.NetID, d.VMac)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// UpdateDeviceIP validates and reserves a new virtual IPv4 address.
// Traffic counters are a snapshot taken while the runtime network lock is held.
func (s *Store) UpdateDeviceIP(ctx context.Context, userID, deviceID int64, address string, rx, txBytes uint64) (Device, bool, error) {
	var saved Device
	updated := false
	err := s.WithTx(ctx, func(tx *Tx) error {
		saved = Device{}
		updated = false
		if deviceID == 0 {
			return ErrNotFound
		}
		var err error
		saved, err = scanDevice(tx.QueryRow(ctx, `SELECT `+deviceColumns+` FROM devices WHERE id = ? AND deleted_at IS NULL`, deviceID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var (
			network  Net
			created  sql.NullTime
			modified sql.NullTime
		)
		err = tx.QueryRow(ctx, `SELECT id, created_at, updated_at, user_id, name, password, dhcp, broadcast, lease
			FROM nets WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, saved.NetID, userID).
			Scan(&network.ID, &created, &modified, &network.UserID, &network.Name, &network.Password, &network.DHCP, &network.Broadcast, &network.Lease)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(address)
		prefix, prefixErr := netip.ParsePrefix(network.DHCP)
		if err != nil || !ip.Is4() || prefixErr != nil || !prefix.Addr().Is4() || prefix.Bits() > 30 || !prefix.Contains(ip) {
			return ErrInvalidDeviceIP
		}
		base := prefix.Masked().Addr().As4()
		last := base
		for bit := prefix.Bits(); bit < 32; bit++ {
			last[bit/8] |= 1 << (7 - bit%8)
		}
		if ip == netip.AddrFrom4(base) || ip == netip.AddrFrom4(last) {
			return ErrInvalidDeviceIP
		}
		var identities int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM devices WHERE net_id = ? AND vmac = ? AND deleted_at IS NULL`,
			saved.NetID, saved.VMac).Scan(&identities); err != nil {
			return err
		}
		if identities != 1 {
			return ErrAmbiguousData
		}
		var conflicts int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM devices WHERE net_id = ? AND ip = ? AND id <> ? AND deleted_at IS NULL`,
			saved.NetID, ip.String(), saved.ID).Scan(&conflicts); err != nil {
			return err
		}
		if conflicts > 0 {
			return ErrDeviceIPConflict
		}
		if saved.IP == ip.String() {
			return nil
		}
		result, err := tx.Exec(ctx, `UPDATE devices SET ip = ?, online = 0, rx = max(rx, ?), tx = max(tx, ?), updated_at = ?
			WHERE id = ? AND deleted_at IS NULL`, ip.String(), rx, txBytes, databaseTime(time.Now()), saved.ID)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrNotFound
		}
		saved.IP = ip.String()
		saved.Online = false
		saved.RX = max(saved.RX, rx)
		saved.TX = max(saved.TX, txBytes)
		updated = true
		return nil
	})
	return saved, updated, err
}

// ResetOnlineDevices clears stale online flags at startup.
func (s *Store) ResetOnlineDevices(ctx context.Context) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.Exec(ctx, `UPDATE devices SET online = 0 WHERE online = 1 AND deleted_at IS NULL`)
		return err
	})
}

// DeleteDevice soft-deletes an offline device.
func (s *Store) DeleteDevice(ctx context.Context, id int64) error {
	var netID int64
	var vmac string
	err := s.WithTx(ctx, func(tx *Tx) error {
		netID, vmac = 0, ""
		var online bool
		err := tx.QueryRow(ctx, `SELECT online, net_id, vmac FROM devices WHERE id = ? AND deleted_at IS NULL`, id).
			Scan(&online, &netID, &vmac)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if online {
			return ErrDeviceOnline
		}
		now := databaseTime(time.Now())
		_, err = tx.Exec(ctx, `UPDATE devices SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL`, now, id)
		return err
	})
	if err == nil {
		forgetDeviceSession(netID, vmac)
	}
	return err
}

// DeleteExpiredDevice soft-deletes an offline device older than cutoff.
func (s *Store) DeleteExpiredDevice(ctx context.Context, id int64, cutoff time.Time) error {
	var netID int64
	var vmac string
	err := s.WithTx(ctx, func(tx *Tx) error {
		netID, vmac = 0, ""
		err := tx.QueryRow(ctx, `SELECT net_id, vmac FROM devices
			WHERE id = ? AND online = 0 AND updated_at < ? AND deleted_at IS NULL`, id, databaseTime(cutoff)).
			Scan(&netID, &vmac)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		now := databaseTime(time.Now())
		_, err = tx.Exec(ctx, `UPDATE devices SET deleted_at = ?
			WHERE id = ? AND online = 0 AND updated_at < ? AND deleted_at IS NULL`, now, id, databaseTime(cutoff))
		return err
	})
	if err == nil && vmac != "" {
		forgetDeviceSession(netID, vmac)
	}
	return err
}
