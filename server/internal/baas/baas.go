package baas

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/config"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
)

const (
	classicBAASHost    = "e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com"
	baasAudience       = "ed9e2f05d286f7b8"
	defaultAvatarURL   = "https://cdn-image-e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com/1/0000000000000001"
	defaultAvatar2URL  = "https://cdn-image-e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com/1/0000000000000002"
)

type Handler struct {
	cfg       *config.Config
	store     *db.Store
	certs     *certs.Manager
	log       *logging.Logger
	avatarDir string
}

func New(cfg *config.Config, store *db.Store, cm *certs.Manager, log *logging.Logger) *Handler {
	dir := filepath.Join(filepath.Dir(cfg.Database.Path), "avatars")
	_ = os.MkdirAll(dir, 0o755)
	ensureDefaultAvatar(filepath.Join(dir, "default.jpg"), 256)
	ensureDefaultAvatar(filepath.Join(dir, "0000000000000001.jpg"), 256)
	ensureDefaultAvatar(filepath.Join(dir, "0000000000000002.jpg"), 512)
	return &Handler{
		cfg:       cfg,
		store:     store,
		certs:     cm,
		log:       log,
		avatarDir: dir,
	}
}

func ensureDefaultAvatar(dst string, sz int) {
	if _, err := os.Stat(dst); err == nil {
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, sz, sz))
	cx, cy := float64(sz)/2.0, float64(sz)/2.0
	rOuter := float64(sz) * 0.375
	rMid := float64(sz) * 0.265
	rInner := float64(sz) * 0.172
	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			d2 := dx*dx + dy*dy
			// Clean crimson emblem on dark navy background
			r, g, b := uint8(24), uint8(30), uint8(48)
			if d2 < rOuter*rOuter {
				r, g, b = 230, 0, 18
			}
			if d2 < rMid*rMid && d2 > rInner*rInner {
				r, g, b = 245, 248, 255
			}
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err == nil {
		_ = os.WriteFile(dst, buf.Bytes(), 0o644)
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(r.Host)
	path := r.URL.Path

	// Serve uploaded avatar images on cdn-image-*.baas.nintendo.com
	if strings.HasPrefix(host, "cdn-image-") || strings.HasPrefix(path, "/avatars/") {
		name := filepath.Base(path)
		candidates := []string{
			filepath.Join(h.avatarDir, name),
			filepath.Join(h.avatarDir, name+".jpg"),
			filepath.Join(h.avatarDir, "default.jpg"),
		}
		for _, fp := range candidates {
			if data, err := os.ReadFile(fp); err == nil && len(data) > 0 {
				w.Header().Set("Content-Type", "image/jpeg")
				w.Header().Set("Content-Length", strconv.Itoa(len(data)))
				w.Header().Set("Cache-Control", "public, max-age=86400")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data)
				return
			}
		}
		http.NotFound(w, r)
		return
	}

	switch {
	case path == "/1.0.0/certificates":
		writeJSON(w, http.StatusOK, h.certs.JWKS("developer"))
		return
	case path == "/1.0.0/internal_certificates":
		writeJSON(w, http.StatusOK, h.certs.JWKS("internal"))
		return
	case path == "/1.0.0/application/token" && r.Method == http.MethodPost:
		h.handleApplicationToken(w, r)
		return
	case path == "/1.0.0/users" && r.Method == http.MethodPost:
		h.handleRegisterDevice(w, r)
		return
	case path == "/1.0.0/users" && r.Method == http.MethodGet:
		h.handleSearchUsers(w, r)
		return
	case path == "/1.0.0/login" && r.Method == http.MethodPost:
		h.handleLoginOrFederation(w, r, false)
		return
	case path == "/1.0.0/federation" && r.Method == http.MethodPost:
		h.handleLoginOrFederation(w, r, true)
		return
	case path == "/1.0.0/image_upload" && r.Method == http.MethodPost:
		h.handleImageUpload(w, r)
		return
	case path == "/1.0.0/devices/me/delete":
		u, sub := h.currentUserFromAuth(r)
		did := h.deviceIDFromAuth(r)
		if did != "" {
			_ = h.store.DeleteDeviceAccount(did)
		}
		if u != nil {
			_, _ = h.store.UpsertPresence(u.ID, "OFFLINE", "", "", "{}", 0, "")
			h.log.Info("BAAS", "POST /1.0.0/devices/me/delete user=%s baas=%s dev=%s -> 204", u.Username, sub, did)
		} else {
			h.log.Info("BAAS", "POST /1.0.0/devices/me/delete baas=%s dev=%s -> 204", sub, did)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case path == "/1.0.0/devices/snapshot":
		h.log.Info("BAAS", "POST /1.0.0/devices/snapshot OK (host=%s)", r.Host)
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
		return
	case strings.HasPrefix(path, "/1.0.0/push_channels/"):
		h.handlePushChannel(w, r)
		return
	case path == "/2.0.0/friend_requests" && r.Method == http.MethodPost:
		h.handleCreateFriendRequest(w, r)
		return
	case strings.HasPrefix(path, "/2.0.0/friend_requests/"):
		h.handlePatchFriendRequest(w, r)
		return
	case strings.HasPrefix(path, "/1.0.0/users/"):
		h.routeV1User(w, r)
		return
	case strings.HasPrefix(path, "/2.0.0/users/"):
		h.routeV2User(w, r)
		return
	default:
		h.log.Warn("BAAS", "[UNHANDLED] host=%s %s %s", host, r.Method, r.URL.RequestURI())
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	}
}

func randomUUIDv4() string {
	h := db.RandomHex(16)
	return fmt.Sprintf("%s-%s-4%s-8%s-%s", h[0:8], h[8:12], h[13:16], h[17:20], h[20:32])
}

