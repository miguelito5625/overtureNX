package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"overture-nx/server/internal/auth"
	"overture-nx/server/internal/baas"
	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/config"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
	"overture-nx/server/internal/nex"
	"overture-nx/server/internal/nex/games/mk8d"
	"overture-nx/server/internal/nex/games/ssbu"
	"overture-nx/server/internal/nncs"
	"overture-nx/server/internal/portal"
	"overture-nx/server/internal/sni"
	"overture-nx/server/internal/stubs"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "Ruta al archivo config.yaml")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error cargando configuracion (%s): %v\n", *cfgPath, err)
		os.Exit(1)
	}

	log, err := logging.New(cfg.Logging.File)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error inicializando logger (%s): %v\n", cfg.Logging.File, err)
		os.Exit(1)
	}
	defer log.Close()

	log.Info("MAIN", "==============================================================")
	log.Info("MAIN", "  Iniciando %s", cfg.Server.Name)
	log.Info("MAIN", "  Host publico/LAN : %s (Portal: http://%s/friends)", cfg.Server.PublicHost, cfg.Server.PublicHost)
	log.Info("MAIN", "  Log forense      : %s (verbose_http=%v verbose_nex=%v)",
		cfg.Logging.File, cfg.Logging.VerboseHTTP, cfg.Logging.VerboseNEX)
	log.Info("MAIN", "==============================================================")

	store, err := db.Open(cfg.Database.Path)
	if err != nil {
		log.Error("MAIN", "Error abriendo SQLite (%s): %v", cfg.Database.Path, err)
		os.Exit(1)
	}
	defer store.Close()
	if err := store.ResetAllPresenceOffline(); err != nil {
		log.Warn("DB", "No se pudo reiniciar presencia anterior a OFFLINE: %v", err)
	}
	store.StartPresenceReaper(15 * time.Second)
	log.Info("DB", "Base de datos SQLite lista en %s (presencia TTL=%s)", cfg.Database.Path, store.PresenceTTL())

	cm, err := certs.LoadOrCreate(cfg.Certs.Dir, cfg.Server.PublicHost, cfg.Server.PortalDomain, cfg.Certs.ExtraSANs)
	if err != nil {
		log.Error("MAIN", "Error generando/cargando certificados en %s: %v", cfg.Certs.Dir, err)
		os.Exit(1)
	}
	log.Info("CERTS", "CA local, certificados TLS y llave JWT RS256 (kid=%s) listos en %s", cm.JWTKID(), cfg.Certs.Dir)

	// Initialize service handlers
	portalH := portal.New(cfg, store, cm, log)
	accountsH := auth.NewAccounts(cfg, store, cm, log)
	dauthH := auth.NewDAuth(cm, log)
	aauthH := auth.NewAAuth(cm, log)
	dragonsH := auth.NewDragons(cm, log)
	baasH := baas.New(cfg, store, cm, log)
	stubH := stubs.New(log)

	// NEX Game Servers
	mk8dMod := mk8d.New(cfg, store, log)
	ssbuMod := ssbu.New(cfg, store, log)
	genericNEX := nex.NewGameServer("GENERIC", "00000000", "00000000", "0000000000000000", cfg, store, log)

	router := sni.NewRouter(cfg, cm, log, sni.Routes{
		Portal:   portalH,
		Accounts: accountsH,
		DAuth:    dauthH,
		AAuth:    aauthH,
		Dragons:  dragonsH,
		BAAS:     baasH,
		CTest:    http.HandlerFunc(stubH.ServeCTest),
		BCAT:     http.HandlerFunc(stubH.ServeBCAT),
		Penne:    http.HandlerFunc(stubH.ServePenne),
		MiscStub: http.HandlerFunc(stubH.ServeMiscStub),
		NEXGames: map[string]http.Handler{
			mk8d.GameServerID: mk8dMod.Server,
			ssbu.GameServerID: ssbuMod.Server,
		},
		NEXFallback: genericNEX,
	})

	if err := router.Start(); err != nil {
		log.Error("MAIN", "Error iniciando enrutador HTTP/HTTPS: %v", err)
		log.Error("MAIN", "Asegurate de ejecutar como Administrador (o liberar puertos 80 y 443).")
		os.Exit(1)
	}

	var nncsSrv *nncs.Server
	var relaySrv *nncs.RelayServer
	if cfg.NNCS.Enabled {
		nncsSrv = nncs.New(cfg.NNCS.PrimaryUDPAddr, cfg.NNCS.SecondaryUDPAddr, cfg.Logging.VerboseNNCS, log)
		if err := nncsSrv.Start(); err != nil {
			log.Warn("NNCS", "No se pudo iniciar NNCS UDP: %v", err)
		}
		relaySrv = nncs.NewRelay(cfg.NNCS.RelayUDPAddr, cfg.Logging.VerboseNNCS, log)
		if err := relaySrv.Start(); err != nil {
			log.Warn("RELAY", "No se pudo iniciar Relé UDP: %v", err)
		}
	}

	log.Info("MAIN", "OvertureNX Server EN LINEA. Abre http://%s/friends (o http://localhost/friends) en tu navegador.", cfg.Server.PublicHost)
	log.Info("MAIN", "Presiona Ctrl+C para detener.")

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh

	log.Info("MAIN", "Deteniendo servidor...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	router.Shutdown(ctx)
	if nncsSrv != nil {
		nncsSrv.Close()
	}
	if relaySrv != nil {
		relaySrv.Close()
	}
}
