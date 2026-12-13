package stubs

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/logging"
)

type Handler struct {
	log *logging.Logger
}

func New(log *logging.Logger) *Handler {
	return &Handler{log: log}
}

func (h *Handler) ServeCTest(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(stripPort(r.Host))
	w.Header().Set("Cache-Control", "max-age=0, no-cache, no-store")
	w.Header().Set("Pragma", "no-cache")

	// api.hac.lp1.ctest.srv.nintendo.net (fw 18.0.0+)
	if strings.HasPrefix(host, "api.") || strings.HasPrefix(r.URL.Path, "/v1/") {
		ip := extractIP(r.RemoteAddr)
		nowMs := time.Now().UnixMilli()
		w.Header().Set("X-NINTENDO-UNIXTIME", fmt.Sprintf("%d", nowMs))
		w.Header().Set("X-NINTENDO-GLOBAL-IP", ip)
		if r.URL.Path == "/v1/ip" {
			writeJSON(w, http.StatusOK, map[string]any{"ip": ip})
			return
		}
		if r.URL.Path == "/v1/time" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = fmt.Fprintf(w, "%d\n%s\n", nowMs, ip)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ip": ip, "time": nowMs})
		return
	}

	// Download speed test
	if strings.Contains(host, "ctest-dl") {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", "1048576")
		w.WriteHeader(http.StatusOK)
		chunk := make([]byte, 32768)
		for i := 0; i < 32; i++ {
			_, _ = w.Write(chunk)
		}
		return
	}

	// Upload speed test
	if strings.Contains(host, "ctest-ul") {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusOK)
		return
	}

	// Standard Horizon OS Connection Test (http://ctest.cdn.nintendo.net/)
	w.Header().Set("X-Organization", "Nintendo")
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Content-Length", "2")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (h *Handler) ServeBCAT(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.Contains(path, "/list/") {
		writeJSON(w, http.StatusOK, map[string]any{
			"service_status": "open",
			"directories":    []any{},
		})
		return
	}
	if strings.Contains(path, "/topics") || strings.Contains(path, "/latest_news") {
		writeJSON(w, http.StatusOK, map[string]any{
			"topics": []any{},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (h *Handler) ServePenne(w http.ResponseWriter, r *http.Request) {
	now := time.Now().Unix()
	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, "/v1/frontlines"):
		writeJSON(w, http.StatusOK, map[string]any{
			"current_time":   now,
			"frontline_fqdn": "fro-1.hac.lp1.penne.srv.nintendo.net",
			"persistent_connection_params_simple": map[string]any{
				"awake":      map[string]any{"count": 2, "idle": 60, "interval": 10},
				"sleep":      map[string]any{"count": 1440, "idle": 60, "interval": 10},
				"ignore_rst": true,
				"retry_count": 2,
				"wait_sec":   3600,
			},
		})
	case strings.HasPrefix(path, "/v1/login_tickets"):
		writeJSON(w, http.StatusOK, map[string]any{
			"issued_at":      now,
			"expires_at":     now + 4*86400,
			"frontline_fqdn": "fro-1.hac.lp1.penne.srv.nintendo.net",
			"ticket":         "overture-penne-ticket",
			"persistent_connection_params_simple": map[string]any{
				"awake":      map[string]any{"count": 2, "idle": 60, "interval": 10},
				"sleep":      map[string]any{"count": 1440, "idle": 60, "interval": 10},
				"ignore_rst": true,
				"retry_count": 2,
				"wait_sec":   3600,
			},
		})
	case strings.Contains(path, "/notification_tokens"):
		writeJSON(w, http.StatusOK, map[string]any{
			"notification_token": "00112233445566778899aabbccddeeff0011",
		})
	case strings.Contains(path, "/links"):
		nsaID := "0000000000000001"
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 16384))
		var body struct {
			NSAIDToken string `json:"nsa_id_token"`
		}
		if json.Unmarshal(raw, &body) == nil && body.NSAIDToken != "" {
			if claims, err := certs.ParseJWTClaims(body.NSAIDToken); err == nil {
				if sub, ok := claims["sub"].(string); ok && sub != "" {
					nsaID = sub
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"nsa_id": nsaID,
		})
	case strings.HasPrefix(path, "/v1/penne_ids"):
		writeJSON(w, http.StatusOK, map[string]any{
			"id":       "overture-penne-id-0001",
			"password": "overture-penne-password-0001",
		})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"result": "ok"})
	}
}