// buildDefaultNXAccountBlob builds the exact 232-char Horizon OS FW 23.0.1 nxAccount blob
// ("01606150" + Base64(168-byte ProfileUid + TimestampBE + UserData)) captured from real Switch
// PATCH /1.0.0/users/{id}, so "Importar datos de usuario de otra consola" works out of the box
// even for accounts freshly registered on the web portal.
func buildDefaultNXAccountBlob(u *db.User) string {
	var raw [168]byte
	uidHash := sha256.Sum256([]byte("overture-nx-uid:" + u.BAASUserID + ":" + u.NASID))
	copy(raw[0:16], uidHash[:16])
	ts := u.CreatedAt
	if ts <= 0 {
		ts = time.Now().Unix()
	}
	binary.BigEndian.PutUint64(raw[16:24], uint64(ts))
	// Bytes 24..39 remain zero (reserved)
	// Bytes 40..167 = nn::account::UserData (0x80 bytes) with valid stock Switch icon
	binary.LittleEndian.PutUint32(raw[40:44], 1)          // version/flags = 1
	binary.LittleEndian.PutUint32(raw[44:48], 4)          // iconBackgroundColorId = 4
	binary.LittleEndian.PutUint32(raw[48:52], 0x1000001C) // stock iconId
	return "01606150" + base64.StdEncoding.EncodeToString(raw[:])
}

func (h *Handler) handlePushChannel(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/1.0.0/push_channels/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	userID := ""
	devID := ""
	if len(parts) >= 1 {
		userID = parts[0]
	}
	if len(parts) >= 2 {
		devID = parts[1]
	}
	if r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 16384))
	var reqBody struct {
		Service          string         `json:"service"`
		DeviceToken      string         `json:"deviceToken"`
		DeviceAttributes map[string]any `json:"deviceAttributes"`
	}
	_ = json.Unmarshal(raw, &reqBody)
	if reqBody.Service == "" {
		reqBody.Service = "npns"
	}
	if reqBody.DeviceAttributes == nil {
		reqBody.DeviceAttributes = map[string]any{}
	}
	now := time.Now().Unix()
	h.log.Info("BAAS", "%s /1.0.0/push_channels/%s/%s service=%s tokenLen=%d", r.Method, userID, devID, reqBody.Service, len(reqBody.DeviceToken))
	writeJSON(w, http.StatusOK, map[string]any{
		"id":               devID,
		"userId":           userID,
		"deviceAccountId":  devID,
		"service":          reqBody.Service,
		"deviceToken":      reqBody.DeviceToken,
		"deviceAttributes": reqBody.DeviceAttributes,
		"createdAt":        now,
		"updatedAt":        now,
	})
}

func (h *Handler) handleApplicationToken(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	assertion := r.FormValue("assertion")
	deviceID := "68337aca28815cbb"
	serial := "XAW10000000001"
	if claims, err := certs.ParseJWTClaims(assertion); err == nil {
		if sub, ok := claims["sub"].(string); ok && sub != "" {
			deviceID = sub
		}
		if nin, ok := claims["nintendo"].(map[string]any); ok {
			if sn, ok := nin["sn"].(string); ok && sn != "" {
				serial = sn
			}
		}
	}

	now := time.Now().Unix()
	claims := map[string]any{
		"sub":    baasAudience,
		"aud":    baasAudience,
		"iss":    "https://" + classicBAASHost,
		"iat":    now,
		"exp":    now + 10800,
		"jti":    randomUUIDv4(),
		"typ":    "token",
		"bs:grt": 1,
		"bs:sts": []int{385},
		"nintendo": map[string]any{
			"dt":  "NX Prod 1",
			"pc":  "HAC",
			"di":  deviceID,
			"sn":  serial,
			"ist": false,
		},
	}
	tok, err := h.certs.SignJWT("https://"+classicBAASHost+"/1.0.0/internal_certificates", claims)
	if err != nil {
		writeBAASError(w, http.StatusInternalServerError, "internal_server_error", "Internal Server Error", err.Error(), r.URL.Path)
		return
	}
	h.log.Info("BAAS", "POST /1.0.0/application/token OK (host=%s dev=%s)", r.Host, deviceID)
	writeJSON(w, http.StatusOK, map[string]any{
		"accessToken": tok,
		"tokenType":   "Bearer",
		"expiresIn":   10800,
	})
}

func (h *Handler) handleRegisterDevice(w http.ResponseWriter, r *http.Request) {
	da, err := h.store.CreateUnlinkedDeviceAccount()
	if err != nil {
		writeBAASError(w, http.StatusInternalServerError, "internal_server_error", "Internal Server Error", err.Error(), r.URL.Path)
		return
	}
	h.log.Info("BAAS", "POST /1.0.0/users -> nuevo deviceAccount=%s baasUser=%s", da.DeviceID, da.BAASUserID)
	w.Header().Set("Location", "/1.0.0/users/"+da.BAASUserID)
	w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
	writeJSON(w, http.StatusCreated, buildUnlinkedUserJSON(da, true))
}

