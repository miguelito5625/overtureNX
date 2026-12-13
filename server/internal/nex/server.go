package nex

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/config"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
)

type RMCHandlerFunc func(c *ClientSession, req *RMCRequest) ([]byte, uint32, bool)

type GameServer struct {
	GameName       string
	GameServerID   string
	AccessKey      string
	TitleID        string
	ServerKey      []byte
	PublicHost     string
	Verbose        bool
	Store          *db.Store
	Log            *logging.Logger
	CustomHandlers map[uint16]RMCHandlerFunc

	mu          sync.RWMutex
	clients     map[uint64]*ClientSession // PID -> active secure session
	byConnID    map[uint32]*ClientSession
	authPIDByIP map[string]uint64 // remoteIP -> last authed PID (for ticketless Secure CONNECT)
	nextCID     atomic.Uint32
}

type ClientSession struct {
	Server       *GameServer
	WS           *WSConn
	WriteMu      sync.Mutex
	RemoteAddr   string
	RemoteIP     string
	VirtualPort  uint8 // 1=Auth, 2=Secure
	ClientPort   uint8
	StreamType   uint8
	ConnSig      []byte
	SessionKey   []byte
	PID          uint64
	UserID       int64
	Username     string
	ConnectionID uint32
	StationURLs  []string

	outSeq            atomic.Uint32
	outCallID         atomic.Uint32
	fragBuffer        []byte
	lastTouch         time.Time
	cleanDisconnect   bool
	sessionRegistered bool
}

func NewGameServer(gameName, serverID, accessKey, titleID string, cfg *config.Config, store *db.Store, log *logging.Logger) *GameServer {
	gs := &GameServer{
		GameName:       gameName,
		GameServerID:   strings.ToLower(serverID),
		AccessKey:      accessKey,
		TitleID:        strings.ToLower(titleID),
		ServerKey:      DeriveSwitchPasswordKey("OvertureNX-SecureKey-"+serverID, SwitchSecureServerPID),
		PublicHost:     cfg.Server.PublicHost,
		Verbose:        cfg.Logging.VerboseNEX,
		Store:          store,
		Log:            log,
		CustomHandlers: make(map[uint16]RMCHandlerFunc),
		clients:        make(map[uint64]*ClientSession),
		byConnID:       make(map[uint32]*ClientSession),
		authPIDByIP:    make(map[string]uint64),
	}
	gs.nextCID.Store(100)
	return gs
}

func (gs *GameServer) RegisterProtocol(protoID uint16, fn RMCHandlerFunc) {
	gs.CustomHandlers[protoID] = fn
}

func (gs *GameServer) GetClientByPID(pid uint64) *ClientSession {
	gs.mu.RLock()
	defer gs.mu.RUnlock()
	return gs.clients[pid]
}

func (gs *GameServer) AllSecureClients() []*ClientSession {
	gs.mu.RLock()
	defer gs.mu.RUnlock()
	out := make([]*ClientSession, 0, len(gs.clients))
	for _, c := range gs.clients {
		out = append(out, c)
	}
	return out
}

