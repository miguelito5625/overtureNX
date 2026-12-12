package nex

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"time"
)

// StreamOut writes NEX little-endian binary structures.
type StreamOut struct {
	buf bytes.Buffer
}

func NewStreamOut() *StreamOut { return &StreamOut{} }

func (s *StreamOut) Bytes() []byte { return s.buf.Bytes() }

func (s *StreamOut) U8(v uint8)   { s.buf.WriteByte(v) }
func (s *StreamOut) Bool(v bool)  { if v { s.U8(1) } else { s.U8(0) } }
func (s *StreamOut) U16(v uint16) { _ = binary.Write(&s.buf, binary.LittleEndian, v) }
func (s *StreamOut) U32(v uint32) { _ = binary.Write(&s.buf, binary.LittleEndian, v) }
func (s *StreamOut) S32(v int32)  { _ = binary.Write(&s.buf, binary.LittleEndian, v) }
func (s *StreamOut) U64(v uint64) { _ = binary.Write(&s.buf, binary.LittleEndian, v) }
func (s *StreamOut) Raw(b []byte) { s.buf.Write(b) }

// Buffer writes a 32-bit length-prefixed byte slice.
func (s *StreamOut) Buffer(b []byte) {
	s.U32(uint32(len(b)))
	s.buf.Write(b)
}

// QBuffer writes a 16-bit length-prefixed byte slice.
func (s *StreamOut) QBuffer(b []byte) {
	s.U16(uint16(len(b)))
	s.buf.Write(b)
}

// String writes a NEX null-terminated UTF-8 string prefixed with uint16 length (including NUL).
func (s *StreamOut) String(v string) {
	if v == "" {
		s.U16(1)
		s.U8(0)
		return
	}
	b := append([]byte(v), 0)
	s.U16(uint16(len(b)))
	s.buf.Write(b)
}

// DateTime writes NEX packed 64-bit timestamp.
func (s *StreamOut) DateTime(t time.Time) {
	if t.IsZero() {
		s.U64(0)
		return
	}
	u := t.UTC()
	val := uint64(u.Second()) |
		(uint64(u.Minute()) << 6) |
		(uint64(u.Hour()) << 12) |
		(uint64(u.Day()) << 17) |
		(uint64(u.Month()) << 22) |
		(uint64(u.Year()) << 26)
	s.U64(val)
}

// Structure writes a NEX v4 Structure with header (version byte + uint32 body len).
func (s *StreamOut) Structure(version uint8, writeBody func(body *StreamOut)) {
	inner := NewStreamOut()
	writeBody(inner)
	b := inner.Bytes()
	s.U8(version)
	s.U32(uint32(len(b)))
	s.Raw(b)
}

// StreamIn reads NEX little-endian binary structures.
type StreamIn struct {
	data []byte
	pos  int
}

func NewStreamIn(data []byte) *StreamIn {
	return &StreamIn{data: data}
}

func (s *StreamIn) Remaining() int {
	if s.pos >= len(s.data) {
		return 0
	}
	return len(s.data) - s.pos
}

func (s *StreamIn) ReadBytes(n int) ([]byte, error) {
	if n < 0 || s.pos+n > len(s.data) {
		return nil, io.ErrUnexpectedEOF
	}
	out := make([]byte, n)
	copy(out, s.data[s.pos:s.pos+n])
	s.pos += n
	return out, nil
}

func (s *StreamIn) U8() (uint8, error) {
	b, err := s.ReadBytes(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (s *StreamIn) Bool() (bool, error) {
	v, err := s.U8()
	return v != 0, err
}

func (s *StreamIn) U16() (uint16, error) {
	b, err := s.ReadBytes(2)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint16(b), nil
}

func (s *StreamIn) U32() (uint32, error) {
	b, err := s.ReadBytes(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b), nil
}

func (s *StreamIn) U64() (uint64, error) {
	b, err := s.ReadBytes(8)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(b), nil
}

func (s *StreamIn) Buffer() ([]byte, error) {
	n, err := s.U32()
	if err != nil {
		return nil, err
	}
	if n > 1024*1024 {
		return nil, fmt.Errorf("buffer too large: %d", n)
	}
	return s.ReadBytes(int(n))
}

func (s *StreamIn) String() (string, error) {
	n, err := s.U16()
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", nil
	}
	b, err := s.ReadBytes(int(n))
	if err != nil {
		return "", err
	}
	if len(b) > 0 && b[len(b)-1] == 0 {
		b = b[:len(b)-1]
	}
	return string(b), nil
}

// StructureBody reads a NEX v4 structure header (version + uint32 size) and returns an inner StreamIn.
func (s *StreamIn) StructureBody() (uint8, *StreamIn, error) {
	ver, err := s.U8()
	if err != nil {
		return 0, nil, err
	}
	sz, err := s.U32()
	if err != nil {
		return 0, nil, err
	}
	body, err := s.ReadBytes(int(sz))
	if err != nil {
		return 0, nil, err
	}
	return ver, NewStreamIn(body), nil
}

// ReadAnyData reads a NEX AnyDataHolder (typeName string + uint32 outerLen + uint32 innerLen + payload).
func (s *StreamIn) ReadAnyData() (string, *StreamIn, error) {
	typeName, err := s.String()
	if err != nil {
		return "", nil, err
	}
	if typeName == "" {
		return "", NewStreamIn(nil), nil
	}
	outerLen, err := s.U32()
	if err != nil {
		return typeName, nil, err
	}
	raw, err := s.ReadBytes(int(outerLen))
	if err != nil {
		return typeName, nil, err
	}
	inner := NewStreamIn(raw)
	if inner.Remaining() >= 4 {
		subLen, _ := inner.U32()
		if int(subLen) == inner.Remaining() {
			subBytes, _ := inner.ReadBytes(int(subLen))
			return typeName, NewStreamIn(subBytes), nil
		}
		// Rewind if subLen didn't match
		return typeName, NewStreamIn(raw), nil
	}
	return typeName, inner, nil
}
