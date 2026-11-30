package candy

import (
	"encoding/hex"
	"testing"
)

// These byte strings were produced by the original Cacao candy message structs
// packed with github.com/lunixbochs/struc. They pin the wire layout so the Go
// refactor stays compatible with existing Candy clients.
func mustHex(t *testing.T, value string) []byte {
	t.Helper()
	buffer, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return buffer
}

func TestGoldenWireLayouts(t *testing.T) {
	auth := mustHex(t, "00c0a8ca0a000000006553f1000102030000000000000000000000000000000000000000000000000000000000")
	if len(auth) != authMessageLen {
		t.Fatalf("auth length: %d", len(auth))
	}
	message, err := decodeAuth(auth)
	if err != nil || message.IP != 0xC0A8CA0A || message.Timestamp != 1700000000 || message.Hash[0] != 1 || message.Hash[2] != 3 {
		t.Fatalf("auth decode: %+v %v", message, err)
	}

	forward := mustHex(t, "010000000000000000000000000102030405060708")
	messageForward, err := decodeForward(forward)
	if err != nil || messageForward.Src != 0x01020304 || messageForward.Dst != 0x05060708 {
		t.Fatalf("forward decode: %+v %v", messageForward, err)
	}

	peer := mustHex(t, "030000000100000002000000030004")
	messagePeer, err := decodePeer(peer)
	if err != nil || messagePeer.Src != 1 || messagePeer.Dst != 2 || messagePeer.IP != 3 || messagePeer.Port != 4 {
		t.Fatalf("peer decode: %+v %v", messagePeer, err)
	}

	vmac := mustHex(t, "0430303030303030303030303030303131000000006553f1000500000000000000000000000000000000000000000000000000000000000000")
	messageVMac, err := decodeVMac(vmac)
	if err != nil || messageVMac.VMac != "0000000000000011" || messageVMac.Timestamp != 1700000000 || messageVMac.Hash[0] != 5 {
		t.Fatalf("vmac decode: %+v %v", messageVMac, err)
	}

	discovery := mustHex(t, "050000000600000007")
	messageDiscovery, err := decodeDiscovery(discovery)
	if err != nil || messageDiscovery.Src != 6 || messageDiscovery.Dst != 7 {
		t.Fatalf("discovery decode: %+v %v", messageDiscovery, err)
	}

	general := mustHex(t, "ff090a0b0000000b0000000c")
	messageGeneral, err := decodeGeneral(general)
	if err != nil || messageGeneral.Subtype != 9 || messageGeneral.Extra != 0x0A0B || messageGeneral.Src != 11 || messageGeneral.Dst != 12 {
		t.Fatalf("general decode: %+v %v", messageGeneral, err)
	}

	multi := mustHex(t, "07034200000000000000000000000000000000000000000000000000000000000000")
	count, key, err := decodeMulti(multi)
	if err != nil || count != 3 || key[0] != 0x42 || key[1] != 0 {
		t.Fatalf("multi decode: %d %v %v", count, key, err)
	}
}

func TestGoldenDHCPAndRouteEncoding(t *testing.T) {
	dhcp := dhcpMessage{
		Timestamp: 1700000000,
		Hash:      [32]byte{4},
	}
	dhcp.Cidr = cidrField("192.168.202.10", prefixMask(mustPrefix(t, "192.168.202.0/24")))
	expectedDHCP := "02000000006553f1003139322e3136382e3230322e31302f32340000000000000000000000000000000400000000000000000000000000000000000000000000000000000000000000"
	if got := hex.EncodeToString(dhcp.encode()); got != expectedDHCP {
		t.Fatalf("dhcp encoding:\n got %s\nwant %s", got, expectedDHCP)
	}

	route := encodeRoute([]routeEntry{{Dest: 0x0A000000, Mask: 0xFF000000, NextHop: 0xC0A8CA01}, {Dest: 0x0A000000, Mask: 0xFF000000, NextHop: 0xC0A8CA01}})
	expectedRoute := "06020000" + "0a000000ff000000c0a8ca01" + "0a000000ff000000c0a8ca01"
	if got := hex.EncodeToString(route); got != expectedRoute {
		t.Fatalf("route encoding:\n got %s\nwant %s", got, expectedRoute)
	}
}