func (gs *GameServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !IsWSUpgradeRequest(r) {
		gs.Log.Info("NEX", "[%s] HTTP no-WS recibido: %s %s", gs.GameName, r.Method, r.URL.RequestURI())
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, "OvertureNX NEX GameServer (%s / %s)\n", gs.GameName, gs.GameServerID)
		return
	}

	ws, err := UpgradeSwitchWS(w, r)
	if err != nil {
		gs.Log.Error("NEX", "[%s] Error upgrade WebSocket (proto=%q keyLen=%d): %v",
			gs.GameName, r.Header.Get("Sec-WebSocket-Protocol"), len(r.Header.Get("Sec-WebSocket-Key")), err)
		return
	}
	defer ws.Close()

	remoteIP := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		remoteIP = h
	}
	gs.Log.Info("NEX", "[%s] Nueva conexion WebSocket PRUDPLite desde %s (host=%s proto=%q)",
		gs.GameName, r.RemoteAddr, r.Host, r.Header.Get("Sec-WebSocket-Protocol"))

	// Per-WebSocket multiplexed virtual port sessions (1=Auth, 2=Secure)
	sessions := make(map[uint8]*ClientSession)
	readTimedOut := false
	defer func() {
		for _, s := range sessions {
			if s.VirtualPort == 2 && s.PID != 0 {
				gs.mu.Lock()
				if cur, ok := gs.clients[s.PID]; ok && cur == s {
					delete(gs.clients, s.PID)
					delete(gs.byConnID, s.ConnectionID)
				}
				gs.mu.Unlock()
				if s.UserID != 0 {
					remaining := 0
					if s.sessionRegistered {
						remaining = gs.Store.EndGameSession(s.UserID)
					}
					if remaining == 0 {
						if readTimedOut && !s.cleanDisconnect {
							_, _ = gs.Store.UpsertPresence(s.UserID, "OFFLINE", "", "", "{}", 0, "")
						} else {
							_, _ = gs.Store.UpsertPresence(s.UserID, "ONLINE", "", "", "{}", 0, "")
						}
					}
				}
				gs.Log.Info("NEX", "[%s] Sesion Secure cerrada PID=%d (%s) timeout=%v clean=%v",
					gs.GameName, s.PID, s.Username, readTimedOut, s.cleanDisconnect)
			}
		}
	}()

	var recvBuf []byte
	for {
		_ = ws.SetReadDeadline(time.Now().Add(90 * time.Second))
		msg, err := ws.ReadBinary()
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				readTimedOut = true
			}
			if gs.Verbose {
				gs.Log.Debug("NEX", "[%s] WS cerrado %s: %v", gs.GameName, r.RemoteAddr, err)
			}
			return
		}
		recvBuf = append(recvBuf, msg...)
		pkts, rest, err := DecodePRUDPLiteAll(recvBuf)
		if err != nil {
			gs.Log.Warn("NEX", "[%s] Paquete PRUDPLite invalido (%dB): %v hex=%s", gs.GameName, len(recvBuf), err, HexPreview(recvBuf, 48))
			recvBuf = nil
			continue
		}
		recvBuf = rest

		for _, pkt := range pkts {
			sess, ok := sessions[pkt.DstPort]
			if !ok {
				sig := make([]byte, 16)
				_, _ = rand.Read(sig)
				sess = &ClientSession{
					Server:      gs,
					WS:          ws,
					RemoteAddr:  r.RemoteAddr,
					RemoteIP:    remoteIP,
					VirtualPort: pkt.DstPort,
					ClientPort:  pkt.SrcPort,
					StreamType:  pkt.SrcStreamType,
					ConnSig:     sig,
				}
				sessions[pkt.DstPort] = sess
			}
			sess.ClientPort = pkt.SrcPort
			gs.handlePacket(sess, pkt)
		}
	}
}

func (c *ClientSession) SendPacket(pkt *PRUDPLitePacket) error {
	raw := pkt.Encode()
	c.WriteMu.Lock()
	defer c.WriteMu.Unlock()
	return c.WS.WriteBinary(raw)
}

func (c *ClientSession) SendReliableData(payload []byte) error {
	const fragSize = 1300
	if len(payload) <= fragSize {
		seq := uint16(c.outSeq.Add(1))
		// Switch PRUDP-Lite DATA uses Reliable|NeedAck (0x006) WITHOUT FlagHasSize
		// (matching Nextendo's measured wire captures).
		return c.SendPacket(&PRUDPLitePacket{
			SrcStreamType: c.StreamType,
			DstStreamType: c.StreamType,
			SrcPort:       c.VirtualPort,
			DstPort:       c.ClientPort,
			FragmentID:    0,
			Type:          PktTypeDATA,
			Flags:         FlagReliable | FlagNeedAck,
			SeqID:         seq,
			Payload:       payload,
		})
	}
	fragID := uint8(1)
	rest := payload
	for {
		chunk := rest
		if len(chunk) > fragSize {
			chunk = rest[:fragSize]
		} else {
			fragID = 0
		}
		seq := uint16(c.outSeq.Add(1))
		if err := c.SendPacket(&PRUDPLitePacket{
			SrcStreamType: c.StreamType,
			DstStreamType: c.StreamType,
			SrcPort:       c.VirtualPort,
			DstPort:       c.ClientPort,
			FragmentID:    fragID,
			Type:          PktTypeDATA,
			Flags:         FlagReliable | FlagNeedAck,
			SeqID:         seq,
			Payload:       chunk,
		}); err != nil {
			return err
		}
		if fragID == 0 {
			return nil
		}
		rest = rest[fragSize:]
		fragID++
		time.Sleep(15 * time.Millisecond)
	}
}

