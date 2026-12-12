package sni

import (
	"context"
	"crypto/tls"
	"fmt"
	stdlog "log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/config"
	"overture-nx/server/internal/logging"
)

type Routes struct {
	Portal      http.Handler
	Accounts    http.Handler
	DAuth       http.Handler
	AAuth       http.Handler
	Dragons     http.Handler
	BAAS        http.Handler
	CTest       http.Handler
	BCAT        http.Handler
	Penne       http.Handler
	MiscStub    http.Handler
	NEXGames    map[string]http.Handler // gameServerID (lowercase, e.g. "2b309e01") -> handler
	NEXFallback http.Handler
}

type Router struct {
	cfg    *config.Config
	certs  *certs.Manager
	log    *logging.Logger
	routes Routes

	httpSrv  *http.Server
	httpsSrv *http.Server

	gameMu       sync.RWMutex
	lastGameByIP map[string]string
}

type logWriterBridge struct {
	log    *logging.Logger
	module string
}

func (b *logWriterBridge) Write(p []byte) (int, error) {
	msg := strings.TrimSpace(string(p))
	if msg != "" {
		b.log.Warn(b.module, "%s", msg)
	}
	return len(p), nil
}

type loggingListener struct {
	net.Listener
	log    *logging.Logger
	module string
}

func (l *loggingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.log.Info(l.module, "TCP Accept desde %s", c.RemoteAddr().String())
	}
	return c, err
}

func NewRouter(cfg *config.Config, cm *certs.Manager, log *logging.Logger, routes Routes) *Router {
	return &Router{
		cfg:          cfg,
		certs:        cm,
		log:          log,
		routes:       routes,
		lastGameByIP: make(map[string]string),
	}
}

func IsNintendoHost(host string) bool {
	h := strings.ToLower(stripPort(host))
	return strings.HasSuffix(h, ".nintendo.com") ||
		strings.HasSuffix(h, ".nintendo.net") ||
		strings.HasSuffix(h, ".nintendo.jp") ||
		strings.HasSuffix(h, ".nintendowifi.net") ||
		h == "nintendo.com" || h == "nintendo.net"
}

