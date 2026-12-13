package auth

import (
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

type DragonsHandler struct {
	certs *certs.Manager
	log   *logging.Logger
}

func NewDragons(cm *certs.Manager, log *logging.Logger) *DragonsHandler {
	return &DragonsHandler{certs: cm, log: log}
}

func (h *DragonsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	if strings.Contains(path, "jwks") {
		writeJSON(w, http.StatusOK, h.certs.JWKS("dragons"))
		return
	}

	switch {
	case strings.Contains(path, "/contents_authorization_token_for_aauth/issue"),
		strings.Contains(path, "/contents_authorization_token/issue"):
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 16384))
		var body struct {
			ELicenseID string `json:"elicense_id"`
			NAID       string `json:"na_id"`
		}
		_ = json.Unmarshal(raw, &body)
		titleID := strings.ToLower(strings.TrimSpace(r.Header.Get("Nintendo-Application-Id")))
		if titleID == "" {
			titleID = "0100152000022000"
		}
		naID := body.NAID
		if naID == "" {
			naID = "0000000000000001"
		}
		now := time.Now().Unix()
		claims := map[string]any{
			"aud":       titleID,
			"device_id": "68337aca28815cbb",
			"iss":       "lp1.dragons.nintendo.net",
			"iat":       now,
			"exp":       now + 86400,
			"jti":       fmt.Sprintf("%s-%s-%s-%s-%s", db.RandomHex(4), db.RandomHex(2), db.RandomHex(2), db.RandomHex(2), db.RandomHex(6)),
			"content": map[string]any{
				"title_id":        titleID,
				"na_id":           naID,
				"ticket_id":       72212894349604939,
				"is_owned_rights": true,
			},
		}
		tok, err := h.certs.SignJWT("https://pubkey.lp1.dragons.nintendo.net/cata/v1/jwks", claims)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "sign_failed"})
			return
		}
		h.log.Info("DRAGONS", "Emitido contents_authorization_token title=%s na_id=%s", titleID, naID)
		writeJSON(w, http.StatusOK, map[string]any{
			"contents_authorization_token": tok,
		})

	case strings.Contains(path, "/elicenses/exercise"),
		strings.Contains(path, "/elicenses/report"),
		strings.Contains(path, "/elicenses/extend"),
		strings.Contains(path, "/elicenses/revoke"),
		strings.Contains(path, "/elicenses/prune"),
		strings.Contains(path, "/migration/revoke_device_linked_elicenses"),
		strings.Contains(path, "/migration/migrate_device_linked_elicenses"),
		strings.Contains(path, "/migration/migrate_to_terminated"),
		strings.Contains(path, "/rights/lending/"),
		strings.Contains(path, "/notification_token"):
		h.log.Info("DRAGONS", "%s %s -> 200 OK (vacio)", r.Method, path)
		w.WriteHeader(http.StatusOK)

	case strings.Contains(path, "/rights/available_elicenses"):
		writeJSON(w, http.StatusOK, map[string]any{"available_elicenses": []any{}})

	case strings.Contains(path, "/rights/publish_device_linked_elicenses"),
		strings.Contains(path, "/rights/publish_elicenses"):
		writeJSON(w, http.StatusOK, map[string]any{
			"elicenses": []any{},
		})

	case strings.Contains(path, "/elicense_archives/publish"):
		// Per Nintendo Dragons protocol (Dragons-Servers): when no signed binary
		// elicense_archive exists on the server for this console, return 404
		// license_archive_not_found instead of an invalid 200 JSON schema.
		h.log.Info("DRAGONS", "POST %s -> 404 license_archive_not_found (sin licencias digitales en servidor)", path)
		writeJSON(w, http.StatusNotFound, map[string]any{
			"type":   "https://problems.dragons.nintendo.net/errors/v1/404/license_archive_not_found",
			"title":  "ELicense archive is not found",
			"detail": "",
			"number": http.StatusNotFound,
		})

	case strings.Contains(path, "/elicense_archives/") && strings.HasSuffix(path, "/report"):
		w.WriteHeader(http.StatusOK)

	case strings.Contains(path, "/signing_key_for_pruning_elicenses"):
		writeJSON(w, http.StatusOK, map[string]any{})

	case strings.Contains(path, "/elicenses/migration_state"):
		writeJSON(w, http.StatusOK, map[string]any{
			"state":           "COMPLETED",
			"migration_state": "NONE",
		})

	case strings.Contains(path, "/penne_id"):
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusOK)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id":       "nxd" + db.RandomHex(16),
			"password": db.RandomAlnum(32),
		})

	case strings.Contains(path, "/elicenses/inactivated_reason"):
		writeJSON(w, http.StatusOK, map[string]any{"inactivated_reasons": []any{}})

	default:
		h.log.Warn("DRAGONS", "[UNHANDLED] %s %s", r.Method, r.URL.RequestURI())
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	}
}