func (c *ClientSession) SendRMCNotification(protoID uint16, methodID uint32, body []byte) error {
	callID := c.outCallID.Add(1)
	rmc := BuildRMCRequest(protoID, callID, methodID, body)
	return c.SendReliableData(rmc)
}

func (gs *GameServer) handlePacket(c *ClientSession, pkt *PRUDPLitePacket) {
	if gs.Verbose {
		gs.Log.Debug("NEX", "[%s] RX vport=%d %s flags=0x%03x seq=%d frag=%d payLen=%d",
			gs.GameName, pkt.DstPort, pkt.TypeName(), pkt.Flags, pkt.SeqID, pkt.FragmentID, len(pkt.Payload))
	}

	// Ignore pure ACKs from client
	if (pkt.Flags&FlagACK) != 0 || (pkt.Flags&FlagMultiAck) != 0 {
		return
	}

	switch pkt.Type {
	case PktTypeSYN:
		// Echo negotiated PRUDP-Lite minor version (min(5, clientMinor)) with supportedFunc=0
		// matching Nextendo/Switch PRUDP-Lite wire profile.
		clientMinor := pkt.SupportedFuncs & 0xFF
		if clientMinor == 0 || clientMinor > 5 {
			clientMinor = 5
		}
		_ = c.SendPacket(&PRUDPLitePacket{
			SrcStreamType:     pkt.DstStreamType,
			DstStreamType:     pkt.SrcStreamType,
			SrcPort:           pkt.DstPort,
			DstPort:           pkt.SrcPort,
			Type:              PktTypeSYN,
			Flags:             FlagACK | FlagHasSize,
			SeqID:             pkt.SeqID,
			HasSupportedFuncs: true,
			SupportedFuncs:    clientMinor,
			ConnSignature:     c.ConnSig,
		})

	case PktTypeCONNECT:
		if len(pkt.LiteSignature) > 0 {
			expected := ComputeLiteSignature(gs.AccessKey, c.ConnSig)
			if !hmac.Equal(pkt.LiteSignature, expected) {
				gs.Log.Warn("NEX", "[%s] LiteSignature no coincide (accessKey=%s); continuando en modo permisivo para depuracion",
					gs.GameName, gs.AccessKey)
			}
		}

		clientMinor := pkt.SupportedFuncs & 0xFF
		if clientMinor == 0 || clientMinor > 5 {
			clientMinor = 5
		}

		var respPayload []byte
		if c.VirtualPort == 2 {
			if len(pkt.Payload) > 0 {
				// Secure Server CONNECT payload: Buffer(internalTicket) + Buffer(encReqData)
				in := NewStreamIn(pkt.Payload)
				internalTicket, err1 := in.Buffer()
				encReqData, err2 := in.Buffer()
				if err1 == nil && err2 == nil {
					kt, err := ParseInternalTicket(gs.ServerKey, internalTicket)
					if err != nil {
						gs.Log.Error("NEX", "[%s] Error ticket Kerberos Secure CONNECT: %v", gs.GameName, err)
					} else {
						c.SessionKey = kt.SessionKey
						c.PID = kt.SourcePID
						if reqPT, err := DecryptKerberos(kt.SessionKey, encReqData); err == nil && len(reqPT) >= 16 {
							ri := NewStreamIn(reqPT)
							_, _ = ri.U64() // pid
							cid, _ := ri.U32()
							checkVal, _ := ri.U32()
							c.ConnectionID = cid
							out := NewStreamOut()
							checkBuf := make([]byte, 4)
							binary.LittleEndian.PutUint32(checkBuf, checkVal+1)
							out.Buffer(checkBuf)
							respPayload = out.Bytes()
						}
					}
				}
			} else {
				// Ticketless Secure CONNECT: inherit the PID that just authenticated from this IP
				gs.mu.RLock()
				recalledPID := gs.authPIDByIP[c.RemoteIP]
				gs.mu.RUnlock()
				if recalledPID != 0 {
					c.PID = recalledPID
					gs.Log.Info("NEX", "[%s] Secure CONNECT sin ticket desde %s -> heredado PID=%d", gs.GameName, c.RemoteIP, c.PID)
				}
			}
			if c.PID != 0 {
				if u, err := gs.Store.GetUserByNEXPID(c.PID); err == nil {
					c.UserID = u.ID
					c.Username = u.Username
					if !c.sessionRegistered {
						c.sessionRegistered = true
						gs.Store.BeginGameSession(u.ID)
					}
					c.lastTouch = time.Now()
					if gs.TitleID != "" && gs.TitleID != "0000000000000000" {
						_, _ = gs.Store.UpsertPresence(u.ID, "PLAYING", gs.TitleID, gs.TitleID, "{}", 0, "")
					}
				}
				gs.mu.Lock()
				gs.clients[c.PID] = c
				if c.ConnectionID == 0 {
					c.ConnectionID = gs.nextCID.Add(1)
				}
				gs.byConnID[c.ConnectionID] = c
				gs.mu.Unlock()
				gs.Log.Info("NEX", "[%s] Secure Server CONNECT OK PID=%d user=%s cid=%d", gs.GameName, c.PID, c.Username, c.ConnectionID)
			}
		} else {
			gs.Log.Info("NEX", "[%s] Auth Server CONNECT OK desde %s", gs.GameName, c.RemoteAddr)
		}

		_ = c.SendPacket(&PRUDPLitePacket{
			SrcStreamType:     pkt.DstStreamType,
			DstStreamType:     pkt.SrcStreamType,
			SrcPort:           pkt.DstPort,
			DstPort:           pkt.SrcPort,
			Type:              PktTypeCONNECT,
			Flags:             FlagACK | FlagHasSize,
			SeqID:             pkt.SeqID,
			HasSupportedFuncs: true,
			SupportedFuncs:    clientMinor,
			Payload:           respPayload,
		})

	case PktTypePING:
		if c.UserID != 0 && time.Since(c.lastTouch) >= 10*time.Second {
			c.lastTouch = time.Now()
			gs.Store.TouchPresence(c.UserID)
		}
		_ = c.SendPacket(&PRUDPLitePacket{
			SrcStreamType: pkt.DstStreamType,
			DstStreamType: pkt.SrcStreamType,
			SrcPort:       pkt.DstPort,
			DstPort:       pkt.SrcPort,
			Type:          PktTypePING,
			Flags:         FlagACK,
			SeqID:         pkt.SeqID,
		})

	case PktTypeDISCONNECT:
		c.cleanDisconnect = true
		_ = c.SendPacket(&PRUDPLitePacket{
			SrcStreamType: pkt.DstStreamType,
			DstStreamType: pkt.SrcStreamType,
			SrcPort:       pkt.DstPort,
			DstPort:       pkt.SrcPort,
			Type:          PktTypeDISCONNECT,
			Flags:         FlagACK,
			SeqID:         pkt.SeqID,
		})

	case PktTypeDATA:
		if c.UserID != 0 && time.Since(c.lastTouch) >= 10*time.Second {
			c.lastTouch = time.Now()
			gs.Store.TouchPresence(c.UserID)
		}
		// Acknowledge DATA immediately if needed
		if (pkt.Flags & FlagNeedAck) != 0 {
			_ = c.SendPacket(&PRUDPLitePacket{
				SrcStreamType: pkt.DstStreamType,
				DstStreamType: pkt.SrcStreamType,
				SrcPort:       pkt.DstPort,
				DstPort:       pkt.SrcPort,
				FragmentID:    pkt.FragmentID,
				Type:          PktTypeDATA,
				Flags:         FlagACK,
				SeqID:         pkt.SeqID,
			})
		}
		// Fragment reassembly (FragmentID == 0 marks final fragment)
		c.fragBuffer = append(c.fragBuffer, pkt.Payload...)
		if pkt.FragmentID != 0 {
			return
		}
		fullPayload := c.fragBuffer
		c.fragBuffer = nil
		if len(fullPayload) == 0 {
			return
		}
		gs.dispatchRMC(c, fullPayload)

	default:
		// ACK custom/keepalive packet types (e.g. Pia type-8 keepalive on SSBU)
		if c.UserID != 0 && time.Since(c.lastTouch) >= 10*time.Second {
			c.lastTouch = time.Now()
			gs.Store.TouchPresence(c.UserID)
		}
		if (pkt.Flags & FlagNeedAck) != 0 {
			_ = c.SendPacket(&PRUDPLitePacket{
				SrcStreamType: pkt.DstStreamType,
				DstStreamType: pkt.SrcStreamType,
				SrcPort:       pkt.DstPort,
				DstPort:       pkt.SrcPort,
				FragmentID:    pkt.FragmentID,
				Type:          pkt.Type,
				Flags:         FlagACK,
				SeqID:         pkt.SeqID,
			})
		}
	}
}