func (rt *Router) Start() error {
	httpErrLog := stdlog.New(&logWriterBridge{log: rt.log, module: "HTTP80E"}, "", 0)
	tlsErrLog := stdlog.New(&logWriterBridge{log: rt.log, module: "TLS443E"}, "", 0)

	// 1. Plain HTTP :80 listener (mandatory for http://ctest.cdn.nintendo.net + .nro /health + direct LAN Web Portal)
	httpMux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(stripPort(r.Host))
		if r.URL.Path == "/health" {
			rt.routes.Portal.ServeHTTP(w, r)
			return
		}
		if strings.Contains(host, "ctest") || strings.HasPrefix(r.UserAgent(), "NX NIFM") || strings.HasPrefix(r.UserAgent(), "Nintendo") {
			rt.routes.CTest.ServeHTTP(w, r)
			return
		}
		if IsNintendoHost(host) {
			rt.dispatchSwitchHTTP(w, r)
			return
		}
		// Serve the Web Portal directly over HTTP :80 so PC/mobile browsers on LAN
		// do not hit self-signed TLS certificate blocks on /friends or SSE streams.
		rt.routes.Portal.ServeHTTP(w, r)
	})

	rt.httpSrv = &http.Server{
		Addr:              rt.cfg.Server.HTTPAddr,
		Handler:           rt.log.HTTPMiddleware("HTTP80", rt.cfg.Logging.VerboseHTTP, httpMux),
		ErrorLog:          httpErrLog,
		ReadHeaderTimeout: 15 * time.Second,
	}

	// 2. HTTPS / WSS :443 SNI Router
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetConfigForClient: func(chi *tls.ClientHelloInfo) (*tls.Config, error) {
			sni := strings.ToLower(strings.TrimSpace(chi.ServerName))
			isSwHost := IsNintendoHost(sni)
			// Switch NEX Secure connections dial the LAN IP directly (sni == "", no ALPN).
			// Desktop/mobile browsers always advertise ALPN (h2 / http/1.1).
			isSwitchIPNEX := sni == "" && len(chi.SupportedProtos) == 0
			useSwitchCert := isSwHost || isSwitchIPNEX

			cert, err := rt.certs.GetCertificateForSNI(sni, useSwitchCert)
			if err != nil {
				rt.log.Error("TLS-SNI", "GetCertificate fallo sni=%q: %v", sni, err)
				return nil, err
			}
			// Always use tls.NoClientCert: mTLS-capable Switch sysmodules (dauth/aauth/m-lp1.baas/penne)
			// connect cleanly without CertificateRequest, while non-mTLS clients (nnFriends classic BAAS,
			// NEX game servers g2b309e01-lp1.s.n.srv.nintendo.net, BCAT, LoginApplet) abort TLS if asked
			// for a client certificate.
			protos := []string{"http/1.1"}
			if !useSwitchCert {
				protos = []string{"h2", "http/1.1"}
			}
			rt.log.Info("TLS-SNI", "ClientHello remote=%s sni=%q switch=%v ipNex=%v clientAuth=false versions=%x protos=%v -> next=%v",
				chi.Conn.RemoteAddr(), sni, isSwHost, isSwitchIPNEX,
				chi.SupportedVersions, chi.SupportedProtos, protos)
			return &tls.Config{
				MinVersion:   tls.VersionTLS12,
				Certificates: []tls.Certificate{*cert},
				ClientAuth:   tls.NoClientCert,
				NextProtos:   protos,
			}, nil
		},
	}

	httpsHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sni := ""
		if r.TLS != nil {
			sni = strings.ToLower(r.TLS.ServerName)
		}
		host := strings.ToLower(stripPort(r.Host))
		if host == "" {
			host = sni
		}

		if IsNintendoHost(sni) || IsNintendoHost(host) {
			rt.dispatchSwitchHTTP(w, r)
			return
		}
		// Switch NEX Secure server connections arrive on IP:443 with WebSocket upgrade (sni == "").
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Header.Get("Sec-WebSocket-Key") != "" {
			rt.dispatchNEXByIP(w, r)
			return
		}
		rt.routes.Portal.ServeHTTP(w, r)
	})

	rt.httpsSrv = &http.Server{
		Addr:              rt.cfg.Server.HTTPSAddr,
		Handler:           rt.log.HTTPMiddleware("TLS443", rt.cfg.Logging.VerboseHTTP, httpsHandler),
		TLSConfig:         tlsCfg,
		ErrorLog:          tlsErrLog,
		ReadHeaderTimeout: 30 * time.Second,
	}

	httpLn, err := net.Listen("tcp", rt.cfg.Server.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen HTTP %s: %w", rt.cfg.Server.HTTPAddr, err)
	}
	httpsLn, err := net.Listen("tcp", rt.cfg.Server.HTTPSAddr)
	if err != nil {
		_ = httpLn.Close()
		return fmt.Errorf("listen HTTPS %s: %w", rt.cfg.Server.HTTPSAddr, err)
	}

	rt.log.Info("SNI", "HTTP escuchando en %s (ctest + /health + redirect)", rt.cfg.Server.HTTPAddr)
	rt.log.Info("SNI", "HTTPS/WSS SNI Router escuchando en %s (Portal Web + Switch Auth/BAAS/NEX)", rt.cfg.Server.HTTPSAddr)

	go func() {
		wrapped := &loggingListener{Listener: httpLn, log: rt.log, module: "TCP80"}
		if err := rt.httpSrv.Serve(wrapped); err != nil && err != http.ErrServerClosed {
			rt.log.Error("HTTP80", "Error servidor HTTP: %v", err)
		}
	}()
	go func() {
		wrapped := &loggingListener{Listener: httpsLn, log: rt.log, module: "TCP443"}
		tlsLn := tls.NewListener(wrapped, tlsCfg)
		if err := rt.httpsSrv.Serve(tlsLn); err != nil && err != http.ErrServerClosed {
			rt.log.Error("TLS443", "Error servidor HTTPS: %v", err)
		}
	}()
	return nil
}

func (rt *Router) Shutdown(ctx context.Context) {
	if rt.httpSrv != nil {
		_ = rt.httpSrv.Shutdown(ctx)
	}
	if rt.httpsSrv != nil {
		_ = rt.httpsSrv.Shutdown(ctx)
	}
}

