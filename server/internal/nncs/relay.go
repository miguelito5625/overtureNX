package nncs

import (
	"net"
	"sync"
	"time"

	"overture-nx/server/internal/logging"
)

type peerEntry struct {
	addr     *net.UDPAddr
	lastSeen time.Time
}

// RelayServer provides a lightweight UDP P2P relay for friends behind Symmetric NAT (NAT C/D)
// where direct PIA hole-punching cannot establish a direct link.
type RelayServer struct {
	listenAddr string
	verbose    bool
	log        *logging.Logger
	conn       *net.UDPConn

	mu    sync.RWMutex
	peers map[string]*peerEntry
}

func NewRelay(listenAddr string, verbose bool, log *logging.Logger) *RelayServer {
	return &RelayServer{
		listenAddr: listenAddr,
		verbose:    verbose,
		log:        log,
		peers:      make(map[string]*peerEntry),
	}
}

func (r *RelayServer) Start() error {
	addr, err := net.ResolveUDPAddr("udp4", r.listenAddr)
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return err
	}
	r.conn = conn
	r.log.Info("RELAY", "Relé P2P UDP activo en %s (fallback NAT C/D)", r.listenAddr)
	go r.loop()
	go r.gcLoop()
	return nil
}

func (r *RelayServer) Close() {
	if r.conn != nil {
		_ = r.conn.Close()
	}
}

func (r *RelayServer) loop() {
	buf := make([]byte, 4096)
	for {
		n, src, err := r.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if n == 0 {
			continue
		}
		key := src.String()
		now := time.Now()

		r.mu.Lock()
		_, existed := r.peers[key]
		r.peers[key] = &peerEntry{addr: src, lastSeen: now}
		targets := make([]*net.UDPAddr, 0, len(r.peers))
		for k, p := range r.peers {
			if k != key && now.Sub(p.lastSeen) < 60*time.Second {
				targets = append(targets, p.addr)
			}
		}
		r.mu.Unlock()

		if !existed && r.verbose {
			r.log.Info("RELAY", "Nuevo peer UDP registrado en relé: %s (peers activos=%d)", key, len(targets)+1)
		}

		payload := buf[:n]
		for _, dst := range targets {
			_, _ = r.conn.WriteToUDP(payload, dst)
		}
	}
}

func (r *RelayServer) gcLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		cutoff := time.Now().Add(-90 * time.Second)
		r.mu.Lock()
		for k, p := range r.peers {
			if p.lastSeen.Before(cutoff) {
				delete(r.peers, k)
			}
		}
		r.mu.Unlock()
	}
}