func (gs *GameServer) dispatchRMC(c *ClientSession, payload []byte) {
	req, err := ParseRMCRequest(payload)
	if err != nil {
		gs.Log.Warn("NEX", "[%s] RMC invalido: %v hex=%s", gs.GameName, err, HexPreview(payload, 64))
		return
	}
	gs.Log.Info("NEX", "[%s] RMC vport=%d PID=%d proto=0x%02X method=0x%02X call=%d params=%dB",
		gs.GameName, c.VirtualPort, c.PID, req.ProtocolID, req.MethodID, req.CallID, len(req.Params))

	// 1. Custom game-specific protocol handlers first
	if fn, ok := gs.CustomHandlers[req.ProtocolID]; ok {
		respBody, errCode, handled := fn(c, req)
		if handled {
			if errCode != 0 && errCode != ResultSuccess {
				_ = c.SendReliableData(BuildRMCError(req.ProtocolID, req.CallID, errCode))
			} else if req.ProtocolID != ProtoNotification {
				_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, respBody))
			}
			return
		}
	}

	// 2. Core NEX protocols (Authentication 0x0A, SecureConnection 0x0B, NATTraversal 0x03)
	switch req.ProtocolID {
	case ProtoAuthentication:
		gs.handleAuthProtocol(c, req)
	case ProtoSecureConnection:
		gs.handleSecureProtocol(c, req)
	case ProtoNATTraversal:
		gs.handleNATTraversalProtocol(c, req)
	case ProtoNotification:
		// Notifications do not expect a response
		gs.Log.Info("NEX", "[%s] Notification recibida method=0x%02X", gs.GameName, req.MethodID)
	case ProtoUtility:
		gs.handleUtilityProtocol(c, req)
	case ProtoRanking:
		gs.handleRankingProtocol(c, req)
	case ProtoDataStore:
		gs.Log.Warn("NEX", "[%s] [NEX STUB] proto=0x%02X method=0x%02X call=%d params=%s -> devolviendo OK vacio",
			gs.GameName, req.ProtocolID, req.MethodID, req.CallID, HexPreview(req.Params, 64))
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, nil))
	default:
		gs.Log.Warn("NEX", "[%s] [NEX UNIMPLEMENTED] proto=0x%02X method=0x%02X call=%d params=%s",
			gs.GameName, req.ProtocolID, req.MethodID, req.CallID, HexPreview(req.Params, 96))
		_ = c.SendReliableData(BuildRMCError(req.ProtocolID, req.CallID, ResultNotImplemented))
	}
}

