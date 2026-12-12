package nex

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
)

const (
	ResultSuccess        uint32 = 0x00010001
	ResultNotImplemented uint32 = 0x80010002
	ResultAccessDenied   uint32 = 0x80010004
	ResultNotFound       uint32 = 0x80010006
)

const (
	ProtoNATTraversal       uint16 = 0x03
	ProtoAuthentication     uint16 = 0x0A
	ProtoSecureConnection   uint16 = 0x0B
	ProtoNotification       uint16 = 0x0E
	ProtoMatchMakeExtension uint16 = 0x6D
	ProtoRanking            uint16 = 0x70
	ProtoDataStore          uint16 = 0x73
	ProtoUtility            uint16 = 0x6E
)

type RMCRequest struct {
	ProtocolID uint16
	CallID     uint32
	MethodID   uint32
	Params     []byte
}

func ParseRMCRequest(payload []byte) (*RMCRequest, error) {
	if len(payload) < 13 {
		return nil, fmt.Errorf("RMC payload too short (%d)", len(payload))
	}
	size := binary.LittleEndian.Uint32(payload[0:4])
	if int(size)+4 > len(payload) {
		return nil, fmt.Errorf("RMC size mismatch: header=%d len=%d", size, len(payload))
	}
	pos := 4
	protoByte := payload[pos] & 0x7F
	pos++
	var protoID uint16 = uint16(protoByte)
	if protoByte == 0x7F {
		if pos+2 > len(payload) {
			return nil, fmt.Errorf("RMC extended protocol truncated")
		}
		protoID = binary.LittleEndian.Uint16(payload[pos : pos+2])
		pos += 2
	}
	if pos+8 > len(payload) {
		return nil, fmt.Errorf("RMC header truncated")
	}
	callID := binary.LittleEndian.Uint32(payload[pos : pos+4])
	pos += 4
	methodID := binary.LittleEndian.Uint32(payload[pos : pos+4])
	pos += 4

	end := 4 + int(size)
	params := make([]byte, end-pos)
	copy(params, payload[pos:end])

	return &RMCRequest{
		ProtocolID: protoID,
		CallID:     callID,
		MethodID:   methodID,
		Params:     params,
	}, nil
}

func BuildRMCSuccess(protoID uint16, callID, methodID uint32, body []byte) []byte {
	out := NewStreamOut()
	if protoID >= 0x7F {
		out.U8(0x7F)
		out.U16(protoID)
	} else {
		out.U8(uint8(protoID))
	}
	out.U8(1) // Success
	out.U32(callID)
	out.U32(methodID | 0x8000)
	out.Raw(body)

	msg := out.Bytes()
	final := NewStreamOut()
	final.U32(uint32(len(msg)))
	final.Raw(msg)
	return final.Bytes()
}

func BuildRMCError(protoID uint16, callID, errCode uint32) []byte {
	out := NewStreamOut()
	if protoID >= 0x7F {
		out.U8(0x7F)
		out.U16(protoID)
	} else {
		out.U8(uint8(protoID))
	}
	out.U8(0) // Error
	out.U32(errCode)
	out.U32(callID)

	msg := out.Bytes()
	final := NewStreamOut()
	final.U32(uint32(len(msg)))
	final.Raw(msg)
	return final.Bytes()
}

// BuildRMCRequest builds a server-to-client RMC call (e.g. Notification 0x0E or NATTraversal InitiateProbe 0x03).
func BuildRMCRequest(protoID uint16, callID, methodID uint32, body []byte) []byte {
	out := NewStreamOut()
	if protoID >= 0x7F {
		out.U8(0x7F | 0x80)
		out.U16(protoID)
	} else {
		out.U8(uint8(protoID) | 0x80)
	}
	out.U32(callID)
	out.U32(methodID)
	out.Raw(body)

	msg := out.Bytes()
	final := NewStreamOut()
	final.U32(uint32(len(msg)))
	final.Raw(msg)
	return final.Bytes()
}

func HexPreview(b []byte, maxBytes int) string {
	if len(b) > maxBytes {
		return hex.EncodeToString(b[:maxBytes]) + fmt.Sprintf("...(%dB)", len(b))
	}
	return hex.EncodeToString(b)
}
