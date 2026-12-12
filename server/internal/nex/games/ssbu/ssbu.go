package ssbu

import (
	"overture-nx/server/internal/config"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
	"overture-nx/server/internal/nex"
)

const (
	GameServerID = "23380901"
	AccessKey    = "9587602b"
	TitleID      = "01006a800016e000"
)

// Module implements the repeatable NEX game server template for Super Smash Bros. Ultimate.
type Module struct {
	Server *nex.GameServer
}

func New(cfg *config.Config, store *db.Store, log *logging.Logger) *Module {
	gs := nex.NewGameServer("SSBU", GameServerID, AccessKey, TitleID, cfg, store, log)
	gs.RegisterProtocol(nex.ProtoMatchMakeExtension, func(c *nex.ClientSession, req *nex.RMCRequest) ([]byte, uint32, bool) {
		log.Warn("SSBU", "[NEX UNIMPLEMENTED] MatchMakeExtension proto=0x6D method=0x%02X PID=%d params=%s",
			req.MethodID, c.PID, nex.HexPreview(req.Params, 96))
		return nil, nex.ResultSuccess, true
	})
	return &Module{Server: gs}
}