func (gs *GameServer) handleUtilityProtocol(c *ClientSession, req *RMCRequest) {
	const nexUniqueIDPasswordSalt uint64 = 0x4e45585f50574421
	switch req.MethodID {
	case 0x01: // AcquireNexUniqueID
		out := NewStreamOut()
		out.U64(c.PID)
		gs.Log.Info("NEX", "[%s] Utility AcquireNexUniqueID PID=%d", gs.GameName, c.PID)
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))
	case 0x02: // AcquireNexUniqueIDWithPassword
		out := NewStreamOut()
		out.Structure(0, func(b *StreamOut) {
			b.U64(c.PID)
			b.U64(c.PID ^ nexUniqueIDPasswordSalt)
		})
		gs.Log.Info("NEX", "[%s] Utility AcquireNexUniqueIDWithPassword PID=%d", gs.GameName, c.PID)
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))
	case 0x07, 0x08: // GetIntegerSettings / GetStringSettings
		out := NewStreamOut()
		out.U32(0) // empty map
		gs.Log.Info("NEX", "[%s] Utility GetSettings(0x%02X) PID=%d -> empty map", gs.GameName, req.MethodID, c.PID)
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))
	default:
		gs.Log.Warn("NEX", "[%s] [NEX UNIMPLEMENTED] Utility method=0x%02X call=%d params=%s",
			gs.GameName, req.MethodID, req.CallID, HexPreview(req.Params, 64))
		_ = c.SendReliableData(BuildRMCError(req.ProtocolID, req.CallID, ResultNotImplemented))
	}
}

