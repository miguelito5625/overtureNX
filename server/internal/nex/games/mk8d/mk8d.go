package mk8d

import (
	"fmt"
	"sync"
	"sync/atomic"

	"overture-nx/server/internal/config"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
	"overture-nx/server/internal/nex"
)

const (
	GameServerID = "2b309e01"
	AccessKey    = "09c1c475"
	TitleID      = "0100152000022000"
)

type Gathering struct {
	ID           uint32
	HostPID      uint64
	HostName     string
	Participants map[uint64]bool
	RawBlob      []byte
	Open         bool
}

type Module struct {
	Server *nex.GameServer

	mu         sync.RWMutex
	gatherings map[uint32]*Gathering
	nextGID    atomic.Uint32
}

func New(cfg *config.Config, store *db.Store, log *logging.Logger) *Module {
	gs := nex.NewGameServer("MK8D", GameServerID, AccessKey, TitleID, cfg, store, log)
	m := &Module{
		Server:     gs,
		gatherings: make(map[uint32]*Gathering),
	}
	m.nextGID.Store(1000)

	gs.RegisterProtocol(nex.ProtoMatchMakeExtension, m.handleMatchMake)
	return m
}

func (m *Module) handleMatchMake(c *nex.ClientSession, req *nex.RMCRequest) ([]byte, uint32, bool) {
	in := nex.NewStreamIn(req.Params)
	m.Server.Log.Info("MK8D", "MatchMakeExtension (0x6D) method=0x%02X PID=%d (%s) params=%dB",
		req.MethodID, c.PID, c.Username, len(req.Params))

	switch req.MethodID {
	case 0x06, 0x07, 0x29: // CreateMatchmakeSession / CreateMatchmakeSessionWithParam / AutoMatchmakeWithParam
		gid := m.nextGID.Add(1)
		g := &Gathering{
			ID:           gid,
			HostPID:      c.PID,
			HostName:     c.Username,
			Participants: map[uint64]bool{c.PID: true},
			RawBlob:      append([]byte(nil), req.Params...),
			Open:         true,
		}
		m.mu.Lock()
		m.gatherings[gid] = g
		m.mu.Unlock()

		if c.UserID != 0 {
			m.Server.Store.SetUserRoom(c.UserID, gid, "MK8D Sala de Amigos (1 jugador)")
		}
		m.Server.Log.Info("MK8D", "Sala creada #%d por PID=%d (%s)", gid, c.PID, c.Username)

		out := nex.NewStreamOut()
		out.U32(gid)
		// Session key (16 bytes) for methods returning (gid, session_key)
		if req.MethodID == 0x29 {
			out.Buffer(make([]byte, 16))
		}
		return out.Bytes(), nex.ResultSuccess, true

	case 0x08, 0x09: // JoinMatchmakeSession / JoinMatchmakeSessionEx
		gid, _ := in.U32()
		m.mu.Lock()
		g, ok := m.gatherings[gid]
		if ok {
			g.Participants[c.PID] = true
		}
		m.mu.Unlock()
		if !ok {
			m.Server.Log.Warn("MK8D", "Join sala #%d no encontrada (PID=%d)", gid, c.PID)
			return nil, nex.ResultNotFound, true
		}
		if c.UserID != 0 {
			m.Server.Store.SetUserRoom(c.UserID, gid, fmt.Sprintf("MK8D Sala de Amigos (%d jugadores)", len(g.Participants)))
		}
		m.notifyRoomEvent(g, 3, c.PID) // Event 3 = Participation / Player joined
		m.Server.Log.Info("MK8D", "PID=%d (%s) se unio a sala #%d (total=%d)", c.PID, c.Username, gid, len(g.Participants))

		out := nex.NewStreamOut()
		out.Buffer(make([]byte, 16)) // session key
		return out.Bytes(), nex.ResultSuccess, true

	case 0x04, 0x05, 0x16, 0x1E: // BrowseMatchmakeSession / BrowseMatchmakeSessionNoHolder / GetPlayingSession / GetSimplePlayingSession
		m.mu.RLock()
		list := make([]*Gathering, 0, len(m.gatherings))
		for _, g := range m.gatherings {
			if g.Open {
				list = append(list, g)
			}
		}
		m.mu.RUnlock()

		out := nex.NewStreamOut()
		out.U32(uint32(len(list)))
		for _, g := range list {
			// Minimal Gathering / SimplePlayingSession entry
			out.Structure(0, func(b *nex.StreamOut) {
				b.U32(g.ID)
				b.U64(g.HostPID)
				b.U16(uint16(len(g.Participants)))
				b.U16(12) // max 12 racers in MK8D
			})
		}
		m.Server.Log.Info("MK8D", "Listadas %d salas activas para PID=%d", len(list), c.PID)
		return out.Bytes(), nex.ResultSuccess, true

	case 0x0B, 0x0C: // UpdateMatchmakeSession / ModifyCurrentGameAttribute
		m.Server.Log.Info("MK8D", "Actualizacion de sala (method=0x%02X) por PID=%d", req.MethodID, c.PID)
		return nil, nex.ResultSuccess, true

	case 0x01, 0x02, 0x03: // CloseParticipation / OpenParticipation / DeleteGathering
		gid, _ := in.U32()
		m.mu.Lock()
		if g, ok := m.gatherings[gid]; ok {
			if req.MethodID == 0x01 {
				g.Open = false
			} else if req.MethodID == 0x02 {
				g.Open = true
			} else {
				delete(m.gatherings, gid)
			}
		}
		m.mu.Unlock()
		if req.MethodID == 0x03 && c.UserID != 0 {
			m.Server.Store.SetUserRoom(c.UserID, 0, "")
		}
		return nil, nex.ResultSuccess, true

	case 0x0A, 0x0D: // LeaveMatchmakeSession / UnregisterGathering
		gid, _ := in.U32()
		m.mu.Lock()
		if g, ok := m.gatherings[gid]; ok {
			delete(g.Participants, c.PID)
			if len(g.Participants) == 0 {
				delete(m.gatherings, gid)
			} else {
				m.notifyRoomEvent(g, 4, c.PID) // Player left
			}
		}
		m.mu.Unlock()
		if c.UserID != 0 {
			m.Server.Store.SetUserRoom(c.UserID, 0, "")
		}
		return nil, nex.ResultSuccess, true

	case 0x13: // GetSessionURLs(gid)
		gid, _ := in.U32()
		m.mu.RLock()
		g := m.gatherings[gid]
		m.mu.RUnlock()

		var urls []string
		if g != nil {
			if host := m.Server.GetClientByPID(g.HostPID); host != nil {
				urls = append(urls, host.StationURLs...)
			}
		}
		out := nex.NewStreamOut()
		out.U32(uint32(len(urls)))
		for _, u := range urls {
			out.String(u)
		}
		return out.Bytes(), nex.ResultSuccess, true

	default:
		m.Server.Log.Warn("MK8D", "[NEX UNIMPLEMENTED] MatchMakeExtension proto=0x6D method=0x%02X call=%d params=%s",
			req.MethodID, req.CallID, nex.HexPreview(req.Params, 96))
		return nil, nex.ResultSuccess, true
	}
}

func (m *Module) notifyRoomEvent(g *Gathering, subType uint32, actorPID uint64) {
	body := nex.NewStreamOut()
	body.Structure(0, func(b *nex.StreamOut) {
		b.U64(actorPID)
		b.U32((3 << 16) | subType) // Matchmake notification type
		b.U64(uint64(g.ID))
		b.U64(actorPID)
		b.String("")
	})
	for pid := range g.Participants {
		if pid == actorPID {
			continue
		}
		if peer := m.Server.GetClientByPID(pid); peer != nil {
			_ = peer.SendRMCNotification(nex.ProtoNotification, 1, body.Bytes())
		}
	}
}