func (h *Handler) handleLoginOrFederation(w http.ResponseWriter, r *http.Request, isFederation bool) {
	_ = r.ParseForm()
	devID := strings.ToLower(strings.TrimSpace(r.FormValue("id")))
	password := r.FormValue("password")
	appToken := r.FormValue("appAuthNToken")
	naIDToken := r.FormValue("idToken")
	h.log.Info("BAAS", "POST %s host=%s dev=%s idp=%q naCountry=%q isPersistent=%q hasAppTok=%v hasIDTok=%v",
		r.URL.Path, r.Host, devID, r.FormValue("idp"), r.FormValue("naCountry"), r.FormValue("isPersistent"),
		appToken != "", naIDToken != "")

	var user *db.User

	// 1. If federation provides Nintendo Account idToken, resolve user from JWT sub (= nas_id)
	if naIDToken != "" {
		if claims, err := certs.ParseJWTClaims(naIDToken); err == nil {
			if sub, ok := claims["sub"].(string); ok && sub != "" {
				if u, err := h.store.GetUserByNASID(sub); err == nil {
					user = u
					if devID != "" {
						_ = h.store.LinkDeviceToUser(devID, u.ID, u.BAASUserID)
						h.log.Info("BAAS", "Federacion exitosa: device=%s vinculado a user=%s (baas_id=%s)", devID, u.Username, u.BAASUserID)
					}
				}
			}
		}
	}

	// 2. Otherwise lookup by device_accounts table
	if user == nil && devID != "" {
		if da, err := h.store.GetDeviceAccount(devID); err == nil {
			if da.LinkedUserID.Valid {
				user, _ = h.store.GetUserByID(da.LinkedUserID.Int64)
			} else if !isFederation {
				// Unlinked device login (before linking a Nintendo Account)
				h.respondDeviceLogin(w, r, da, nil, appToken)
				return
			}
		}
	}

	// 3. Fallback: direct login with baas_user_id or baas_device_id from users table
	if user == nil && devID != "" {
		if u, err := h.store.GetUserByBAASID(devID); err == nil {
			user = u
		}
	}

	if user == nil {
		// If unknown deviceId arrives (e.g. pre-existing Linkalho/fake account on Switch), auto-register device so it doesn't hard fail
		h.log.Warn("BAAS", "Login con id=%s no encontrado (federation=%v passLen=%d); creando sesion de dispositivo temporal", devID, isFederation, len(password))
		da := &db.DeviceAccount{
			DeviceID:   devID,
			BAASUserID: devID,
			Password:   password,
			CreatedAt:  time.Now().Unix(),
		}
		if da.DeviceID == "" {
			da.DeviceID = db.RandomHex(8)
			da.BAASUserID = da.DeviceID
		}
		h.respondDeviceLogin(w, r, da, nil, appToken)
		return
	}

	da := &db.DeviceAccount{
		DeviceID:   devID,
		BAASUserID: user.BAASUserID,
		Password:   password,
		CreatedAt:  user.CreatedAt,
	}
	if da.DeviceID == "" {
		da.DeviceID = user.BAASDeviceID
	}
	h.respondDeviceLogin(w, r, da, user, appToken)
}