func (gs *GameServer) handleRankingProtocol(c *ClientSession, req *RMCRequest) {
	switch req.MethodID {
	case 0x04: // UploadCommonData
		gs.Log.Info("NEX", "[%s] Ranking UploadCommonData PID=%d OK", gs.GameName, c.PID)
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, nil))
	case 0x12, 0x16: // MK8D GetCompetitionInfo / Worldwide startup
		out := NewStreamOut()
		out.U32(0) // empty list
		gs.Log.Info("NEX", "[%s] Ranking method=0x%02X PID=%d -> empty list", gs.GameName, req.MethodID, c.PID)
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))
	default:
		gs.Log.Warn("NEX", "[%s] [NEX UNIMPLEMENTED] Ranking method=0x%02X call=%d params=%s",
			gs.GameName, req.MethodID, req.CallID, HexPreview(req.Params, 64))
		_ = c.SendReliableData(BuildRMCError(req.ProtocolID, req.CallID, ResultNotImplemented))
	}
}

func (gs *GameServer) resolvePIDFromAuth(username, idToken string) (uint64, *db.User) {
	if idToken != "" {
		if claims, err := certs.ParseJWTClaims(idToken); err == nil {
			if sub, ok := claims["sub"].(string); ok && sub != "" {
				if u, err := gs.Store.GetUserByBAASID(sub); err == nil {
					return u.NEXPID, u
				}
			}
		}
	}
	if pid, err := strconv.ParseUint(strings.TrimSpace(username), 10, 64); err == nil && pid > 0 {
		// Real Switch sends 64-bit BAAS user ID formatted as decimal string (may have MSB set)
		if u, err := gs.Store.GetUserByBAASID(fmt.Sprintf("%016x", pid)); err == nil {
			return u.NEXPID, u
		}
		if u, err := gs.Store.GetUserByNEXPID(pid); err == nil {
			return u.NEXPID, u
		}
		if u, err := gs.Store.GetUserByNEXPID(pid & 0x7FFFFFFFFFFFFFFF); err == nil {
			return u.NEXPID, u
		}
		return pid, nil
	}
	if u, err := gs.Store.GetUserByBAASID(username); err == nil {
		return u.NEXPID, u
	}
	if u, err := gs.Store.GetUserByLogin(username); err == nil {
		return u.NEXPID, u
	}
	return 1000001, nil
}

func (gs *GameServer) secureStationURL() string {
	return fmt.Sprintf("prudp:/address=%s;port=443;CID=1;PID=%d;sid=2;stream=10;type=2",
		gs.PublicHost, SwitchSecureServerPID)
}

func (gs *GameServer) rememberAuthPID(remoteIP string, pid uint64, u *db.User) {
	if remoteIP != "" && pid != 0 {
		gs.mu.Lock()
		gs.authPIDByIP[remoteIP] = pid
		gs.mu.Unlock()
	}
	if u != nil && gs.TitleID != "" && gs.TitleID != "0000000000000000" {
		_, _ = gs.Store.UpsertPresence(u.ID, "PLAYING", gs.TitleID, gs.TitleID, "{}", 0, "")
	}
}

