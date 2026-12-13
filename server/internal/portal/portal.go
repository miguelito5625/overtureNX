package portal

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/config"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
)

//go:embed assets/* templates/*
var webFS embed.FS

var (
	tplFuncs = template.FuncMap{
		"initial": func(s string) string {
			s = strings.TrimSpace(s)
			for _, r := range s {
				return string(unicode.ToUpper(r))
			}
			return "?"
		},
	}

	friendsPageTpl = template.Must(template.New("friends.html").Funcs(tplFuncs).ParseFS(webFS, "templates/partials.html", "templates/friends.html"))
	authPageTpl    = template.Must(template.New("auth.html").Funcs(tplFuncs).ParseFS(webFS, "templates/partials.html", "templates/auth.html"))
	logsPageTpl    = template.Must(template.New("logs.html").Funcs(tplFuncs).ParseFS(webFS, "templates/partials.html", "templates/logs.html"))
	qrAuthPageTpl  = template.Must(template.New("qr_auth.html").Funcs(tplFuncs).ParseFS(webFS, "templates/partials.html", "templates/qr_auth.html"))
)

type Handler struct {
	cfg    *config.Config
	store  *db.Store
	certs  *certs.Manager
	log    *logging.Logger
	covers *coverCache

	mu       sync.RWMutex
	sessions map[string]int64 // cookie token -> userID
}

func New(cfg *config.Config, store *db.Store, cm *certs.Manager, log *logging.Logger) *Handler {
	return &Handler{
		cfg:      cfg,
		store:    store,
		certs:    cm,
		log:      log,
		covers:   newCoverCache(cfg.Database.Path),
		sessions: make(map[string]int64),
	}
}

