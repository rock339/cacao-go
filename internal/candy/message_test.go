package candy

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"
	"time"
)

func mustPrefix(t *testing.T, value string) netip.Prefix {
	t.Helper()
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		t.Fatal(err)
	}
	return prefix
}

func TestAuthMessageLayout(t *testing.T) {
	buffer := make([]byte, authMessageLen)
	buffer[0] = typeAuth
	binary.BigEndian.PutUint32(buffer[1:5], 0xC0A8CA0A)
	binary.BigEndian.PutUint64(buffer[5:13], 1700000000)
	copy(buffer[13:], bytes.Repeat([]byte{0xAB}, 32))
	message, err := decodeAuth(buffer)
	if err != nil {
		t.Fatal(err)
	}
	if message.IP != 0xC0A8CA0A || message.Timestamp != 1700000000 || message.Hash[0] != 0xAB {
		t.Fatalf("unexpected message: %+v", message)
	}
	if _, err := decodeAuth(buffer[:44]); err == nil {
		t.Fatal("short auth message accepted")
	}
}

func TestForwardMessageLayout(t *testing.T) {
	buffer := make([]byte, forwardMessageLen)
	buffer[0] = typeForward
	binary.BigEndian.PutUint32(buffer[13:17], 0x01020304)
	binary.BigEndian.PutUint32(buffer[17:21], 0x05060708)
	message, err := decodeForward(buffer)
	if err != nil {
		t.Fatal(err)
	}
	if message.Src != 0x01020304 || message.Dst != 0x05060708 {
		t.Fatalf("unexpected message: %+v", message)
	}
}

func TestDHCPMessageRoundTrip(t *testing.T) {
	message := dhcpMessage{Timestamp: 123456789, Cidr: cidrField("192.168.202.10", prefixMask(mustPrefix(t, "192.168.202.0/24")))}
	message.Hash[0] = 1
	encoded := message.encode()
	if len(encoded) != dhcpMessageLen {
		t.Fatalf("encoded length %d", len(encoded))
	}
	decoded, err := decodeDHCP(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Timestamp != message.Timestamp || decoded.Hash[0] != 1 {
		t.Fatalf("unexpected message: %+v", decoded)
	}
	if got := string(bytes.TrimRight(decoded.Cidr[:], "\x00")); got != "192.168.202.10/24" {
		t.Fatalf("cidr: %q", got)
	}
}

func TestVMacAndPeerLayout(t *testing.T) {
	vmacBuffer := make([]byte, vmacMessageLen)
	vmacBuffer[0] = typeVMac
	copy(vmacBuffer[1:17], "0000000000000011")
	binary.BigEndian.PutUint64(vmacBuffer[17:25], 42)
	vmac, err := decodeVMac(vmacBuffer)
	if err != nil {
		t.Fatal(err)
	}
	if vmac.VMac != "0000000000000011" || vmac.Timestamp != 42 {
		t.Fatalf("unexpected vmac: %+v", vmac)
	}

	peerBuffer := make([]byte, peerMessageLen)
	peerBuffer[0] = typePeer
	binary.BigEndian.PutUint32(peerBuffer[1:5], 1)
	binary.BigEndian.PutUint32(peerBuffer[5:9], 2)
	binary.BigEndian.PutUint32(peerBuffer[9:13], 3)
	binary.BigEndian.PutUint16(peerBuffer[13:15], 4)
	peer, err := decodePeer(peerBuffer)
	if err != nil {
		t.Fatal(err)
	}
	if peer.Src != 1 || peer.Dst != 2 || peer.IP != 3 || peer.Port != 4 {
		t.Fatalf("unexpected peer: %+v", peer)
	}
}

func TestRouteEncoding(t *testing.T) {
	encoded := encodeRoute([]routeEntry{{Dest: 1, Mask: 2, NextHop: 3}, {Dest: 4, Mask: 5, NextHop: 6}})
	if len(encoded) != routeHeaderLen+2*routeEntryLen || encoded[0] != typeRoute || encoded[1] != 2 {
		t.Fatalf("unexpected route encoding: %v", encoded)
	}
	if binary.BigEndian.Uint32(encoded[4:8]) != 1 || binary.BigEndian.Uint32(encoded[16:20]) != 4 {
		t.Fatalf("unexpected route entries: %v", encoded)
	}
}

func TestMultiMessage(t *testing.T) {
	buffer := make([]byte, multiMessageLen)
	buffer[0] = typeMulti
	buffer[1] = 3
	copy(buffer[2:], bytes.Repeat([]byte{7}, 32))
	count, key, err := decodeMulti(buffer)
	if err != nil || count != 3 || key[0] != 7 || key[31] != 7 {
		t.Fatalf("unexpected multi: %d %v %v", count, key, err)
	}
	if _, _, err := decodeMulti(buffer[:33]); err == nil {
		t.Fatal("short multi accepted")
	}
}

func TestMessageTimestampWindow(t *testing.T) {
	now := time.Now().Unix()
	if !validMessageTimestamp(now) || !validMessageTimestamp(now-300) || !validMessageTimestamp(now+300) {
		t.Fatal("current timestamp rejected")
	}
	for _, timestamp := range []int64{0, now - 301, now + 301} {
		if validMessageTimestamp(timestamp) {
			t.Fatalf("stale/far-future timestamp accepted: %d", timestamp)
		}
	}
}

func TestValidationHelpers(t *testing.T) {
	if !IsValidUsername("@") || !IsValidUsername("alice") || IsValidUsername("a") || IsValidUsername("bad name") {
		t.Fatal("username validation mismatch")
	}
	if !ValidDHCP("192.168.202.0/24") || ValidDHCP("192.168.202.0/31") || ValidDHCP("::1/64") {
		t.Fatal("dhcp validation mismatch")
	}
	if usableHost(0xC0A8CA00, 0xFFFFFF00) || usableHost(0xC0A8CAFF, 0xFFFFFF00) || !usableHost(0xC0A8CA01, 0xFFFFFF00) {
		t.Fatal("host validation mismatch")
	}
}
