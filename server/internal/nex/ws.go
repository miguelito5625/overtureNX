package nex

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// WSConn is a lightweight, permissive RFC 6455 WebSocket connection tailored for
// Nintendo Switch NEX (PRUDP-Lite) clients, which send a "NEX" subprotocol and
// occasionally non-standard Sec-WebSocket-Key lengths that strict validators reject.
type WSConn struct {
	conn net.Conn
	br   *bufio.Reader
	bw   *bufio.Writer
	wmu  sync.Mutex
}

func IsWSUpgradeRequest(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return true
	}
	if r.Header.Get("Sec-WebSocket-Key") != "" {
		return true
	}
	return false
}

// UpgradeSwitchWS performs a permissive RFC 6455 HTTP/1.1 101 WebSocket handshake.
func UpgradeSwitchWS(w http.ResponseWriter, r *http.Request) (*WSConn, error) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, fmt.Errorf("response writer does not implement http.Hijacker")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, fmt.Errorf("missing Sec-WebSocket-Key")
	}
	h := sha1.New()
	_, _ = h.Write([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(h.Sum(nil))

	// Negotiate subprotocol if client offered one (e.g. "NEX")
	proto := ""
	if rawProto := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Protocol")); rawProto != "" {
		parts := strings.Split(rawProto, ",")
		proto = strings.TrimSpace(parts[0])
	}

	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}

	var resp strings.Builder
	resp.WriteString("HTTP/1.1 101 Switching Protocols\r\n")
	resp.WriteString("Upgrade: websocket\r\n")
	resp.WriteString("Connection: Upgrade\r\n")
	resp.WriteString("Sec-WebSocket-Accept: " + accept + "\r\n")
	if proto != "" {
		resp.WriteString("Sec-WebSocket-Protocol: " + proto + "\r\n")
	}
	resp.WriteString("\r\n")

	if _, err := rw.WriteString(resp.String()); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		_ = conn.Close()
		return nil, err
	}

	return &WSConn{
		conn: conn,
		br:   rw.Reader,
		bw:   rw.Writer,
	}, nil
}

func (w *WSConn) Close() error {
	return w.conn.Close()
}

func (w *WSConn) SetReadDeadline(t time.Time) error {
	return w.conn.SetReadDeadline(t)
}

func (w *WSConn) RemoteAddr() string {
	return w.conn.RemoteAddr().String()
}

// ReadBinary reads the next complete binary (or text) WebSocket message,
// automatically answering Ping frames and handling Close frames.
func (w *WSConn) ReadBinary() ([]byte, error) {
	var assembled []byte
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(w.br, hdr[:]); err != nil {
			return nil, err
		}
		fin := (hdr[0] & 0x80) != 0
		opcode := hdr[0] & 0x0F
		masked := (hdr[1] & 0x80) != 0
		payLen := uint64(hdr[1] & 0x7F)

		switch payLen {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(w.br, ext[:]); err != nil {
				return nil, err
			}
			payLen = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(w.br, ext[:]); err != nil {
				return nil, err
			}
			payLen = binary.BigEndian.Uint64(ext[:])
		}
		if payLen > 4*1024*1024 {
			return nil, fmt.Errorf("websocket frame too large: %d", payLen)
		}

		var maskKey [4]byte
		if masked {
			if _, err := io.ReadFull(w.br, maskKey[:]); err != nil {
				return nil, err
			}
		}

		payload := make([]byte, payLen)
		if payLen > 0 {
			if _, err := io.ReadFull(w.br, payload); err != nil {
				return nil, err
			}
			if masked {
				for i := range payload {
					payload[i] ^= maskKey[i&3]
				}
			}
		}

		switch opcode {
		case 0x8: // Close
			_ = w.writeFrame(0x8, nil)
			return nil, io.EOF
		case 0x9: // Ping -> Pong
			_ = w.writeFrame(0xA, payload)
			continue
		case 0xA: // Pong
			continue
		case 0x0, 0x1, 0x2: // Continuation, Text, Binary
			assembled = append(assembled, payload...)
			if fin {
				return assembled, nil
			}
		default:
			return nil, errors.New("unsupported websocket opcode")
		}
	}
}

func (w *WSConn) WriteBinary(payload []byte) error {
	return w.writeFrame(0x2, payload)
}

func (w *WSConn) writeFrame(opcode byte, payload []byte) error {
	w.wmu.Lock()
	defer w.wmu.Unlock()

	var hdr [10]byte
	hdr[0] = 0x80 | (opcode & 0x0F)
	n := len(payload)
	hdrLen := 2
	switch {
	case n < 126:
		hdr[1] = byte(n)
	case n <= 65535:
		hdr[1] = 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hdrLen = 4
	default:
		hdr[1] = 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hdrLen = 10
	}
	if _, err := w.bw.Write(hdr[:hdrLen]); err != nil {
		return err
	}
	if n > 0 {
		if _, err := w.bw.Write(payload); err != nil {
			return err
		}
	}
	return w.bw.Flush()
}