func (rt *Router) dispatchSwitchHTTP(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(stripPort(r.Host))
	if host == "" && r.TLS != nil {
		host = strings.ToLower(r.TLS.ServerName)
	}

	switch {
	// Accounts / Web Applet OAuth
	case host == "accounts.nintendo.com" ||
		strings.HasSuffix(host, ".accounts.nintendo.com"):
		rt.routes.Accounts.ServeHTTP(w, r)

	// BAAS (fw >= 21.0.0 m-lp1 AND classic hashed subdomain + cdn-image)
	case strings.HasSuffix(host, ".baas.nintendo.com"):
		rt.routes.BAAS.ServeHTTP(w, r)

	// DAuth + DCert
	case strings.HasPrefix(host, "dauth") || strings.HasPrefix(host, "dcert"):
		rt.routes.DAuth.ServeHTTP(w, r)

	// AAuth + ACert (legacy aauth-lp1 AND fw >= 20.0.0 aauth.hac.lp1)
	case strings.HasPrefix(host, "aauth") || strings.HasPrefix(host, "acert"):
		rt.routes.AAuth.ServeHTTP(w, r)

	// Dragons (eLicenses / digital title auth fw >= 15.0.0)
	case strings.Contains(host, ".dragons.nintendo.net"):
		rt.routes.Dragons.ServeHTTP(w, r)

	// Connection Test (ctest.cdn + api.hac.lp1.ctest.srv)
	case strings.Contains(host, "ctest"):
		rt.routes.CTest.ServeHTTP(w, r)

	// BCAT
	case strings.Contains(host, "bcat"):
		rt.routes.BCAT.ServeHTTP(w, r)

	// Penne Push Notifications
	case strings.Contains(host, ".penne.srv.nintendo.net"):
		rt.routes.Penne.ServeHTTP(w, r)

	// NEX Game Servers (g<serverid>-lp1.s.n.srv.nintendo.net)
	case strings.HasSuffix(host, ".s.n.srv.nintendo.net") || strings.HasSuffix(host, ".r.n.srv.nintendo.net"):
		gameID := extractNEXGameServerID(host)
		rt.rememberGameForIP(r.RemoteAddr, gameID)
		if h, ok := rt.routes.NEXGames[gameID]; ok {
			h.ServeHTTP(w, r)
			return
		}
		rt.log.Warn("NEX", "[UNHANDLED GAME] host=%s gameServerID=%q -> usando fallback", host, gameID)
		if rt.routes.NEXFallback != nil {
			rt.routes.NEXFallback.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)

	default:
		rt.routes.MiscStub.ServeHTTP(w, r)
	}
}

func (rt *Router) rememberGameForIP(remoteAddr, gameID string) {
	ip := stripPort(remoteAddr)
	if ip == "" || gameID == "" {
		return
	}
	rt.gameMu.Lock()
	rt.lastGameByIP[ip] = gameID
	rt.gameMu.Unlock()
}

func (rt *Router) dispatchNEXByIP(w http.ResponseWriter, r *http.Request) {
	ip := stripPort(r.RemoteAddr)
	rt.gameMu.RLock()
	gameID := rt.lastGameByIP[ip]
	rt.gameMu.RUnlock()

	if gameID != "" {
		if h, ok := rt.routes.NEXGames[gameID]; ok {
			rt.log.Info("NEX", "Ruta WSS Secure por IP (%s) -> gameServerID=%s", ip, gameID)
			h.ServeHTTP(w, r)
			return
		}
	}
	// Default fallback if only one game or MK8D is registered
	if h, ok := rt.routes.NEXGames["2b309e01"]; ok {
		rt.log.Info("NEX", "Ruta WSS Secure por IP (%s) -> default MK8D (2b309e01)", ip)
		h.ServeHTTP(w, r)
		return
	}
	if rt.routes.NEXFallback != nil {
		rt.routes.NEXFallback.ServeHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}

func extractNEXGameServerID(host string) string {
	sub := strings.Split(host, ".")[0]
	sub = strings.TrimPrefix(sub, "g")
	if idx := strings.Index(sub, "-"); idx > 0 {
		sub = sub[:idx]
	}
	return strings.ToLower(sub)
}

func stripPort(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}