func (gs *GameServer) handleAuthProtocol(c *ClientSession, req *RMCRequest) {
	in := NewStreamIn(req.Params)
	switch req.MethodID {
	case 1, 2: // ValidateAndRequestTicket / ValidateAndRequestTicketWithCustomData (LoginEx)
		username, _ := in.String()
		var idToken string
		if req.MethodID == 2 && in.Remaining() > 0 {
			_, anyIn, err := in.ReadAnyData()
			if err == nil && anyIn.Remaining() > 0 {
				// AuthenticationInfo (NEX v4 structure: version+len -> token string)
				if _, body, err := anyIn.StructureBody(); err == nil {
					idToken, _ = body.String()
				}
			}
		}
		pid, u := gs.resolvePIDFromAuth(username, idToken)
		gs.rememberAuthPID(c.RemoteIP, pid, u)
		ticket, sourceKeyHex, _, err := BuildSwitchTicket(gs.ServerKey, pid, SwitchSecureServerPID)
		if err != nil {
			_ = c.SendReliableData(BuildRMCError(req.ProtocolID, req.CallID, ResultAccessDenied))
			return
		}
		out := NewStreamOut()
		out.U32(ResultSuccess)
		out.U64(pid)
		out.Buffer(ticket)
		// RVConnectionData Structure
		out.Structure(1, func(b *StreamOut) {
			b.String(gs.secureStationURL())
			b.U32(0) // special_protocols empty list
			b.String("prudp:/")
			b.DateTime(time.Now().UTC())
		})
		out.String(fmt.Sprintf("OvertureNX-%s", gs.GameServerID))
		if req.MethodID == 2 {
			out.String(sourceKeyHex)
		}
		uname := username
		if u != nil {
			uname = u.Username
		}
		gs.Log.Info("NEX", "[%s] Auth method=%d OK user=%s PID=%d -> secure=%s", gs.GameName, req.MethodID, uname, pid, gs.secureStationURL())
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))

	case 3: // RequestTicket(source, target)
		srcPID, _ := in.U64()
		dstPID, _ := in.U64()
		if dstPID == 0 {
			dstPID = SwitchSecureServerPID
		}
		ticket, sourceKeyHex, _, err := BuildSwitchTicket(gs.ServerKey, srcPID, dstPID)
		if err != nil {
			_ = c.SendReliableData(BuildRMCError(req.ProtocolID, req.CallID, ResultAccessDenied))
			return
		}
		out := NewStreamOut()
		out.U32(ResultSuccess)
		out.Buffer(ticket)
		out.String(sourceKeyHex)
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))

	case 4: // GetPID(username)
		username, _ := in.String()
		pid, _ := gs.resolvePIDFromAuth(username, "")
		out := NewStreamOut()
		out.U64(pid)
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))

	case 5: // GetName(pid)
		pid, _ := in.U64()
		name := fmt.Sprintf("%d", pid)
		if u, err := gs.Store.GetUserByNEXPID(pid); err == nil {
			name = u.Nickname
		}
		out := NewStreamOut()
		out.String(name)
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))

	case 6: // ValidateAndRequestTicketWithParam (NEX 4.4+)
		var username, idToken string
		if _, body, err := in.StructureBody(); err == nil {
			_, _ = body.U32() // platform
			username, _ = body.String()
			if _, anyIn, err := body.ReadAnyData(); err == nil && anyIn.Remaining() > 0 {
				if _, authBody, err := anyIn.StructureBody(); err == nil {
					idToken, _ = authBody.String()
				}
			}
		}
		pid, u := gs.resolvePIDFromAuth(username, idToken)
		gs.rememberAuthPID(c.RemoteIP, pid, u)
		ticket, sourceKeyHex, _, err := BuildSwitchTicket(gs.ServerKey, pid, SwitchSecureServerPID)
		if err != nil {
			_ = c.SendReliableData(BuildRMCError(req.ProtocolID, req.CallID, ResultAccessDenied))
			return
		}
		out := NewStreamOut()
		out.Structure(1, func(b *StreamOut) {
			b.U64(pid)
			b.Buffer(ticket)
			b.String(gs.secureStationURL())
			b.DateTime(time.Now().UTC())
			b.String(fmt.Sprintf("OvertureNX-%s", gs.GameServerID))
			b.String(sourceKeyHex)
		})
		uname := username
		if u != nil {
			uname = u.Username
		}
		gs.Log.Info("NEX", "[%s] Auth ValidateAndRequestTicketWithParam OK user=%s PID=%d", gs.GameName, uname, pid)
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))

	default:
		gs.Log.Warn("NEX", "[%s] [NEX UNIMPLEMENTED] Auth method=0x%02X", gs.GameName, req.MethodID)
		_ = c.SendReliableData(BuildRMCError(req.ProtocolID, req.CallID, ResultNotImplemented))
	}
}

