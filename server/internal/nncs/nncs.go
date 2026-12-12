package nncs

import (
	"encoding/binary"
	"net"

	"overture-nx/server/internal/logging"
)

type Server struct {
	primaryAddr   string
	secondaryAddr string
	verbose       bool
	log           *logging.Logger

	primaryConn   *net.UDPConn
	secondaryConn *net.UDPConn
}

func New(primaryAddr, secondaryAddr string, verbose bool, log *logging.Logger) *Server {
	return &Server{
		primaryAddr:   primaryAddr,
		secondaryAddr: secondaryAddr,
		verbose:       verbose,
		log:           log,
	}
}

func (s *Server) Start() error {
	pAddr, err := net.ResolveUDPAddr("udp4", s.primaryAddr)
	if err != nil {
		return err
	}
	pConn, err := net.ListenUDP("udp4", pAddr)
	if err != nil {
		return err
	}
	s.primaryConn = pConn

	secAddr, err := net.ResolveUDPAddr("udp4", s.secondaryAddr)
	if err != nil {
		_ = pConn.Close()
		return err
	}
	secConn, err := net.ListenUDP("udp4", secAddr)
	if err != nil {
		_ = pConn.Close()
		return err
	}
	s.secondaryConn = secConn

	s.log.Info("NNCS", "NAT Check UDP escuchando en primario=%s y secundario=%s", s.primaryAddr, s.secondaryAddr)
	go s.serve(s.primaryConn, "primary")
	go s.serve(s.secondaryConn, "secondary")
	return nil
}

func (s *Server) Close() {
	if s.primaryConn != nil {
		_ = s.primaryConn.Close()
	}
	if s.secondaryConn != nil {
		_ = s.secondaryConn.Close()
	}
}

func (s *Server) serve(conn *net.UDPConn, role string) {
	buf := make([]byte, 256)
	for {
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if n < 16 {
			continue
		}
		msgType := binary.BigEndian.Uint32(buf[0:4])
		extIPv4 := remote.IP.To4()
		if extIPv4 == nil {
			extIPv4 = net.IPv4(127, 0, 0, 1).To4()
		}
		localIP := net.IPv4(127, 0, 0, 1).To4()
		if la, ok := conn.LocalAddr().(*net.UDPAddr); ok && la.IP.To4() != nil && !la.IP.IsUnspecified() {
			localIP = la.IP.To4()
		}

		resp := make([]byte, 16)
		binary.BigEndian.PutUint32(resp[0:4], msgType)
		binary.BigEndian.PutUint32(resp[4:8], uint32(remote.Port))
		binary.BigEndian.PutUint32(resp[8:12], binary.BigEndian.Uint32(extIPv4))
		binary.BigEndian.PutUint32(resp[12:16], binary.BigEndian.Uint32(localIP))

		// Per NintendoClients NAT-Check-Server spec:
		// Types 2, 3, 102 expect reply from a different port (secondary socket)
		replyConn := conn
		if (msgType == 2 || msgType == 3 || msgType == 102) && s.secondaryConn != nil {
			replyConn = s.secondaryConn
		}
		_, _ = replyConn.WriteToUDP(resp, remote)

		if s.verbose {
			s.log.Info("NNCS", "[%s] probe type=%d desde %s:%d -> reply via %s",
				role, msgType, remote.IP.String(), remote.Port, replyConn.LocalAddr().String())
		}
	}
}
