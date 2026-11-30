package candy

import (
	"crypto/rand"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const relayQueueSize = 1024

var (
	relayStaleAfter      = 25 * time.Second
	relayPingInterval    = 15 * time.Second
	relayDataReadTimeout = 45 * time.Second
)

type relaySlot struct {
	ws         *candySocket
	lastActive int64
}

type relay struct {
	key        [32]byte
	target     int
	staleAfter time.Duration

	mu     sync.Mutex
	closed bool
	slots  map[*candySocket]*relaySlot

	live  atomic.Int32
	queue chan []byte
	done  chan struct{}
}

func newRelay(key [32]byte, target int) *relay {
	return &relay{
		key:        key,
		target:     target,
		staleAfter: relayStaleAfter,
		slots:      make(map[*candySocket]*relaySlot),
		queue:      make(chan []byte, relayQueueSize),
		done:       make(chan struct{}),
	}
}

func (r *relay) matches(key [32]byte) bool { return r.key == key }

func (r *relay) admit(ws *candySocket, now int64) bool {
	var evicted *candySocket
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return false
	}
	if len(r.slots) >= r.target {
		var stale *relaySlot
		for _, slot := range r.slots {
			if now-slot.lastActive > int64(r.staleAfter) && (stale == nil || slot.lastActive < stale.lastActive) {
				stale = slot
			}
		}
		if stale != nil {
			delete(r.slots, stale.ws)
			r.live.Add(-1)
			evicted = stale.ws
		} else if len(r.slots) >= r.target+1 {
			r.mu.Unlock()
			return false
		}
	}
	r.slots[ws] = &relaySlot{ws: ws, lastActive: now}
	r.live.Add(1)
	r.mu.Unlock()
	if evicted != nil {
		_ = evicted.conn.Close()
	}
	return true
}

func (r *relay) touch(ws *candySocket, now int64) {
	r.mu.Lock()
	if slot, ok := r.slots[ws]; ok {
		slot.lastActive = now
	}
	r.mu.Unlock()
}

func (r *relay) unregister(ws *candySocket) {
	drained := false
	r.mu.Lock()
	if _, ok := r.slots[ws]; ok {
		delete(r.slots, ws)
		if r.live.Add(-1) == 0 {
			drained = true
		}
	}
	r.mu.Unlock()
	if drained {
		r.drain()
	}
}

func (r *relay) enqueue(buffer []byte) bool {
	if r.live.Load() == 0 {
		return false
	}
	select {
	case <-r.done:
		return false
	default:
	}
	select {
	case r.queue <- buffer:
	default:
		// Drop when the queue is full, matching the single-connection path.
	}
	return true
}

func (r *relay) stop() {
	connections := make([]*candySocket, 0)
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	close(r.done)
	for _, slot := range r.slots {
		connections = append(connections, slot.ws)
	}
	r.slots = make(map[*candySocket]*relaySlot)
	r.live.Store(0)
	r.mu.Unlock()
	for _, ws := range connections {
		_ = ws.conn.Close()
	}
	r.drain()
}

func (r *relay) drain() {
	for {
		select {
		case <-r.queue:
		default:
			return
		}
	}
}

func (r *relay) writeLoop(ws *candySocket, done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case <-r.done:
			return
		case buffer := <-r.queue:
			if err := ws.writeMessage(buffer); err != nil {
				_ = ws.conn.Close()
				return
			}
			if ws.dev != nil {
				atomic.AddUint64(&ws.dev.model.RX, uint64(len(buffer)))
			}
		}
	}
}

func (r *relay) pingLoop(ws *candySocket, done <-chan struct{}) {
	ticker := time.NewTicker(relayPingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-r.done:
			return
		case <-ticker.C:
			if err := ws.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second)); err != nil {
				_ = ws.conn.Close()
				return
			}
		}
	}
}