func (gs *GameServer) handleSecureProtocol(c *ClientSession, req *RMCRequest) {
	in := NewStreamIn(req.Params)
	switch req.MethodID {
	case 1, 4: // Register / RegisterEx
		cnt, _ := in.U32()
		urls := make([]string, 0, cnt)
		for i := uint32(0); i < cnt; i++ {
			if u, err := in.String(); err == nil {
				urls = append(urls, u)
			}
		}
		c.StationURLs = urls
		if c.ConnectionID == 0 {
			c.ConnectionID = gs.nextCID.Add(1)
		}
		pubURL := fmt.Sprintf("prudp:/address=%s;port=59000;CID=%d;PID=%d;sid=1;type=2",
			c.RemoteIP, c.ConnectionID, c.PID)
		if len(urls) > 0 {
			pubURL = urls[0]
		}
		out := NewStreamOut()
		out.U32(ResultSuccess)
		out.U32(c.ConnectionID)
		out.String(pubURL)
		gs.Log.Info("NEX", "[%s] Secure Register(method=%d) PID=%d cid=%d urls=%v", gs.GameName, req.MethodID, c.PID, c.ConnectionID, urls)
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))

	case 2: // RequestConnectionData(cid, pid)
		_, _ = in.U32()
		targetPID, _ := in.U64()
		target := gs.GetClientByPID(targetPID)
		out := NewStreamOut()
		if target == nil {
			out.Bool(false)
			out.U32(0)
		} else {
			out.Bool(true)
			out.U32(uint32(len(target.StationURLs)))
			for _, u := range target.StationURLs {
				out.Structure(0, func(b *StreamOut) {
					b.String(u)
					b.U32(target.ConnectionID)
				})
			}
		}
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))

	case 3: // RequestURLs(cid, pid)
		_, _ = in.U32()
		targetPID, _ := in.U64()
		target := gs.GetClientByPID(targetPID)
		out := NewStreamOut()
		if target == nil {
			out.Bool(false)
			out.U32(0)
		} else {
			out.Bool(true)
			out.U32(uint32(len(target.StationURLs)))
			for _, u := range target.StationURLs {
				out.String(u)
			}
		}
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, out.Bytes()))

	case 5: // TestConnectivity
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, nil))

	case 6: // UpdateURLs
		cnt, _ := in.U32()
		urls := make([]string, 0, cnt)
		for i := uint32(0); i < cnt; i++ {
			if u, err := in.String(); err == nil {
				urls = append(urls, u)
			}
		}
		c.StationURLs = urls
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, nil))

	case 7, 8: // ReplaceURL / SendReport
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, nil))

	default:
		gs.Log.Warn("NEX", "[%s] [NEX UNIMPLEMENTED] SecureConnection method=0x%02X", gs.GameName, req.MethodID)
		_ = c.SendReliableData(BuildRMCError(req.ProtocolID, req.CallID, ResultNotImplemented))
	}
}

func (gs *GameServer) handleNATTraversalProtocol(c *ClientSession, req *RMCRequest) {
	in := NewStreamIn(req.Params)
	switch req.MethodID {
	case 1, 3: // RequestProbeInitiation / RequestProbeInitiationExt
		cnt, _ := in.U32()
		targets := make([]string, 0, cnt)
		for i := uint32(0); i < cnt; i++ {
			if u, err := in.String(); err == nil {
				targets = append(targets, u)
			}
		}
		gs.Log.Info("NEX", "[%s] NATTraversal ProbeInitiation de PID=%d hacia %v", gs.GameName, c.PID, targets)

		// Notify target peers to initiate PIA UDP hole-punching back to requester
		if len(c.StationURLs) > 0 {
			for _, peer := range gs.AllSecureClients() {
				if peer.PID == c.PID {
					continue
				}
				probeBody := NewStreamOut()
				probeBody.String(c.StationURLs[0])
				_ = peer.SendRMCNotification(ProtoNATTraversal, 2, probeBody.Bytes())
			}
		}
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, nil))

	case 4, 5: // ReportNATTraversalResult / ReportNATProperties
		gs.Log.Info("NEX", "[%s] NATTraversal Report method=0x%02X PID=%d", gs.GameName, req.MethodID, c.PID)
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, nil))

	default:
		gs.Log.Warn("NEX", "[%s] [NEX UNIMPLEMENTED] NATTraversal method=0x%02X params=%s",
			gs.GameName, req.MethodID, HexPreview(req.Params, 48))
		_ = c.SendReliableData(BuildRMCSuccess(req.ProtocolID, req.CallID, req.MethodID, nil))
	}
}
