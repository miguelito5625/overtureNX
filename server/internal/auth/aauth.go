package auth

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
)

type AAuthHandler struct {
	certs *certs.Manager
	log   *logging.Logger
}

func NewAAuth(cm *certs.Manager, log *logging.Logger) *AAuthHandler {
	return &AAuthHandler{certs: cm, log: log}
}

func (h *AAuthHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(r.Host)
	path := r.URL.Path

	// acert-lp1.ndas.srv.nintendo.net/keys
	if strings.Contains(host, "acert") || strings.HasSuffix(path, "/keys") {
		writeJSON(w, http.StatusOK, h.certs.JWKS("acert"))
		return
	}

	switch {
	case path == "/v1/time":
		h.handleTime(w, r)
	case strings.HasSuffix(path, "/challenge"):
		h.handleChallenge(w, r)
	case strings.HasSuffix(path, "/application_auth_token"):
		h.handleApplicationToken(w, r)
	default:
		h.log.Warn("AAUTH", "[UNHANDLED] %s %s", r.Method, r.URL.RequestURI())
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	}
}

func (h *AAuthHandler) handleTime(w http.ResponseWriter, r *http.Request) {
	nowMs := time.Now().UnixMilli()
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-NINTENDO-UNIXTIME", fmt.Sprintf("%d", nowMs))
	w.Header().Set("X-NINTENDO-GLOBAL-IP", ip)
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "%d\n%s\n", nowMs, ip)
}

func (h *AAuthHandler) handleChallenge(w http.ResponseWriter, r *http.Request) {
	seed := make([]byte, 15)
	_, _ = rand.Read(seed)
	if strings.HasPrefix(r.URL.Path, "/v5/") {
		chal := make([]byte, 32)
		src := make([]byte, 9)
		_, _ = rand.Read(chal)
		_, _ = rand.Read(src)
		writeJSON(w, http.StatusOK, map[string]any{
			"challenge":     base64.RawURLEncoding.EncodeToString(chal),
			"challenge_src": base64.RawURLEncoding.EncodeToString(src),
			"seed":          base64.RawURLEncoding.EncodeToString(seed),
		})
		return
	}
	val := make([]byte, 16)
	_, _ = rand.Read(val)
	writeJSON(w, http.StatusOK, map[string]any{
		"value": base64.RawURLEncoding.EncodeToString(val),
		"seed":  base64.RawURLEncoding.EncodeToString(seed),
	})
}

func (h *AAuthHandler) handleApplicationToken(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	appID := strings.ToLower(strings.TrimSpace(r.FormValue("application_id")))
	appVer := strings.ToLower(strings.TrimSpace(r.FormValue("application_version")))
	authType := r.FormValue("auth_type")
	if authType == "" {
		authType = r.FormValue("media_type")
	}
	if appID == "" {
		appID = "0100152000022000"
	}
	shortVer := "0000"
	if len(appVer) >= 4 {
		shortVer = appVer[:4]
	}

	now := time.Now().Unix()
	nintendoClaim := map[string]any{
		"ai":  appID,
		"av":  shortVer,
		"at":  now,
		"edi": db.RandomHex(16),
		"opp": "MEMBERSHIP_REQUIRED",
		"ph":  "GAME_SERVER",
	}
	if strings.EqualFold(authType, "SYSTEM") {
		devID := "68337aca28815cbb"
		serial := "XAW10000000001"
		if dat := r.FormValue("device_auth_token"); dat != "" {
			if dc, err := certs.ParseJWTClaims(dat); err == nil {
				if sub, ok := dc["sub"].(string); ok && sub != "" {
					devID = sub
				}
				if nin, ok := dc["nintendo"].(map[string]any); ok {
					if sn, ok := nin["sn"].(string); ok && sn != "" {
						serial = sn
					}
				}
			}
		}
		nintendoClaim["opp"] = "FREE"
		delete(nintendoClaim, "ph")
		nintendoClaim["di"] = devID
		nintendoClaim["sn"] = serial
		nintendoClaim["pc"] = "HAC"
		nintendoClaim["dt"] = "NX Prod 1"
		nintendoClaim["ist"] = false
	}

	claims := map[string]any{
		"sub":      appID,
		"iss":      "aauth-lp1.ndas.srv.nintendo.net",
		"iat":      now,
		"exp":      now + 86400,
		"jti":      fmt.Sprintf("%s-%s-%s-%s-%s", db.RandomHex(4), db.RandomHex(2), db.RandomHex(2), db.RandomHex(2), db.RandomHex(6)),
		"nintendo": nintendoClaim,
	}

	tok, err := h.certs.SignJWT("https://acert-lp1.ndas.srv.nintendo.net/keys", claims)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"errors": []map[string]string{{"code": "0112", "message": "Internal Server Error."}}})
		return
	}

	h.log.Info("AAUTH", "Emitido application_auth_token (%s) title=%s ver=%s type=%s", r.URL.Path, appID, appVer, authType)
	resp := map[string]any{
		"expires_in":             86400,
		"application_auth_token": tok,
		"settings":               []any{},
		"online_play_policy":     nintendoClaim["opp"],
	}
	if ph, ok := nintendoClaim["ph"]; ok {
		resp["policy_handler"] = ph
	}
	writeJSON(w, http.StatusOK, resp)
}