func (ws *candySocket) serveRelay() {
	r := ws.relay
	if r == nil {
		return
	}
	done := make(chan struct{})
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		r.writeLoop(ws, done)
	}()
	go func() {
		defer workers.Done()
		r.pingLoop(ws, done)
	}()
	defer func() {
		close(done)
		_ = ws.conn.Close()
		workers.Wait()
		r.unregister(ws)
	}()

	ws.conn.SetPingHandler(func(buffer string) error {
		_ = ws.conn.SetReadDeadline(time.Now().Add(relayDataReadTimeout))
		r.touch(ws, time.Now().UnixNano())
		return ws.writePong([]byte(buffer))
	})
	ws.conn.SetPongHandler(func(string) error {
		_ = ws.conn.SetReadDeadline(time.Now().Add(relayDataReadTimeout))
		r.touch(ws, time.Now().UnixNano())
		return nil
	})

	for {
		_ = ws.conn.SetReadDeadline(time.Now().Add(relayDataReadTimeout))
		messageType, buffer, err := ws.conn.ReadMessage()
		if err != nil {
			return
		}
		r.touch(ws, time.Now().UnixNano())
		if messageType != websocket.BinaryMessage || len(buffer) < forwardMessageLen || buffer[0] != typeForward {
			return
		}
		if err := ws.handleRelayForward(buffer); err != nil {
			return
		}
	}
}

func (ws *candySocket) handleRelayForward(buffer []byte) error {
	ws.net.mu.RLock()
	defer ws.net.mu.RUnlock()
	if ws.net.closed {
		return fmt.Errorf("network was removed or replaced")
	}
	return ws.handleForward(buffer)
}

func (ws *candySocket) sendPacket(buffer []byte) {
	if ws.relay != nil && ws.relay.enqueue(buffer) {
		return
	}
	if ws.dev == nil {
		return
	}
	select {
	case <-ws.forwardDone:
		return
	default:
	}
	select {
	case ws.forwardQueue <- buffer:
	default:
		// Drop when the bounded control queue is full, matching the relay queue
		// behaviour instead of blocking every device behind one slow client.
	}
}

func (ws *candySocket) stopRelay() {
	if ws.relay != nil {
		ws.relay.stop()
	}
}

func (ws *candySocket) handleMulti(buffer []byte) error {
	count, _, err := decodeMulti(buffer)
	if err != nil {
		return err
	}
	if ws.dev == nil || !ws.dev.model.Online || ws.relay != nil {
		return nil
	}
	if count == 0 {
		return nil
	}
	if count > 7 {
		count = 7
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		ws.rt.logger.Warn("relay key generation failed", "error", err)
		return nil
	}
	echo := make([]byte, len(buffer))
	copy(echo, buffer)
	echo[1] = count
	copy(echo[2:], key[:])
	ws.relay = newRelay(key, int(count))
	if err := ws.writeMessage(echo); err != nil {
		ws.relay = nil
		return err
	}
	ws.rt.logger.Debug("relay negotiated", "target", count)
	return nil
}

func (ws *candySocket) handleJoin(buffer []byte) error {
	_, key, err := decodeMulti(buffer)
	if err != nil {
		return err
	}
	if ws.dev != nil && ws.dev.model.Online {
		return fmt.Errorf("relay join failed: connection is already authorized")
	}
	var control *candySocket
	ws.net.ipsMu.RLock()
	for _, candidate := range ws.net.ips {
		if candidate.relay == nil || candidate.dev == nil || !candidate.dev.model.Online {
			continue
		}
		if candidate.relay.matches(key) {
			control = candidate
			break
		}
	}
	ws.net.ipsMu.RUnlock()
	if control == nil {
		return fmt.Errorf("relay join failed: unknown key")
	}
	if !control.relay.admit(ws, time.Now().UnixNano()) {
		return fmt.Errorf("relay join failed: no capacity")
	}
	ws.dev = control.dev
	ws.relay = control.relay
	ws.data = true
	if err := ws.writeMessage(buffer); err != nil {
		control.relay.unregister(ws)
		return err
	}
	ws.rt.logger.Debug("relay data connection joined", "target", control.relay.target)
	return nil
}