func (h *Handler) ServeMiscStub(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(stripPort(r.Host))
	switch {
	case strings.Contains(host, "service-status"):
		writeJSON(w, http.StatusOK, map[string]any{
			"maintenances": []any{},
			"incidents":    []any{},
		})
	case strings.Contains(host, "bvc"):
		// Browser Version Check (nim RequestCheckSafeSystemVersion / ns:vm):
		// Nintendo's CDN returns HTTP 200 when a firmware version is on the
		// vulnerability/outdated blocklist (forcing "System update required"),
		// and HTTP 404 Not Found when the firmware is safe to open Web/LoginApplet.
		h.log.Info("BVC", "%s %s%s -> 404 Not Found (firmware marcado como seguro / sin actualizacion)", r.Method, host, r.URL.RequestURI())
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", "10")
		w.Header().Set("Cache-Control", "no-store, no-cache, max-age=0")
		w.WriteHeader(http.StatusNotFound)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte("Not found\n"))
		}
	case strings.Contains(host, "op2"):
		// NSO membership verification stub
		writeJSON(w, http.StatusOK, map[string]any{
			"has_membership": true,
			"active":         true,
			"membership":     map[string]any{"active": true},
		})
	case strings.Contains(host, "five"):
		// Online Play Invitations stub
		writeJSON(w, http.StatusOK, map[string]any{"count": 0, "invitations": []any{}})
	case strings.Contains(host, "frs"):
		writeJSON(w, http.StatusOK, map[string]any{"friends": []any{}})
	case strings.Contains(host, "vermillion"):
		// Virtual Game Cards (FW 20.0.0 - 23.0.1+): report no registered devices / no loaded
		// virtual game cards so Horizon OS permits user unlinking & deletion cleanly.
		h.serveVermillion(w, r)
	case strings.Contains(host, ".shop.nintendo.net") ||
		strings.Contains(host, ".eshop.nintendo.net") ||
		strings.Contains(host, "savanna.srv.nintendo.net") ||
		strings.Contains(host, "ec.nintendo.com"):
		// eShop / ECS / Pass-enabled Console checks during Delete User
		h.serveEShop(w, r)
	case strings.Contains(host, ".scsi.srv.nintendo.net") ||
		strings.Contains(host, "scsi-policy") ||
		strings.Contains(host, ".sata.srv.nintendo.net"):
		// Online Save Storage (OLSC) checks
		h.serveOLSC(w, r)
	case strings.Contains(host, "pctl.srv.nintendo.net"):
		// Parental Controls stub
		h.log.Info("PCTL", "%s %s%s -> 200 OK", r.Method, host, r.URL.RequestURI())
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{})
	default:
		h.log.Warn("STUB", "[UNHANDLED] host=%s method=%s path=%s", host, r.Method, r.URL.RequestURI())
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	}
}

func (h *Handler) serveVermillion(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	h.log.Info("VERMIL", "%s %s", r.Method, r.URL.RequestURI())
	if r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	switch {
	case strings.HasPrefix(path, "/v1/accounts/config"):
		writeJSON(w, http.StatusOK, map[string]any{
			"useOnlineLicense": false,
		})
	case strings.HasPrefix(path, "/v1/accounts/devices"), path == "/v1/devices":
		writeJSON(w, http.StatusOK, map[string]any{
			"devices": []any{},
		})
	case strings.HasPrefix(path, "/v1/accounts/vphyms"):
		writeJSON(w, http.StatusOK, map[string]any{
			"vphyms": []any{},
		})
	case strings.HasPrefix(path, "/v1/accounts/vphym-borrowers/candidates"):
		writeJSON(w, http.StatusOK, map[string]any{
			"candidates": []any{},
		})
	case strings.HasPrefix(path, "/v1/accounts/in-same-family"):
		writeJSON(w, http.StatusOK, map[string]any{
			"inSameFamily": false,
		})
	case strings.HasPrefix(path, "/v1/accounts/notify"):
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(path, "/v1/nearness-checks"):
		writeJSON(w, http.StatusOK, map[string]any{})
	default:
		h.log.Warn("VERMIL", "[UNHANDLED] %s %s", r.Method, r.URL.RequestURI())
		writeJSON(w, http.StatusOK, map[string]any{})
	}
}

func (h *Handler) serveEShop(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(stripPort(r.Host))
	path := r.URL.Path
	h.log.Info("ESHOP", "%s %s%s", r.Method, host, r.URL.RequestURI())
	if r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	switch {
	case strings.Contains(path, "AccountGetDynamicETickets"):
		writeJSON(w, http.StatusOK, map[string]any{
			"etickets": []any{},
		})
	case strings.Contains(path, "pass_enabled") || strings.Contains(path, "primary"):
		writeJSON(w, http.StatusOK, map[string]any{
			"is_primary":   false,
			"pass_enabled": false,
			"active":       false,
		})
	default:
		h.log.Warn("ESHOP", "[UNHANDLED] host=%s %s %s", host, r.Method, r.URL.RequestURI())
		writeJSON(w, http.StatusOK, map[string]any{})
	}
}

func (h *Handler) serveOLSC(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(stripPort(r.Host))
	path := r.URL.Path
	h.log.Info("OLSC", "%s %s%s", r.Method, host, r.URL.RequestURI())
	if r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	switch {
	case strings.Contains(path, "/save_data_archives"):
		writeJSON(w, http.StatusOK, map[string]any{
			"save_data_archives": []any{},
		})
	case strings.Contains(path, "/notification_tokens"):
		writeJSON(w, http.StatusOK, map[string]any{
			"notification_token": "00112233445566778899aabbccddeeff0011",
		})
	case strings.Contains(path, "/application_policy/"):
		writeJSON(w, http.StatusOK, map[string]any{
			"policy_type": "ALL_NG",
		})
	default:
		h.log.Warn("OLSC", "[UNHANDLED] host=%s %s %s", host, r.Method, r.URL.RequestURI())
		writeJSON(w, http.StatusOK, map[string]any{})
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func stripPort(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

func extractIP(remoteAddr string) string {
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return h
	}
	return remoteAddr
}