func (h *Handler) respondDeviceLogin(w http.ResponseWriter, r *http.Request, da *db.DeviceAccount, u *db.User, appToken string) {
	now := time.Now().Unix()
	userIDHex := da.BAASUserID
	if u != nil {
		userIDHex = u.BAASUserID
	}

	// Sign BAAS user accessToken
	accessClaims := map[string]any{
		"sub":    userIDHex,
		"aud":    baasAudience,
		"iss":    "https://" + classicBAASHost,
		"iat":    now,
		"exp":    now + 10800,
		"jti":    randomUUIDv4(),
		"typ":    "token",
		"bs:grt": 2,
		"bs:did": da.DeviceID,
		"bs:sts": []int64{10414578180576298, 272640, 1, 0, 0, 19316357715722240, 16},
	}
	accessTok, err := h.certs.SignJWT("https://"+classicBAASHost+"/1.0.0/internal_certificates", accessClaims)
	if err != nil {
		writeBAASError(w, http.StatusInternalServerError, "internal_server_error", "Internal Server Error", err.Error(), r.URL.Path)
		return
	}

	// Sign BAAS idToken (used by NEX game servers & system services)
	idClaims := map[string]any{
		"sub":    userIDHex,
		"aud":    baasAudience,
		"iss":    "https://" + classicBAASHost,
		"iat":    now,
		"exp":    now + 10800,
		"jti":    randomUUIDv4(),
		"typ":    "id_token",
		"bs:did": da.DeviceID,
	}

	hasAppToken := strings.TrimSpace(appToken) != ""
	includeMembershipSummary := false
	if hasAppToken {
		appInfo := map[string]any{
			"ai":  "0100152000022000",
			"av":  "0000",
			"at":  now,
			"edi": db.RandomHex(16),
		}
		opp := "MEMBERSHIP_REQUIRED"
		ph := "GAME_SERVER"
		if aClaims, err := certs.ParseJWTClaims(appToken); err == nil {
			if nin, ok := aClaims["nintendo"].(map[string]any); ok {
				if ai, ok := nin["ai"].(string); ok && ai != "" {
					appInfo["ai"] = ai
				}
				if av, ok := nin["av"].(string); ok && av != "" {
					appInfo["av"] = av
				}
				if edi, ok := nin["edi"].(string); ok && edi != "" {
					appInfo["edi"] = edi
				}
				if o, ok := nin["opp"].(string); ok && o != "" {
					opp = o
				}
				if p, ok := nin["ph"].(string); ok && p != "" {
					ph = p
				} else if opp == "FREE" {
					ph = ""
				}
			}
		}
		if opp == "MEMBERSHIP_REQUIRED" && ph == "GAME_SERVER" {
			appInfo["ph"] = ph
			appInfo["opp"] = opp
			appInfo["hm"] = true
			includeMembershipSummary = true
		}
		idClaims["nintendo"] = appInfo

		// Immediately reflect active game launch in live web presence when a non-system game requests BAAS login
		if u != nil {
			if ai, _ := appInfo["ai"].(string); ai != "" && !strings.HasPrefix(strings.ToLower(ai), "010000000000") {
				_, _ = h.store.UpsertPresence(u.ID, "PLAYING", strings.ToLower(ai), strings.ToLower(ai), "{}", 0, "")
			} else if h.store.HasActiveGameSession(u.ID) {
				h.store.TouchPresence(u.ID)
			} else {
				_, _ = h.store.UpsertPresence(u.ID, "ONLINE", "", "", "{}", 0, "")
			}
		}
	} else if u != nil {
		// System/account login without a game appToken: avoid downgrading an active NEX PLAYING session
		if h.store.HasActiveGameSession(u.ID) {
			h.store.TouchPresence(u.ID)
		} else {
			_, _ = h.store.UpsertPresence(u.ID, "ONLINE", "", "", "{}", 0, "")
		}
	}

	idTok, err := h.certs.SignJWT("https://"+classicBAASHost+"/1.0.0/certificates", idClaims)
	if err != nil {
		writeBAASError(w, http.StatusInternalServerError, "internal_server_error", "Internal Server Error", err.Error(), r.URL.Path)
		return
	}

	var userObj map[string]any
	if u != nil {
		pr, _ := h.store.GetPresence(u.ID)
		userObj = h.buildUserResponse(u, pr, da.DeviceID)
		h.log.Info("BAAS", "Login OK user=%s (baas=%s dev=%s appToken=%v host=%s)", u.Username, u.BAASUserID, da.DeviceID, hasAppToken, r.Host)
	} else {
		userObj = buildUnlinkedUserJSON(da, false)
		h.log.Info("BAAS", "Login dispositivo sin vincular OK (baas=%s dev=%s host=%s)", da.BAASUserID, da.DeviceID, r.Host)
	}

	resp := map[string]any{
		"expiresIn":   10800,
		"tokenType":   "Bearer",
		"accessToken": accessTok,
		"idToken":     idTok,
		"user":        userObj,
	}
	if includeMembershipSummary {
		resp["summary"] = map[string]any{
			"nintendo": map[string]any{
				"hasMembership": true,
			},
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) deviceIDFromAuth(r *http.Request) string {
	auth := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer"))
	if auth == "" {
		return ""
	}
	claims, err := certs.ParseJWTClaims(auth)
	if err != nil {
		return ""
	}
	did, _ := claims["bs:did"].(string)
	return strings.TrimSpace(did)
}

func (h *Handler) buildUserResponse(u *db.User, pr *db.Presence, activeDevID string) map[string]any {
	extraDevs := make([]string, 0, 4)
	if das, err := h.store.ListDeviceAccountsByUserID(u.ID); err == nil {
		for _, da := range das {
			if da.DeviceID != "" {
				extraDevs = append(extraDevs, da.DeviceID)
			}
		}
	}
	return buildUserJSONWithDevices(u, pr, activeDevID, extraDevs)
}

func (h *Handler) currentUserFromAuth(r *http.Request) (*db.User, string) {
	auth := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer"))
	if auth == "" {
		return nil, ""
	}
	claims, err := certs.ParseJWTClaims(auth)
	if err != nil {
		return nil, ""
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return nil, ""
	}
	if u, err := h.store.GetUserByBAASID(sub); err == nil && u != nil {
		return u, sub
	}
	if da, err := h.store.GetDeviceAccountByBAASUserID(sub); err == nil && da != nil && da.LinkedUserID.Valid {
		if u, err := h.store.GetUserByID(da.LinkedUserID.Int64); err == nil && u != nil {
			return u, sub
		}
	}
	return nil, sub
}

func (h *Handler) resolveUser(baasID string, r *http.Request) *db.User {
	if baasID != "" {
		if u, err := h.store.GetUserByBAASID(baasID); err == nil && u != nil {
			return u
		}
		if da, err := h.store.GetDeviceAccountByBAASUserID(baasID); err == nil && da != nil && da.LinkedUserID.Valid {
			if u, err := h.store.GetUserByID(da.LinkedUserID.Int64); err == nil && u != nil {
				return u
			}
		}
	}
	u, _ := h.currentUserFromAuth(r)
	return u
}

func (h *Handler) handleSearchUsers(w http.ResponseWriter, r *http.Request) {
	fc := r.URL.Query().Get("friendCode")
	if fc == "" {
		fc = r.URL.Query().Get("friend_code")
	}
	var found []*db.User
	if fc != "" {
		if u, err := h.store.GetUserByFriendCode(fc); err == nil {
			found = append(found, u)
		}
	} else if ids := r.URL.Query().Get("id"); ids != "" {
		for _, id := range strings.Split(ids, ",") {
			if u, err := h.store.GetUserByBAASID(id); err == nil {
				found = append(found, u)
			}
		}
	}
	list := make([]map[string]any, 0, len(found))
	for _, u := range found {
		pr, _ := h.store.GetPresence(u.ID)
		list = append(list, h.buildUserResponse(u, pr, u.BAASDeviceID))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": list})
}

func (h *Handler) routeV1User(w http.ResponseWriter, r *http.Request) {
	// /1.0.0/users/<baasID>[/...]
	rest := strings.TrimPrefix(r.URL.Path, "/1.0.0/users/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeBAASError(w, http.StatusNotFound, "resource_is_not_found", "Not Found", "missing user id", r.URL.Path)
		return
	}
	baasID := parts[0]
	user := h.resolveUser(baasID, r)
	authDevID := h.deviceIDFromAuth(r)

	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			if user == nil {
				if da, err := h.store.GetDeviceAccountByBAASUserID(baasID); err == nil && da != nil {
					writeJSON(w, http.StatusOK, buildUnlinkedUserJSON(da, false))
					return
				}
				writeBAASError(w, http.StatusNotFound, "resource_is_not_found", "Not Found", "user not found", r.URL.Path)
				return
			}
			pr, _ := h.store.GetPresence(user.ID)
			devID := authDevID
			if devID == "" {
				devID = user.BAASDeviceID
			}
			writeJSON(w, http.StatusOK, h.buildUserResponse(user, pr, devID))
			return
		case http.MethodPatch:
			h.handlePatchUser(w, r, user, baasID)
			return
		case http.MethodDelete:
			if authDevID != "" {
				_ = h.store.DeleteDeviceAccount(authDevID)
			}
			if user != nil {
				_, _ = h.store.UpsertPresence(user.ID, "OFFLINE", "", "", "{}", 0, "")
				h.log.Info("BAAS", "DELETE /1.0.0/users/%s user=%s dev=%s -> 204", baasID, user.Username, authDevID)
			} else {
				h.log.Info("BAAS", "DELETE /1.0.0/users/%s dev=%s -> 204", baasID, authDevID)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}

	sub := parts[1]
	switch sub {
	case "device_accounts":
		if r.Method == http.MethodDelete && len(parts) >= 3 {
			delDevID := parts[2]
			_ = h.store.DeleteDeviceAccount(delDevID)
			if user != nil {
				_, _ = h.store.UpsertPresence(user.ID, "OFFLINE", "", "", "{}", 0, "")
				h.log.Info("BAAS", "DELETE /1.0.0/users/%s/device_accounts/%s user=%s -> 204", baasID, delDevID, user.Username)
			} else {
				h.log.Info("BAAS", "DELETE /1.0.0/users/%s/device_accounts/%s -> 204", baasID, delDevID)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPatch {
			h.handlePatchPresence(w, r, user, baasID)
			return
		}
	case "presence":
		if r.Method == http.MethodDelete {
			if user != nil {
				_, _ = h.store.UpsertPresence(user.ID, "OFFLINE", "", "", "{}", 0, "")
				h.log.Info("BAAS", "Presencia marcada OFFLINE por DELETE user=%s", user.Username)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPatch || r.Method == http.MethodPut {
			h.handlePatchPresence(w, r, user, baasID)
			return
		}
	case "link":
		h.handleLinkAccount(w, r, baasID)
		return
	case "unlink":
		if authDevID != "" {
			_ = h.store.UnlinkDeviceAccount(authDevID)
		}
		if user != nil {
			_, _ = h.store.UpsertPresence(user.ID, "OFFLINE", "", "", "{}", 0, "")
			pr, _ := h.store.GetPresence(user.ID)
			devID := authDevID
			if devID == "" {
				devID = user.BAASDeviceID
			}
			resp := h.buildUserResponse(user, pr, devID)
			// Horizon OS verifies that links.nintendoAccount is cleared after /unlink.
			if links, ok := resp["links"].(map[string]any); ok {
				delete(links, "nintendoAccount")
			}
			h.log.Info("BAAS", "POST /1.0.0/users/%s/unlink user=%s dev=%s -> 200 (nintendoAccount desvinculado)", baasID, user.Username, devID)
			writeJSON(w, http.StatusOK, resp)
			return
		}
		h.log.Info("BAAS", "POST /1.0.0/users/%s/unlink (usuario no encontrado, dev=%s) -> 200", baasID, authDevID)
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
		return
	case "generate_code":
		if user != nil {
			_, _ = h.store.RegenerateFriendCode(user.ID)
			user, _ = h.store.GetUserByID(user.ID)
			pr, _ := h.store.GetPresence(user.ID)
			devID := authDevID
			if devID == "" {
				devID = user.BAASDeviceID
			}
			writeJSON(w, http.StatusOK, h.buildUserResponse(user, pr, devID))
			return
		}
	case "blocks":
		if r.Method == http.MethodGet {
			writeJSON(w, http.StatusOK, map[string]any{"blocks": []any{}})
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case "device_histories":
		writeJSON(w, http.StatusOK, map[string]any{"deviceHistories": []any{}})
		return
	}

	h.log.Warn("BAAS", "[UNHANDLED] v1 user route %s %s", r.Method, r.URL.RequestURI())
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (h *Handler) handlePatchUser(w http.ResponseWriter, r *http.Request, user *db.User, baasID string) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 32768))
	h.log.Info("BAAS", "PATCH /1.0.0/users/%s body=%s", baasID, string(raw))
	var ops []struct {
		Op    string `json:"op"`
		Path  string `json:"path"`
		Value any    `json:"value"`
	}
	_ = json.Unmarshal(raw, &ops)

	if user == nil {
		user = h.resolveUser(baasID, r)
	}
	if user == nil {
		if da, err := h.store.GetDeviceAccountByBAASUserID(baasID); err == nil && da != nil {
			writeJSON(w, http.StatusOK, buildUnlinkedUserJSON(da, false))
			return
		}
		da := &db.DeviceAccount{
			DeviceID:   baasID,
			BAASUserID: baasID,
			CreatedAt:  time.Now().Unix(),
		}
		writeJSON(w, http.StatusOK, buildUnlinkedUserJSON(da, false))
		return
	}

	var nick, country, bday, thumb, nxAcc string
	for _, op := range ops {
		valStr, _ := op.Value.(string)
		switch op.Path {
		case "/nickname":
			nick = valStr
		case "/country":
			country = valStr
		case "/birthday":
			bday = valStr
		case "/thumbnailUrl", "/thumbnail2Url":
			if valStr != "" {
				thumb = valStr
			}
		case "/extras/self/nxAccount":
			nxAcc = valStr
		default:
			h.log.Info("BAAS", "PATCH /1.0.0/users/%s op=%s path=%s val=%v", baasID, op.Op, op.Path, op.Value)
		}
	}
	if nick != "" || country != "" || bday != "" {
		_ = h.store.UpdateUserProfile(user.ID, nick, country, bday)
	}
	if thumb != "" {
		_ = h.store.UpdateUserAvatar(user.ID, thumb)
	}
	if nxAcc != "" {
		_ = h.store.UpdateUserNXAccount(user.ID, nxAcc)
	}
	user, _ = h.store.GetUserByID(user.ID)
	h.store.TouchPresence(user.ID)
	pr, _ := h.store.GetPresence(user.ID)
	devID := h.deviceIDFromAuth(r)
	if devID == "" {
		devID = user.BAASDeviceID
	}
	writeJSON(w, http.StatusOK, h.buildUserResponse(user, pr, devID))
}

func (h *Handler) handleLinkAccount(w http.ResponseWriter, r *http.Request, baasID string) {
	_ = r.ParseForm()
	naIDToken := r.FormValue("idToken")
	idp := r.FormValue("idp")
	var user *db.User
	if claims, err := certs.ParseJWTClaims(naIDToken); err == nil {
		if sub, ok := claims["sub"].(string); ok {
			user, _ = h.store.GetUserByNASID(sub)
		}
	}
	if user == nil {
		user = h.resolveUser(baasID, r)
	}
	if user == nil {
		writeBAASError(w, http.StatusBadRequest, "linked_user_not_found", "Linked User Not Found", "account not found", r.URL.Path)
		return
	}

	devID := ""
	authTok := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer"))
	if claims, err := certs.ParseJWTClaims(authTok); err == nil {
		if did, ok := claims["bs:did"].(string); ok && did != "" {
			devID = did
		}
	}
	if devID == "" {
		if da, err := h.store.GetDeviceAccountByBAASUserID(baasID); err == nil && da != nil {
			devID = da.DeviceID
		}
	}
	if devID == "" {
		devID = user.BAASDeviceID
	}

	// Keep the newly created BAAS user ID consistent with the caller's URL & accessToken sub
	// when linking a Switch profile for the first time.
	if baasID != "" && !strings.EqualFold(baasID, user.BAASUserID) && user.NXAccount == "" {
		if err := h.store.AdoptBAASUserID(user.ID, baasID, devID); err == nil {
			if reloaded, err := h.store.GetUserByID(user.ID); err == nil && reloaded != nil {
				user = reloaded
			}
		}
	}
	if devID != "" {
		_ = h.store.LinkDeviceToUser(devID, user.ID, user.BAASUserID)
	}

	h.log.Info("BAAS", "POST /1.0.0/users/%s/link idp=%q -> vinculado a %s (baas_id=%s dev=%s)", baasID, idp, user.Username, user.BAASUserID, devID)
	pr, _ := h.store.GetPresence(user.ID)
	resp := h.buildUserResponse(user, pr, devID)
	// On first-time /link (before the Switch has uploaded its real profile/nxAccount),
	// keep extras.self empty so Horizon OS proceeds to upload its real icon and PATCH /extras/self/nxAccount.
	if user.NXAccount == "" {
		if ex, ok := resp["extras"].(map[string]any); ok {
			ex["self"] = map[string]any{}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handlePatchPresence(w http.ResponseWriter, r *http.Request, user *db.User, baasID string) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 32768))
	var ops []struct {
		Op    string `json:"op"`
		Path  string `json:"path"`
		Value any    `json:"value"`
	}
	if err := json.Unmarshal(raw, &ops); err != nil {
		h.log.Warn("BAAS", "Error parseando JSON-Patch de presencia: %v raw=%q", err, string(raw))
	}

	state := "ONLINE"
	titleID := ""
	groupID := ""
	appField := "{}"
	for _, op := range ops {
		s, _ := op.Value.(string)
		isRemove := strings.EqualFold(op.Op, "remove")
		switch op.Path {
		case "/presence/state":
			if isRemove {
				state = "OFFLINE"
			} else if s != "" {
				state = strings.ToUpper(strings.TrimSpace(s))
			}
		case "/presence/extras/friends/appInfo:appId":
			if isRemove {
				titleID = ""
			} else {
				titleID = strings.ToLower(strings.TrimSpace(s))
			}
		case "/presence/extras/friends/appInfo:presenceGroupId":
			if isRemove {
				groupID = ""
			} else {
				groupID = strings.ToLower(strings.TrimSpace(s))
			}
		case "/presence/extras/friends/appField":
			if isRemove {
				appField = "{}"
			} else if s != "" {
				appField = s
			}
		}
	}

	if user == nil {
		user, _ = h.currentUserFromAuth(r)
	}
	if user != nil {
		if titleID == "0000000000000000" {
			titleID = ""
		}
		if state == "OFFLINE" {
			titleID = ""
			groupID = ""
			appField = "{}"
		} else if titleID != "" && state == "ONLINE" {
			state = "PLAYING"
		}
		pr, _ := h.store.UpsertPresence(user.ID, state, titleID, groupID, appField, 0, "")
		titleName := h.cfg.LookupTitle(titleID).Name
		h.log.Info("BAAS", "Presencia actualizada user=%s state=%s title=%s (%s)", user.Username, state, titleID, titleName)
		devID := h.deviceIDFromAuth(r)
		if devID == "" {
			devID = user.BAASDeviceID
		}
		writeJSON(w, http.StatusOK, h.buildUserResponse(user, pr, devID))
		return
	}

	h.log.Warn("BAAS", "Presencia recibida para baasID=%s desconocido (state=%s title=%s)", baasID, state, titleID)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (h *Handler) handleImageUpload(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	var body struct {
		RawContent     string `json:"rawContent"`
		OwnerID        string `json:"ownerId"`
		AllowTransform bool   `json:"allowTransform"`
	}
	_ = json.Unmarshal(raw, &body)
	if body.OwnerID == "" {
		if u, sub := h.currentUserFromAuth(r); u != nil {
			body.OwnerID = u.BAASUserID
		} else if sub != "" {
			body.OwnerID = sub
		}
	}
	imgID := db.RandomHex(8)
	width, height := 256, 256
	decodedLen := 0
	cleanB64 := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, body.RawContent)
	if decoded, err := base64.StdEncoding.DecodeString(cleanB64); err == nil && len(decoded) > 0 {
		decodedLen = len(decoded)
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(decoded)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
			width, height = cfg.Width, cfg.Height
		}
		_ = os.WriteFile(filepath.Join(h.avatarDir, imgID+".jpg"), decoded, 0o644)
	}
	now := time.Now().Unix()
	imgURL := fmt.Sprintf("https://cdn-image-%s/1/%s", classicBAASHost, imgID)
	h.log.Info("BAAS", "POST /1.0.0/image_upload owner=%s img=%s size=%dx%d bytes=%d allowTransform=%v",
		body.OwnerID, imgID, width, height, decodedLen, body.AllowTransform)
	writeJSON(w, http.StatusOK, map[string]any{
		"id":      imgID,
		"ownerId": body.OwnerID,
		"owner":   map[string]any{"id": body.OwnerID},
		"state":   "STORED",
		"content": map[string]any{
			"id":           imgID,
			"width":        width,
			"height":       height,
			"format":       "jpg",
			"url":          imgURL,
			"urlExpiresAt": 2147483647,
		},
		"createdAt": now,
		"updatedAt": now,
	})
}

func (h *Handler) routeV2User(w http.ResponseWriter, r *http.Request) {
	// /2.0.0/users/<baasID>/friends ...
	rest := strings.TrimPrefix(r.URL.Path, "/2.0.0/users/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) < 2 {
		writeJSON(w, http.StatusOK, map[string]any{})
		return
	}
	user, _ := h.store.GetUserByBAASID(parts[0])
	if user == nil {
		user, _ = h.currentUserFromAuth(r)
	}
	if user == nil {
		writeJSON(w, http.StatusOK, map[string]any{"friends": []any{}, "friendRequests": []any{}})
		return
	}

	switch parts[1] {
	case "friends":
		if r.Method == http.MethodGet {
			h.store.TouchPresence(user.ID)
			friends, _ := h.store.ListFriends(user.ID)
			items := make([]map[string]any, 0, len(friends))
			for _, f := range friends {
				pr, _ := h.store.GetPresence(f.ID)
				items = append(items, buildFriendItemJSON(f, pr))
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"friends": items,
			})
			return
		}
		if r.Method == http.MethodDelete && len(parts) >= 3 {
			if target, err := h.store.GetUserByBAASID(parts[2]); err == nil {
				_ = h.store.RemoveFriend(user.ID, target.ID)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPatch {
			writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
			return
		}

	case "friend_requests":
		box := "inbox"
		if len(parts) >= 3 {
			box = parts[2]
		}
		var reqs []*db.FriendRequest
		if box == "outbox" {
			reqs, _ = h.store.ListFriendRequestsOutbox(user.ID)
		} else {
			reqs, _ = h.store.ListFriendRequestsInbox(user.ID)
		}
		items := make([]map[string]any, 0, len(reqs))
		for _, fr := range reqs {
			items = append(items, buildFriendRequestJSON(fr))
		}
		writeJSON(w, http.StatusOK, map[string]any{"friendRequests": items})
		return

	case "relationships":
		writeJSON(w, http.StatusOK, map[string]any{"relationship": "NONE"})
		return
	}

	h.log.Warn("BAAS", "[UNHANDLED] v2 user route %s %s", r.Method, r.URL.RequestURI())
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (h *Handler) handleCreateFriendRequest(w http.ResponseWriter, r *http.Request) {
	sender, _ := h.currentUserFromAuth(r)
	if sender == nil {
		writeBAASError(w, http.StatusUnauthorized, "invalid_token", "Token is invalid", "missing auth", r.URL.Path)
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 16384))
	var body struct {
		RecipientID string `json:"recipientId"`
		FriendCode  string `json:"friendCode"`
	}
	_ = json.Unmarshal(raw, &body)
	if body.RecipientID == "" {
		_ = r.ParseForm()
		body.RecipientID = r.FormValue("recipientId")
		body.FriendCode = r.FormValue("friendCode")
	}

	var target *db.User
	if body.RecipientID != "" {
		target, _ = h.store.GetUserByBAASID(body.RecipientID)
	}
	if target == nil && body.FriendCode != "" {
		target, _ = h.store.GetUserByFriendCode(body.FriendCode)
	}
	if target == nil {
		writeBAASError(w, http.StatusNotFound, "resource_is_not_found", "Not Found", "target user not found", r.URL.Path)
		return
	}
	fr, err := h.store.SendFriendRequest(sender.ID, target.ID)
	if err != nil {
		writeBAASError(w, http.StatusConflict, "resource_already_exists", "Conflict", err.Error(), r.URL.Path)
		return
	}
	h.log.Info("BAAS", "Solicitud de amistad #%d: %s -> %s", fr.ID, sender.Username, target.Username)
	writeJSON(w, http.StatusCreated, buildFriendRequestJSON(fr))
}

func (h *Handler) handlePatchFriendRequest(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.URL.Path, "/2.0.0/friend_requests/")
	idStr = strings.Trim(idStr, "/")
	reqID, _ := strconv.ParseInt(idStr, 10, 64)
	actor, _ := h.currentUserFromAuth(r)
	var actorID int64
	if actor != nil {
		actorID = actor.ID
	}

	raw, _ := io.ReadAll(io.LimitReader(r.Body, 16384))
	bodyLower := strings.ToLower(string(raw))
	if strings.Contains(bodyLower, "decline") || strings.Contains(bodyLower, "reject") || strings.Contains(bodyLower, "cancel") {
		_ = h.store.DeclineFriendRequest(reqID)
		h.log.Info("BAAS", "Solicitud de amistad #%d rechazada", reqID)
	} else {
		_ = h.store.AcceptFriendRequest(reqID, actorID)
		h.log.Info("BAAS", "Solicitud de amistad #%d ACEPTADA", reqID)
	}
	if fr, err := h.store.GetFriendRequest(reqID); err == nil {
		writeJSON(w, http.StatusOK, buildFriendRequestJSON(fr))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func buildUnlinkedUserJSON(da *db.DeviceAccount, includePassword bool) map[string]any {
	now := da.CreatedAt
	devObj := map[string]any{"id": da.DeviceID}
	if includePassword {
		devObj["password"] = da.Password
	}
	return map[string]any{
		"id":           da.BAASUserID,
		"etag":         fmt.Sprintf(`"%s"`, db.RandomHex(8)),
		"nickname":     "",
		"country":      "",
		"birthday":     "0000-00-00",
		"thumbnailUrl": "",
		"deviceAccounts": []map[string]any{
			devObj,
		},
		"links": map[string]any{},
		"permissions": map[string]any{
			"personalAnalytics":             true,
			"personalNotification":          true,
			"friendRequestReception":        true,
			"friends":                       "EVERYONE",
			"presence":                      "FRIENDS",
			"presenceUpdatedAt":             now,
			"personalAnalyticsUpdatedAt":    now,
			"personalNotificationUpdatedAt": now,
		},
		"extras": map[string]any{
			"self":            map[string]any{},
			"favoriteFriends": map[string]any{},
			"friends":         map[string]any{},
			"foaf":            map[string]any{},
			"everyone":        map[string]any{},
		},
		"presence": map[string]any{
			"state":     "OFFLINE",
			"extras":    map[string]any{"self": map[string]any{}, "favoriteFriends": map[string]any{}, "friends": map[string]any{}, "foaf": map[string]any{}, "everyone": map[string]any{}},
			"updatedAt": now,
			"logoutAt":  0,
		},
		"deleted":          false,
		"blocksUpdatedAt":  now,
		"friendsUpdatedAt": now,
		"createdAt":        now,
		"updatedAt":        now,
	}
}

func buildUserJSON(u *db.User, pr *db.Presence, deviceID string) map[string]any {
	return buildUserJSONWithDevices(u, pr, deviceID, nil)
}

func buildUserJSONWithDevices(u *db.User, pr *db.Presence, deviceID string, extraDevices []string) map[string]any {
	now := time.Now().Unix()
	if deviceID == "" {
		deviceID = u.BAASDeviceID
	}
	state := "OFFLINE"
	presExtras := map[string]any{}
	presUpdated := u.UpdatedAt
	if pr != nil {
		state = pr.State
		presUpdated = pr.LastSeen
		if pr.TitleID != "" {
			presExtras["appInfo:appId"] = pr.TitleID
			presExtras["appInfo:presenceGroupId"] = pr.PresenceGroupID
			if pr.PresenceGroupID == "" {
				presExtras["appInfo:presenceGroupId"] = pr.TitleID
			}
			presExtras["appField"] = pr.AppField
		}
	}

	thumbURL := u.Avatar
	thumb2URL := u.Avatar
	if thumbURL == "" {
		thumbURL = defaultAvatarURL
		thumb2URL = defaultAvatar2URL
	}
	nxAcc := u.NXAccount
	if nxAcc == "" {
		nxAcc = buildDefaultNXAccountBlob(u)
	}
	selfExtras := map[string]any{
		"nxAccount": nxAcc,
	}
	seenDev := make(map[string]struct{}, 4)
	devAccounts := make([]map[string]any, 0, 4)
	addDev := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		key := strings.ToLower(id)
		if _, exists := seenDev[key]; exists {
			return
		}
		seenDev[key] = struct{}{}
		devAccounts = append(devAccounts, map[string]any{"id": id})
	}
	addDev(deviceID)
	for _, id := range extraDevices {
		addDev(id)
	}
	addDev(u.BAASDeviceID)

	out := map[string]any{
		"id":                  u.BAASUserID,
		"etag":                fmt.Sprintf(`"%016x"`, u.UpdatedAt),
		"nickname":            u.Nickname,
		"country":             u.Country,
		"birthday":            u.Birthday,
		"thumbnailUrl":        thumbURL,
		"thumbnail2Url":       thumb2URL,
		"thumbnailUploadedAt": u.UpdatedAt,
		"deviceAccounts":      devAccounts,
		"links": map[string]any{
			"nintendoAccount": map[string]any{
				"id":        u.NASID,
				"createdAt": u.CreatedAt,
				"updatedAt": u.UpdatedAt,
			},
			"friendCode": map[string]any{
				"id":            u.FriendCode,
				"createdAt":     u.CreatedAt,
				"updatedAt":     u.UpdatedAt,
				"regenerableAt": now + 86400,
				"regenerable":   true,
			},
		},
		"permissions": map[string]any{
			"personalAnalytics":             true,
			"personalNotification":          true,
			"friendRequestReception":        true,
			"friends":                       "EVERYONE",
			"presence":                      "FRIENDS",
			"presenceUpdatedAt":             u.UpdatedAt,
			"personalAnalyticsUpdatedAt":    u.UpdatedAt,
			"personalNotificationUpdatedAt": u.UpdatedAt,
		},
		"extras": map[string]any{
			"self":            selfExtras,
			"favoriteFriends": map[string]any{},
			"friends":         map[string]any{},
			"foaf":            map[string]any{},
			"everyone":        map[string]any{},
		},
		"presence": map[string]any{
			"state": state,
			"extras": map[string]any{
				"self":            map[string]any{},
				"favoriteFriends": map[string]any{},
				"friends":         presExtras,
				"foaf":            map[string]any{},
				"everyone":        map[string]any{},
			},
			"updatedAt": presUpdated,
			"logoutAt":  0,
		},
		"deleted":          false,
		"blocksUpdatedAt":  u.UpdatedAt,
		"friendsUpdatedAt": u.UpdatedAt,
		"createdAt":        u.CreatedAt,
		"updatedAt":        u.UpdatedAt,
	}
	return out
}

func buildFriendItemJSON(f *db.User, pr *db.Presence) map[string]any {
	u := buildUserJSON(f, pr, f.BAASDeviceID)
	u["isFavoriteFriend"] = false
	u["isServiceUser"] = true
	u["friendCreatedAt"] = f.CreatedAt
	return u
}

func buildFriendRequestJSON(fr *db.FriendRequest) map[string]any {
	out := map[string]any{
		"id":        strconv.FormatInt(fr.ID, 10),
		"status":    fr.Status,
		"createdAt": fr.CreatedAt,
		"updatedAt": fr.UpdatedAt,
	}
	if fr.FromUser != nil {
		out["sender"] = map[string]any{
			"id":           fr.FromUser.BAASUserID,
			"nickname":     fr.FromUser.Nickname,
			"thumbnailUrl": fr.FromUser.Avatar,
		}
	}
	if fr.ToUser != nil {
		out["recipient"] = map[string]any{
			"id":           fr.ToUser.BAASUserID,
			"nickname":     fr.ToUser.Nickname,
			"thumbnailUrl": fr.ToUser.Avatar,
		}
	}
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeBAASError(w http.ResponseWriter, status int, errCode, title, detail, instance string) {
	writeJSON(w, status, map[string]any{
		"status":    status,
		"errorCode": errCode,
		"title":     title,
		"detail":    detail,
		"instance":  instance,
		"type":      fmt.Sprintf("https://baas.nintendo.com/errors/1.0.0/%d/%s", status, errCode),
	})
}
