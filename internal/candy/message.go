package candy

import (
	"encoding/binary"
	"errors"
	"strings"
)

// Candy wire message types.
const (
	typeAuth      uint8 = 0
	typeForward   uint8 = 1
	typeDHCP      uint8 = 2
	typePeer      uint8 = 3
	typeVMac      uint8 = 4
	typeDiscovery uint8 = 5
	typeRoute     uint8 = 6
	typeMulti     uint8 = 7
	typeJoin      uint8 = 8
	typeGeneral   uint8 = 255
)

const (
	authMessageLen      = 45
	forwardMessageLen   = 21
	dhcpMessageLen      = 73
	peerMessageLen      = 15
	vmacMessageLen      = 57
	discoveryMessageLen = 9
	routeHeaderLen      = 4
	routeEntryLen       = 12
	multiMessageLen     = 34
	generalMessageLen   = 12
	cidrFieldLen        = 32
	vmacFieldLen        = 16
)

var errMalformed = errors.New("malformed candy message")

type authMessage struct {
	IP        uint32
	Timestamp int64
	Hash      [32]byte
}

func decodeAuth(buffer []byte) (authMessage, error) {
	if len(buffer) < authMessageLen {
		return authMessage{}, errMalformed
	}
	var message authMessage
	message.IP = binary.BigEndian.Uint32(buffer[1:5])
	message.Timestamp = int64(binary.BigEndian.Uint64(buffer[5:13]))
	copy(message.Hash[:], buffer[13:45])
	return message, nil
}

type forwardMessage struct {
	Src uint32
	Dst uint32
}

func decodeForward(buffer []byte) (forwardMessage, error) {
	if len(buffer) < forwardMessageLen {
		return forwardMessage{}, errMalformed
	}
	return forwardMessage{
		Src: binary.BigEndian.Uint32(buffer[13:17]),
		Dst: binary.BigEndian.Uint32(buffer[17:21]),
	}, nil
}

type dhcpMessage struct {
	Timestamp int64
	Cidr      [cidrFieldLen]byte
	Hash      [32]byte
}

func decodeDHCP(buffer []byte) (dhcpMessage, error) {
	if len(buffer) < dhcpMessageLen {
		return dhcpMessage{}, errMalformed
	}
	var message dhcpMessage
	message.Timestamp = int64(binary.BigEndian.Uint64(buffer[1:9]))
	copy(message.Cidr[:], buffer[9:41])
	copy(message.Hash[:], buffer[41:73])
	return message, nil
}

func (m dhcpMessage) encode() []byte {
	buffer := make([]byte, dhcpMessageLen)
	buffer[0] = typeDHCP
	binary.BigEndian.PutUint64(buffer[1:9], uint64(m.Timestamp))
	copy(buffer[9:41], m.Cidr[:])
	copy(buffer[41:73], m.Hash[:])
	return buffer
}

type peerMessage struct {
	Src  uint32
	Dst  uint32
	IP   uint32
	Port uint16
}

func decodePeer(buffer []byte) (peerMessage, error) {
	if len(buffer) < peerMessageLen {
		return peerMessage{}, errMalformed
	}
	return peerMessage{
		Src:  binary.BigEndian.Uint32(buffer[1:5]),
		Dst:  binary.BigEndian.Uint32(buffer[5:9]),
		IP:   binary.BigEndian.Uint32(buffer[9:13]),
		Port: binary.BigEndian.Uint16(buffer[13:15]),
	}, nil
}

type vmacMessage struct {
	VMac      string
	Timestamp int64
	Hash      [32]byte
}

func decodeVMac(buffer []byte) (vmacMessage, error) {
	if len(buffer) < vmacMessageLen {
		return vmacMessage{}, errMalformed
	}
	var message vmacMessage
	message.VMac = strings.TrimRight(string(buffer[1:17]), "\x00")
	message.Timestamp = int64(binary.BigEndian.Uint64(buffer[17:25]))
	copy(message.Hash[:], buffer[25:57])
	return message, nil
}

type discoveryMessage struct {
	Src uint32
	Dst uint32
}

func decodeDiscovery(buffer []byte) (discoveryMessage, error) {
	if len(buffer) < discoveryMessageLen {
		return discoveryMessage{}, errMalformed
	}
	return discoveryMessage{
		Src: binary.BigEndian.Uint32(buffer[1:5]),
		Dst: binary.BigEndian.Uint32(buffer[5:9]),
	}, nil
}

type generalMessage struct {
	Subtype uint8
	Extra   uint16
	Src     uint32
	Dst     uint32
}

func decodeGeneral(buffer []byte) (generalMessage, error) {
	if len(buffer) < generalMessageLen {
		return generalMessage{}, errMalformed
	}
	return generalMessage{
		Subtype: buffer[1],
		Extra:   binary.BigEndian.Uint16(buffer[2:4]),
		Src:     binary.BigEndian.Uint32(buffer[4:8]),
		Dst:     binary.BigEndian.Uint32(buffer[8:12]),
	}, nil
}

type routeEntry struct {
	Dest    uint32
	Mask    uint32
	NextHop uint32
}

func encodeRoute(entries []routeEntry) []byte {
	buffer := make([]byte, routeHeaderLen+routeEntryLen*len(entries))
	buffer[0] = typeRoute
	buffer[1] = uint8(len(entries))
	binary.BigEndian.PutUint16(buffer[2:4], 0)
	offset := routeHeaderLen
	for _, entry := range entries {
		binary.BigEndian.PutUint32(buffer[offset:offset+4], entry.Dest)
		binary.BigEndian.PutUint32(buffer[offset+4:offset+8], entry.Mask)
		binary.BigEndian.PutUint32(buffer[offset+8:offset+12], entry.NextHop)
		offset += routeEntryLen
	}
	return buffer
}

func decodeMulti(buffer []byte) (count uint8, key [32]byte, err error) {
	if len(buffer) != multiMessageLen {
		return 0, key, errMalformed
	}
	count = buffer[1]
	copy(key[:], buffer[2:34])
	return count, key, nil
}