// SetCoverUpstream overrides the upstream cover base URL (used in automated tests).
func (h *Handler) SetCoverUpstream(baseURL string) {
	if h.covers != nil {
		h.covers.upstreamBase = baseURL
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/covers/") {
		h.handleGameCover(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/qr/") {
		h.handleQRRoute(w, r)
		return
	}
	switch r.URL.Path {
	case "/assets/themezer.css":
		h.serveEmbeddedAsset(w, "assets/themezer.css", "text/css; charset=utf-8")
	case "/assets/portal.js":
		h.serveEmbeddedAsset(w, "assets/portal.js", "application/javascript; charset=utf-8")
	case "/favicon.ico":
		h.handleFavicon(w)
	case "/health":
		h.handleHealth(w, r)
	case "/":
		http.Redirect(w, r, "/friends", http.StatusFound)
	case "/register":
		if r.Method == http.MethodPost {
			h.handleRegisterPost(w, r)
		} else {
			h.renderAuthPage(w, r, "register", "")
		}
	case "/login":
		if r.Method == http.MethodPost {
			h.handleLoginPost(w, r)
		} else {
			h.renderAuthPage(w, r, "login", "")
		}
	case "/logout":
		h.handleLogout(w, r)
	case "/friends":
		h.handleFriendsPage(w, r)
	case "/friends/add":
		if r.Method == http.MethodPost {
			h.handleAddFriend(w, r)
		} else {
			http.Redirect(w, r, "/friends", http.StatusFound)
		}
	case "/friends/accept":
		if r.Method == http.MethodPost {
			h.handleAcceptFriend(w, r)
		} else {
			http.Redirect(w, r, "/friends", http.StatusFound)
		}
	case "/friends/decline":
		if r.Method == http.MethodPost {
			h.handleDeclineFriend(w, r)
		} else {
			http.Redirect(w, r, "/friends", http.StatusFound)
		}
	case "/api/presence":
		h.handleAPIPresence(w, r)
	case "/api/presence/stream":
		h.handlePresenceSSE(w, r)
	case "/logs":
		h.handleLogsPage(w, r)
	case "/api/logs/stream":
		h.handleLogsSSE(w, r)
	case "/certs/ca.crt":
		h.handleDownloadCA(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (h *Handler) handleFavicon(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#ff00ce"/><stop offset="1" stop-color="#00d079"/></linearGradient></defs><rect width="36" height="36" rx="10" fill="url(#g)"/><rect x="7" y="12" width="22" height="12" rx="4" fill="none" stroke="#fff" stroke-width="2.2"/><line x1="11" y1="18" x2="15" y2="18" stroke="#fff" stroke-width="2.2" stroke-linecap="round"/><line x1="13" y1="16" x2="13" y2="20" stroke="#fff" stroke-width="2.2" stroke-linecap="round"/><circle cx="22" cy="17" r="1.2" fill="#fff"/><circle cx="24.5" cy="19" r="1.2" fill="#fff"/></svg>`))
}

func (h *Handler) serveEmbeddedAsset(w http.ResponseWriter, name, contentType string) {
	data, err := webFS.ReadFile(name)
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(data)
}

func (h *Handler) currentUser(r *http.Request) *db.User {
	c, err := r.Cookie("overture_sid")
	if err != nil || c.Value == "" {
		return nil
	}
	h.mu.RLock()
	uid, ok := h.sessions[c.Value]
	h.mu.RUnlock()
	if !ok {
		uid, ok = h.store.GetPortalSessionUserID(c.Value)
		if !ok {
			return nil
		}
		h.mu.Lock()
		h.sessions[c.Value] = uid
		h.mu.Unlock()
	}
	u, err := h.store.GetUserByID(uid)
	if err != nil {
		return nil
	}
	return u
}

func (h *Handler) setSession(w http.ResponseWriter, userID int64) {
	sid := db.RandomHex(24)
	h.mu.Lock()
	h.sessions[sid] = userID
	h.mu.Unlock()
	_ = h.store.SavePortalSession(sid, userID, 7*24*time.Hour)
	http.SetCookie(w, &http.Cookie{
		Name:     "overture_sid",
		Value:    sid,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   7 * 86400,
	})
}

func sanitizeNextURL(raw, fallback string) string {
	n := strings.TrimSpace(raw)
	if n == "" || !strings.HasPrefix(n, "/") || strings.HasPrefix(n, "//") || strings.ContainsAny(n, "\r\n") {
		return fallback
	}
	return n
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	users, _ := h.store.ListAllUsers()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":      "ok",
		"server_name": h.cfg.Server.Name,
		"users":       len(users),
		"time":        time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *Handler) handleDownloadCA(w http.ResponseWriter, _ *http.Request) {
	pemData, err := h.certs.CACertPEM()
	if err != nil {
		http.Error(w, "CA no disponible", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="overture-nx-ca.crt"`)
	_, _ = w.Write(pemData)
}

func (h *Handler) handleRegisterPost(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	username := strings.TrimSpace(r.FormValue("username"))
	email := strings.TrimSpace(r.FormValue("email"))
	nickname := strings.TrimSpace(r.FormValue("nickname"))
	password := r.FormValue("password")
	country := strings.ToUpper(strings.TrimSpace(r.FormValue("country")))
	if country == "" {
		country = "MX"
	}

	if len(username) < 3 || !strings.Contains(email, "@") || len(password) < 4 {
		h.renderAuthPage(w, r, "register", "Completa usuario (min 3), correo valido y contrasena (min 4).")
		return
	}

	u, err := h.store.CreateUser(username, email, nickname, password, country)
	if err != nil {
		h.renderAuthPage(w, r, "register", "Error al registrar (usuario o correo ya existe): "+err.Error())
		return
	}
	h.log.Info("PORTAL", "Nuevo usuario registrado: %s (%s) FC=%s BAAS=%s", u.Username, u.Email, u.FriendCode, u.BAASUserID)
	h.setSession(w, u.ID)
	http.Redirect(w, r, sanitizeNextURL(r.FormValue("next"), "/friends"), http.StatusFound)
}

func (h *Handler) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	login := strings.TrimSpace(r.FormValue("login"))
	password := r.FormValue("password")
	u, err := h.store.GetUserByLogin(login)
	if err != nil || !h.store.VerifyPassword(u, password) {
		h.renderAuthPage(w, r, "login", "Credenciales invalidas.")
		return
	}
	h.log.Info("PORTAL", "Login web exitoso: %s", u.Username)
	h.setSession(w, u.ID)
	http.Redirect(w, r, sanitizeNextURL(r.FormValue("next"), "/friends"), http.StatusFound)
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("overture_sid"); err == nil {
		h.mu.Lock()
		delete(h.sessions, c.Value)
		h.mu.Unlock()
		_ = h.store.DeletePortalSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: "overture_sid", Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, sanitizeNextURL(r.URL.Query().Get("next"), "/login"), http.StatusFound)
}

func (h *Handler) handleAddFriend(w http.ResponseWriter, r *http.Request) {
	me := h.currentUser(r)
	if me == nil {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	_ = r.ParseForm()
	fc := strings.TrimSpace(r.FormValue("friend_code"))
	target, err := h.store.GetUserByFriendCode(fc)
	if err != nil {
		http.Redirect(w, r, "/friends?msg=Codigo+de+amigo+no+encontrado", http.StatusFound)
		return
	}
	if _, err := h.store.SendFriendRequest(me.ID, target.ID); err != nil {
		http.Redirect(w, r, "/friends?msg="+err.Error(), http.StatusFound)
		return
	}
	h.log.Info("PORTAL", "Solicitud de amistad web: %s -> %s (%s)", me.Username, target.Username, target.FriendCode)
	http.Redirect(w, r, "/friends?msg=Solicitud+enviada+a+"+target.Nickname, http.StatusFound)
}

func (h *Handler) handleAcceptFriend(w http.ResponseWriter, r *http.Request) {
	me := h.currentUser(r)
	if me == nil {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	_ = r.ParseForm()
	id, _ := strconv.ParseInt(r.FormValue("request_id"), 10, 64)
	_ = h.store.AcceptFriendRequest(id, me.ID)
	http.Redirect(w, r, "/friends?msg=Solicitud+aceptada", http.StatusFound)
}

func (h *Handler) handleDeclineFriend(w http.ResponseWriter, r *http.Request) {
	me := h.currentUser(r)
	if me == nil {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	_ = r.ParseForm()
	id, _ := strconv.ParseInt(r.FormValue("request_id"), 10, 64)
	_ = h.store.DeclineFriendRequest(id)
	http.Redirect(w, r, "/friends?msg=Solicitud+rechazada", http.StatusFound)
}

type enrichedPresence struct {
	db.Presence
	GameName     string `json:"game_name"`
	GameIcon     string `json:"game_icon"`
	GameCoverURL string `json:"game_cover_url,omitempty"`
	GameIconURL  string `json:"game_icon_url,omitempty"`
}

func (h *Handler) enrichPresence(p db.Presence) enrichedPresence {
	if p.State == "" || p.State == "OFFLINE" {
		p.State = "OFFLINE"
		p.TitleID = ""
		p.PresenceGroupID = ""
		p.RoomID = 0
		p.RoomInfo = ""
		return enrichedPresence{
			Presence: p,
			GameName: "Desconectado",
			GameIcon: "⚫",
		}
	}
	info := h.cfg.LookupTitle(p.TitleID)
	if p.TitleID == "" {
		switch p.State {
		case "ONLINE":
			info = config.TitleInfo{Name: "En linea (Menu HOME)", Short: "HOME", Icon: "🟢"}
		case "INACTIVE":
			info = config.TitleInfo{Name: "Ausente", Short: "AFK", Icon: "🟡"}
		case "PLAYING":
			info = config.TitleInfo{Name: "Jugando en Switch", Short: "PLAY", Icon: "🎮"}
		default:
			info = config.TitleInfo{Name: "Desconectado", Short: "OFF", Icon: "⚫"}
		}
	}
	ep := enrichedPresence{
		Presence: p,
		GameName: info.Name,
		GameIcon: info.Icon,
	}
	if p.State == "PLAYING" {
		if tid, ok := normalizeGameTitleID(p.TitleID); ok {
			ep.GameCoverURL = "/api/covers/" + tid
			ep.GameIconURL = "/api/covers/" + tid + "?type=icon"
		}
	}
	return ep
}

func (h *Handler) handleAPIPresence(w http.ResponseWriter, _ *http.Request) {
	list, _ := h.store.ListAllPresence()
	out := make([]enrichedPresence, 0, len(list))
	for _, p := range list {
		out = append(out, h.enrichPresence(p))
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(out)
}

func (h *Handler) handlePresenceSSE(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE no soportado", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := h.store.SubscribePresence()
	defer h.store.UnsubscribePresence(ch)

	// Send initial full snapshot
	list, _ := h.store.ListAllPresence()
	snap := make([]enrichedPresence, 0, len(list))
	for _, p := range list {
		snap = append(snap, h.enrichPresence(p))
	}
	if data, err := json.Marshal(snap); err == nil {
		_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", data)
		fl.Flush()
	}

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case p := <-ch:
			if data, err := json.Marshal(h.enrichPresence(p)); err == nil {
				_, _ = fmt.Fprintf(w, "event: update\ndata: %s\n\n", data)
				fl.Flush()
			}
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": keepalive\n\n")
			fl.Flush()
		}
	}
}

func (h *Handler) handleLogsSSE(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE no soportado", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	for _, e := range h.log.Recent() {
		if data, err := json.Marshal(e); err == nil {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
		}
	}
	fl.Flush()

	ch := h.log.Subscribe()
	defer h.log.Unsubscribe(ch)

	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-ch:
			if data, err := json.Marshal(e); err == nil {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
				fl.Flush()
			}
		}
	}
}

func (h *Handler) renderAuthPage(w http.ResponseWriter, r *http.Request, mode, errMsg string) {
	nextVal := r.FormValue("next")
	if nextVal == "" {
		nextVal = r.URL.Query().Get("next")
	}
	nextSafe := sanitizeNextURL(nextVal, "")
	data := map[string]any{
		"ServerName":        h.cfg.Server.Name,
		"Mode":              mode,
		"Page":              mode,
		"ErrorMsg":          errMsg,
		"Next":              nextSafe,
		"User":              h.currentUser(r),
		"HasSearch":         false,
		"SearchPlaceholder": "",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = authPageTpl.Execute(w, data)
}

func (h *Handler) handleQRRoute(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("X-Frame-Options", "DENY")

	trimmed := strings.TrimPrefix(r.URL.Path, "/qr/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		h.renderQRPage(w, r, "invalid", nil, "", "")
		return
	}
	qrID := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	switch {
	case action == "" && r.Method == http.MethodGet:
		h.handleQRPageGet(w, r, qrID)
	case action == "login" && r.Method == http.MethodPost:
		h.handleQRLoginPost(w, r, qrID)
	case action == "authorize" && r.Method == http.MethodPost:
		h.handleQRAuthorizePost(w, r, qrID)
	case action == "deny" && r.Method == http.MethodPost:
		h.handleQRDenyPost(w, r, qrID)
	default:
		http.Redirect(w, r, "/qr/"+qrID, http.StatusSeeOther)
	}
}

func (h *Handler) handleQRPageGet(w http.ResponseWriter, r *http.Request, qrID string) {
	sess, err := h.store.GetQRLoginSession(qrID)
	if err != nil {
		h.log.Warn("PORTAL", "QR no encontrado id=%q", qrID)
		h.renderQRPage(w, r, "invalid", nil, "", "")
		return
	}

	switch sess.Status {
	case db.QRStatusExpired:
		h.renderQRPage(w, r, "expired", sess, "", "")
		return
	case db.QRStatusCompleted:
		h.renderQRPage(w, r, "used", sess, "", "")
		return
	case db.QRStatusDenied:
		h.renderQRPage(w, r, "denied", sess, "", "")
		return
	case db.QRStatusAuthorized:
		authName := ""
		if sess.UserID.Valid {
			if u, uerr := h.store.GetUserByID(sess.UserID.Int64); uerr == nil && u != nil {
				authName = u.Nickname
			}
		}
		h.renderQRPage(w, r, "authorized", sess, "", authName)
		return
	case db.QRStatusPending:
		if updated, uerr := h.store.MarkQRSessionScanned(qrID); uerr == nil && updated != nil {
			sess = updated
			h.log.Info("PORTAL", "QR escaneado desde navegador movil id=%s... code=%s", sess.ID[:12], sess.UserCode)
		}
		if sess.Status == db.QRStatusExpired {
			h.renderQRPage(w, r, "expired", sess, "", "")
			return
		}
	}

	if h.currentUser(r) != nil {
		h.renderQRPage(w, r, "confirm", sess, "", "")
		return
	}
	h.renderQRPage(w, r, "login", sess, "", "")
}

func (h *Handler) handleQRLoginPost(w http.ResponseWriter, r *http.Request, qrID string) {
	sess, err := h.store.GetQRLoginSession(qrID)
	if err != nil {
		h.renderQRPage(w, r, "invalid", nil, "", "")
		return
	}
	if sess.Status == db.QRStatusExpired {
		h.renderQRPage(w, r, "expired", sess, "", "")
		return
	}
	if sess.Status != db.QRStatusPending && sess.Status != db.QRStatusScanned {
		h.handleQRPageGet(w, r, qrID)
		return
	}

	_ = r.ParseForm()
	login := strings.TrimSpace(r.FormValue("login"))
	password := r.FormValue("password")
	u, uerr := h.store.GetUserByLogin(login)
	if uerr != nil || !h.store.VerifyPassword(u, password) {
		h.log.Warn("PORTAL", "Login movil QR fallido para %q (qr=%s...)", login, sess.ID[:12])
		h.renderQRPage(w, r, "login", sess, "Usuario/correo o contraseña incorrectos.", "")
		return
	}

	h.log.Info("PORTAL", "Login movil exitoso en flujo QR user=%s (qr=%s...)", u.Username, sess.ID[:12])
	h.setSession(w, u.ID)
	http.Redirect(w, r, "/qr/"+sess.ID, http.StatusSeeOther)
}

func (h *Handler) handleQRAuthorizePost(w http.ResponseWriter, r *http.Request, qrID string) {
	me := h.currentUser(r)
	if me == nil {
		http.Redirect(w, r, "/qr/"+qrID, http.StatusSeeOther)
		return
	}

	sess, err := h.store.AuthorizeQRSession(qrID, me.ID)
	if err != nil {
		h.log.Warn("PORTAL", "Autorizacion QR rechazada id=%q user=%s err=%v", qrID, me.Username, err)
		if sess == nil {
			h.renderQRPage(w, r, "invalid", nil, "", "")
			return
		}
		switch sess.Status {
		case db.QRStatusExpired:
			h.renderQRPage(w, r, "expired", sess, "", "")
		case db.QRStatusCompleted:
			h.renderQRPage(w, r, "used", sess, "", "")
		case db.QRStatusDenied:
			h.renderQRPage(w, r, "denied", sess, "", "")
		case db.QRStatusAuthorized:
			if sess.UserID.Valid && sess.UserID.Int64 == me.ID {
				h.renderQRPage(w, r, "authorized", sess, "", me.Nickname)
			} else {
				h.renderQRPage(w, r, "used", sess, "", "")
			}
		default:
			h.renderQRPage(w, r, "expired", sess, "La solicitud ya no está disponible.", "")
		}
		return
	}

	h.log.Info("PORTAL", "QR login AUTORIZADO desde movil id=%s... code=%s user=%s (id=%d)",
		sess.ID[:12], sess.UserCode, me.Username, me.ID)
	h.renderQRPage(w, r, "authorized", sess, "", me.Nickname)
}

func (h *Handler) handleQRDenyPost(w http.ResponseWriter, r *http.Request, qrID string) {
	sess, err := h.store.GetQRLoginSession(qrID)
	if err != nil {
		h.renderQRPage(w, r, "invalid", nil, "", "")
		return
	}
	if derr := h.store.DenyQRSession(qrID); derr != nil {
		h.handleQRPageGet(w, r, qrID)
		return
	}
	h.log.Info("PORTAL", "QR login RECHAZADO desde movil id=%s... code=%s", sess.ID[:12], sess.UserCode)
	h.renderQRPage(w, r, "denied", sess, "", "")
}

func (h *Handler) renderQRPage(w http.ResponseWriter, r *http.Request, state string, sess *db.QRLoginSession, errMsg, authName string) {
	var qrID, userCode string
	var rem int64
	if sess != nil {
		qrID = sess.ID
		userCode = sess.UserCode
		rem = sess.ExpiresAt - time.Now().Unix()
		if rem < 0 {
			rem = 0
		}
	}
	data := map[string]any{
		"ServerName":        h.cfg.Server.Name,
		"Page":              "qr",
		"State":             state,
		"QRID":              qrID,
		"UserCode":          userCode,
		"RemainingSeconds":  rem,
		"ErrorMsg":          errMsg,
		"AuthorizedName":    authName,
		"User":              h.currentUser(r),
		"HasSearch":         false,
		"SearchPlaceholder": "",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = qrAuthPageTpl.Execute(w, data)
}

func (h *Handler) handleFriendsPage(w http.ResponseWriter, r *http.Request) {
	me := h.currentUser(r)
	allPresence, _ := h.store.ListAllPresence()
	enriched := make([]enrichedPresence, 0, len(allPresence))
	for _, p := range allPresence {
		enriched = append(enriched, h.enrichPresence(p))
	}

	var inbox []*db.FriendRequest
	if me != nil {
		inbox, _ = h.store.ListFriendRequestsInbox(me.ID)
	}

	data := map[string]any{
		"ServerName":        h.cfg.Server.Name,
		"PublicHost":        h.cfg.Server.PublicHost,
		"Page":              "friends",
		"User":              me,
		"Presence":          enriched,
		"Inbox":             inbox,
		"FlashMsg":          r.URL.Query().Get("msg"),
		"HasSearch":         true,
		"SearchPlaceholder": "Buscar jugador o SW-...",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = friendsPageTpl.Execute(w, data)
}

func (h *Handler) handleLogsPage(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{
		"ServerName":        h.cfg.Server.Name,
		"Page":              "logs",
		"User":              h.currentUser(r),
		"HasSearch":         true,
		"SearchPlaceholder": "Filtrar logs...",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = logsPageTpl.Execute(w, data)
}
