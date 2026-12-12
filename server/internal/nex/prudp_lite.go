package nex

import (
	"crypto/hmac"
	"crypto/md5"
	"encoding/binary"
	"fmt"
)

const (
	PRUDPLiteMagic byte = 0x80

	PktTypeSYN        uint16 = 0
	PktTypeCONNECT    uint16 = 1
	PktTypeDATA       uint16 = 2
	PktTypeDISCONNECT uint16 = 3
	PktTypePING       uint16 = 4

	FlagACK      uint16 = 0x001
	FlagReliable uint16 = 0x002
	FlagNeedAck  uint16 = 0x004
	FlagHasSize  uint16 = 0x008
	FlagMultiAck uint16 = 0x200

	OptSupportedFunctions  uint8 = 0x00
	OptConnectionSignature uint8 = 0x01
	OptLiteSignature       uint8 = 0x80
)

type PRUDPLitePacket struct {
	SrcStreamType uint8
	DstStreamType uint8
	SrcPort       uint8
	DstPort       uint8
	FragmentID    uint8
	Type          uint16
	Flags         uint16
	SeqID         uint16

	HasSupportedFuncs bool
	SupportedFuncs    uint32
	ConnSignature     []byte
	LiteSignature     []byte

	Payload []byte
}

func ParsePRUDPLite(raw []byte) (*PRUDPLitePacket, error) {
	if len(raw) < 12 {
		return nil, fmt.Errorf("PRUDPLite packet too short (%d)", len(raw))
	}
	if raw[0] != PRUDPLiteMagic {
		return nil, fmt.Errorf("unexpected PRUDPLite magic: 0x%02x", raw[0])
	}
	optLen := int(raw[1])
	payLen := int(binary.LittleEndian.Uint16(raw[2:4]))
	if 12+optLen+payLen > len(raw) {
		return nil, fmt.Errorf("PRUDPLite truncated: opt=%d pay=%d total=%d", optLen, payLen, len(raw))
	}

	typeFlags := binary.LittleEndian.Uint16(raw[8:10])
	pkt := &PRUDPLitePacket{
		SrcStreamType: raw[4] >> 4,
		DstStreamType: raw[4] & 0x0F,
		SrcPort:       raw[5],
		DstPort:       raw[6],
		FragmentID:    raw[7],
		Type:          typeFlags & 0x0F,
		Flags:         typeFlags >> 4,
		SeqID:         binary.LittleEndian.Uint16(raw[10:12]),
	}

	// Parse TLV options
	opts := raw[12 : 12+optLen]
	for pos := 0; pos+2 <= len(opts); {
		oid := opts[pos]
		olen := int(opts[pos+1])
		pos += 2
		if pos+olen > len(opts) {
			break
		}
		val := opts[pos : pos+olen]
		pos += olen
		switch oid {
		case OptSupportedFunctions:
			if olen == 4 {
				pkt.HasSupportedFuncs = true
				pkt.SupportedFuncs = binary.LittleEndian.Uint32(val)
			}
		case OptConnectionSignature:
			pkt.ConnSignature = append([]byte(nil), val...)
		case OptLiteSignature:
			pkt.LiteSignature = append([]byte(nil), val...)
		}
	}

	pkt.Payload = append([]byte(nil), raw[12+optLen:12+optLen+payLen]...)
	return pkt, nil
}

// DecodePRUDPLiteAll decodes 0+ concatenated PRUDP-Lite packets from buf,
// returning the decoded packets and any trailing incomplete bytes.
func DecodePRUDPLiteAll(buf []byte) ([]*PRUDPLitePacket, []byte, error) {
	var out []*PRUDPLitePacket
	for len(buf) >= 12 {
		if buf[0] != PRUDPLiteMagic {
			return out, buf, fmt.Errorf("unexpected PRUDPLite magic: 0x%02x", buf[0])
		}
		optLen := int(buf[1])
		payLen := int(binary.LittleEndian.Uint16(buf[2:4]))
		total := 12 + optLen + payLen
		if len(buf) < total {
			break
		}
		pkt, err := ParsePRUDPLite(buf[:total])
		if err != nil {
			return out, buf, err
		}
		out = append(out, pkt)
		buf = buf[total:]
	}
	return out, buf, nil
}

func (p *PRUDPLitePacket) Encode() []byte {
	optBuf := NewStreamOut()
	if p.HasSupportedFuncs {
		optBuf.U8(OptSupportedFunctions)
		optBuf.U8(4)
		optBuf.U32(p.SupportedFuncs)
	}
	if len(p.ConnSignature) > 0 {
		optBuf.U8(OptConnectionSignature)
		optBuf.U8(uint8(len(p.ConnSignature)))
		optBuf.Raw(p.ConnSignature)
	}
	if len(p.LiteSignature) > 0 {
		optBuf.U8(OptLiteSignature)
		optBuf.U8(uint8(len(p.LiteSignature)))
		optBuf.Raw(p.LiteSignature)
	}
	opts := optBuf.Bytes()

	out := make([]byte, 12+len(opts)+len(p.Payload))
	out[0] = PRUDPLiteMagic
	out[1] = uint8(len(opts))
	binary.LittleEndian.PutUint16(out[2:4], uint16(len(p.Payload)))
	out[4] = (p.SrcStreamType << 4) | (p.DstStreamType & 0x0F)
	out[5] = p.SrcPort
	out[6] = p.DstPort
	out[7] = p.FragmentID
	binary.LittleEndian.PutUint16(out[8:10], (p.Flags<<4)|(p.Type&0x0F))
	binary.LittleEndian.PutUint16(out[10:12], p.SeqID)
	copy(out[12:], opts)
	copy(out[12+len(opts):], p.Payload)
	return out
}

// ComputeLiteSignature computes HMAC-MD5(MD5(accessKey), MD5(accessKey) || serverConnSig).
func ComputeLiteSignature(accessKey string, serverConnSig []byte) []byte {
	akHash := md5.Sum([]byte(accessKey))
	mac := hmac.New(md5.New, akHash[:])
	mac.Write(akHash[:])
	mac.Write(serverConnSig)
	return mac.Sum(nil)
}

func (p *PRUDPLitePacket) TypeName() string {
	switch p.Type {
	case PktTypeSYN:
		return "SYN"
	case PktTypeCONNECT:
		return "CONNECT"
	case PktTypeDATA:
		return "DATA"
	case PktTypeDISCONNECT:
		return "DISCONNECT"
	case PktTypePING:
		return "PING"
	default:
		return fmt.Sprintf("TYPE(%d)", p.Type)
	}
}
