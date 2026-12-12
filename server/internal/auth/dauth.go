package auth

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
)

type DAuthHandler struct {
	certs *certs.Manager
	log   *logging.Logger
}

func NewDAuth(cm *certs.Manager, log *logging.Logger) *DAuthHandler {
	return &DAuthHandler{certs: cm, log: log}
}

func (h *DAuthHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(r.Host)
	path := r.URL.Path

	// dcert-lp1.ndas.srv.nintendo.net/keys
	if strings.Contains(host, "dcert") || path == "/keys" || strings.HasSuffix(path, "/keys") {
		writeJSON(w, http.StatusOK, h.certs.JWKS("dcert"))
		return
	}

	switch {
	case strings.HasSuffix(path, "/challenge"):
		h.handleChallenge(w, r)
	case strings.HasSuffix(path, "/device_auth_tokens"):
		h.handleBatchDeviceTokens(w, r)
	case strings.HasSuffix(path, "/device_auth_token"):
		h.handleSingleDeviceToken(w, r)
	case strings.HasSuffix(path, "/edge_tokens"):
		h.handleBatchEdgeTokens(w, r)
	case strings.HasSuffix(path, "/edge_token"):
		h.handleSingleEdgeToken(w, r)
	default:
		h.log.Warn("DAUTH", "[UNHANDLED] %s %s", r.Method, r.URL.RequestURI())
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	}
}

func (h *DAuthHandler) handleChallenge(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	keygen := r.FormValue("key_generation")

	// 35-byte modern challenge format (first byte 2, 4-byte timestamp, byte 0, 29 random bytes)
	chal := make([]byte, 35)
	chal[0] = 2
	now := uint32(time.Now().Unix())
	chal[1] = byte(now >> 24)
	chal[2] = byte(now >> 16)
	chal[3] = byte(now >> 8)
	chal[4] = byte(now)
	chal[5] = 0
	_, _ = rand.Read(chal[6:])

	data := make([]byte, 16)
	_, _ = rand.Read(data)

	resp := map[string]any{
		"challenge": base64.RawURLEncoding.EncodeToString(chal),
		"data":      base64.RawURLEncoding.EncodeToString(data),
	}
	h.log.Info("DAUTH", "Challenge emitido (%s, key_generation=%s)", r.URL.Path, keygen)
	writeJSON(w, http.StatusOK, resp)
}

func (h *DAuthHandler) extractDeviceID(r *http.Request) (deviceID, serial string) {
	deviceID = "68337aca28815cbb"
	serial = "XAW10000000001"
	if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
		cn := r.TLS.PeerCertificates[0].Subject.CommonName
		if cn != "" {
			serial = cn
			// Use last 16 hex-safe chars if CN resembles a device ID
			clean := strings.ToLower(strings.TrimSpace(cn))
			if len(clean) == 16 {
				deviceID = clean
			}
		}
	}
	return deviceID, serial
}

func (h *DAuthHandler) signDeviceToken(deviceID, serial, clientID string) (string, error) {
	now := time.Now().Unix()
	claims := map[string]any{
		"sub": deviceID,
		"aud": clientID,
		"iss": "dauth-lp1.ndas.srv.nintendo.net",
		"iat": now,
		"exp": now + 86400,
		"jti": fmt.Sprintf("%s-%s-%s-%s-%s", db.RandomHex(4), db.RandomHex(2), db.RandomHex(2), db.RandomHex(2), db.RandomHex(6)),
		"nintendo": map[string]any{
			"sn":  serial,
			"pc":  "HAC",
			"dt":  "NX Prod 1",
			"ist": false,
		},
	}
	return h.certs.SignJWT("https://dcert-lp1.ndas.srv.nintendo.net/keys", claims)
}

// v6 / v7 single form-encoded request
func (h *DAuthHandler) handleSingleDeviceToken(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	clientID := r.FormValue("client_id")
	if clientID == "" {
		clientID = "8f849b5d34778d8e"
	}
	devID, sn := h.extractDeviceID(r)
	tok, err := h.signDeviceToken(devID, sn, clientID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"errors": []map[string]string{{"code": "0009", "message": "Internal Server Error."}}})
		return
	}
	h.log.Info("DAUTH", "Emitido device_auth_token (legacy %s) client_id=%s dev=%s", r.URL.Path, clientID, devID)
	writeJSON(w, http.StatusOK, map[string]any{
		"expires_in":        86400,
		"device_auth_token": tok,
	})
}

// v8 batch JSON request (fw 20.0.0 – 23.5.0+)
func (h *DAuthHandler) handleBatchDeviceTokens(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 65536))
	var req struct {
		SystemVersion string `json:"system_version"`
		FWRevision    string `json:"fw_revision"`
		KeyGeneration int    `json:"key_generation"`
		TokenRequests []struct {
			ClientID string `json:"client_id"`
		} `json:"token_requests"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		h.log.Warn("DAUTH", "Error parseando JSON v8 device_auth_tokens: %v", err)
		writeJSON(w, http.StatusBadRequest, map[string]any{"errors": []map[string]string{{"code": "0014", "message": "Invalid parameter in request."}}})
		return
	}

	devID, sn := h.extractDeviceID(r)
	results := make([]map[string]any, 0, len(req.TokenRequests))
	for _, tr := range req.TokenRequests {
		cid := tr.ClientID
		if cid == "" {
			cid = "8f849b5d34778d8e"
		}
		tok, err := h.signDeviceToken(devID, sn, cid)
		if err != nil {
			continue
		}
		results = append(results, map[string]any{
			"client_id":         cid,
			"device_auth_token": tok,
			"expires_in":        86400,
		})
	}
	h.log.Info("DAUTH", "Emitidos %d device_auth_tokens (v8 fw=%s keygen=%d dev=%s)", len(results), req.SystemVersion, req.KeyGeneration, devID)
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (h *DAuthHandler) makeEdgeToken(devID, sn string) string {
	exp := time.Now().Unix() + 86400
	return fmt.Sprintf("exp=%d~acl=%%2F%%2A~data=sub=%s.sn=%s.id=%s~hmac=%s",
		exp, devID, sn, db.RandomHex(16), db.RandomHex(32))
}

func (h *DAuthHandler) handleSingleEdgeToken(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	devID, sn := h.extractDeviceID(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"expires_in": 86400,
		"dtoken":     h.makeEdgeToken(devID, sn),
	})
}

func (h *DAuthHandler) handleBatchEdgeTokens(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 65536))
	var req struct {
		TokenRequests []struct {
			ClientID string `json:"client_id"`
			VendorID string `json:"vendor_id"`
		} `json:"token_requests"`
	}
	_ = json.Unmarshal(raw, &req)
	devID, sn := h.extractDeviceID(r)
	results := make([]map[string]any, 0, len(req.TokenRequests))
	for _, tr := range req.TokenRequests {
		results = append(results, map[string]any{
			"client_id":  tr.ClientID,
			"vendor_id":  tr.VendorID,
			"dtoken":     h.makeEdgeToken(devID, sn),
			"expires_in": 86400,
		})
	}
	h.log.Info("DAUTH", "Emitidos %d edge_tokens (v8)", len(results))
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}
