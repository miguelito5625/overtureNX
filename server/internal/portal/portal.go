package portal

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/config"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
)

type Handler struct {
	cfg   *config.Config
	store *db.Store
	certs *certs.Manager
	log   *logging.Logger

	mu       sync.RWMutex
	sessions map[string]int64 // cookie token -> userID
}

func New(cfg *config.Config, store *db.Store, cm *certs.Manager, log *logging.Logger) *Handler {
	return &Handler{
		cfg:      cfg,
		store:    store,
		certs:    cm,
		log:      log,
		sessions: make(map[string]int64),
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/health":
		h.handleHealth(w, r)
	case "/":
		http.Redirect(w, r, "/friends", http.StatusFound)
	case "/register":
		if r.Method == http.MethodPost {
			h.handleRegisterPost(w, r)
		} else {
			h.renderAuthPage(w, "register", "")
		}
	case "/login":
		if r.Method == http.MethodPost {
			h.handleLoginPost(w, r)
		} else {
			h.renderAuthPage(w, "login", "")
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

func (h *Handler) currentUser(r *http.Request) *db.User {
	c, err := r.Cookie("overture_sid")
	if err != nil || c.Value == "" {
		return nil
	}
	h.mu.RLock()
	uid, ok := h.sessions[c.Value]
	h.mu.RUnlock()
	if !ok {
		return nil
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
	http.SetCookie(w, &http.Cookie{
		Name:     "overture_sid",
		Value:    sid,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   7 * 86400,
	})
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
		h.renderAuthPage(w, "register", "Completa usuario (min 3), correo valido y contrasena (min 4).")
		return
	}

	u, err := h.store.CreateUser(username, email, nickname, password, country)
	if err != nil {
		h.renderAuthPage(w, "register", "Error al registrar (usuario o correo ya existe): "+err.Error())
		return
	}
	h.log.Info("PORTAL", "Nuevo usuario registrado: %s (%s) FC=%s BAAS=%s", u.Username, u.Email, u.FriendCode, u.BAASUserID)
	h.setSession(w, u.ID)
	http.Redirect(w, r, "/friends", http.StatusFound)
}

func (h *Handler) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	login := strings.TrimSpace(r.FormValue("login"))
	password := r.FormValue("password")
	u, err := h.store.GetUserByLogin(login)
	if err != nil || !h.store.VerifyPassword(u, password) {
		h.renderAuthPage(w, "login", "Credenciales invalidas.")
		return
	}
	h.log.Info("PORTAL", "Login web exitoso: %s", u.Username)
	h.setSession(w, u.ID)
	http.Redirect(w, r, "/friends", http.StatusFound)
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("overture_sid"); err == nil {
		h.mu.Lock()
		delete(h.sessions, c.Value)
		h.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: "overture_sid", Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/login", http.StatusFound)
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
	GameName string `json:"game_name"`
	GameIcon string `json:"game_icon"`
}

func (h *Handler) enrichPresence(p db.Presence) enrichedPresence {
	info := h.cfg.LookupTitle(p.TitleID)
	if p.TitleID == "" {
		switch p.State {
		case "ONLINE":
			info = config.TitleInfo{Name: "En linea (Menu HOME)", Short: "HOME", Icon: "🟢"}
		case "INACTIVE":
			info = config.TitleInfo{Name: "Ausente", Short: "AFK", Icon: "🟡"}
		case "PLAYING":
			info = config.TitleInfo{Name: "Jugando en Switch", Short: "PLAY", Icon: "🎮"}
		}
	}
	return enrichedPresence{
		Presence: p,
		GameName: info.Name,
		GameIcon: info.Icon,
	}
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

func (h *Handler) renderAuthPage(w http.ResponseWriter, mode, errMsg string) {
	data := map[string]any{
		"ServerName": h.cfg.Server.Name,
		"Mode":       mode,
		"ErrorMsg":   errMsg,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = authPageTpl.Execute(w, data)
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
		"ServerName": h.cfg.Server.Name,
		"PublicHost": h.cfg.Server.PublicHost,
		"User":       me,
		"Presence":   enriched,
		"Inbox":      inbox,
		"FlashMsg":   r.URL.Query().Get("msg"),
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = friendsPageTpl.Execute(w, data)
}

func (h *Handler) handleLogsPage(w http.ResponseWriter, _ *http.Request) {
	data := map[string]any{"ServerName": h.cfg.Server.Name}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = logsPageTpl.Execute(w, data)
}

var authPageTpl = template.Must(template.New("auth").Parse(`<!DOCTYPE html>
<html lang="es">
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.ServerName}} — {{if eq .Mode "register"}}Registro{{else}}Iniciar sesion{{end}}</title>
<style>
  :root{--bg:#0d1117;--card:#161b26;--accent:#e60012;--text:#f0f6fc;--muted:#8b949e;--border:#2b3245}
  body{margin:0;font-family:system-ui,-apple-system,sans-serif;background:var(--bg);color:var(--text);min-height:100vh;display:flex;align-items:center;justify-content:center;padding:20px}
  .box{width:100%;max-width:440px;background:var(--card);border:1px solid var(--border);border-radius:16px;padding:28px;box-shadow:0 16px 40px rgba(0,0,0,.45)}
  h1{margin:0 0 6px;font-size:24px} .sub{color:var(--muted);font-size:14px;margin-bottom:20px}
  .err{background:#49161e;border:1px solid #ff5f74;color:#ffd2d8;padding:10px 12px;border-radius:8px;margin-bottom:14px;font-size:14px}
  label{display:block;font-size:13px;font-weight:600;margin:12px 0 6px;color:#c9d1d9}
  input{width:100%;box-sizing:border-box;padding:11px 12px;border-radius:8px;border:1px solid var(--border);background:#0b0f17;color:var(--text);font-size:15px}
  button{width:100%;margin-top:18px;padding:12px;border:0;border-radius:10px;background:var(--accent);color:#fff;font-size:16px;font-weight:700;cursor:pointer}
  button:hover{filter:brightness(1.1)}
  .links{margin-top:16px;display:flex;justify-content:space-between;font-size:13px}
  a{color:#58a6ff;text-decoration:none}
</style>
</head>
<body>
<div class="box">
  <h1>{{.ServerName}}</h1>
  <div class="sub">{{if eq .Mode "register"}}Crea tu cuenta para vincular tu Nintendo Switch{{else}}Inicia sesion en el portal de amigos{{end}}</div>
  {{if .ErrorMsg}}<div class="err">{{.ErrorMsg}}</div>{{end}}
  {{if eq .Mode "register"}}
  <form method="POST" action="/register">
    <label>Usuario</label><input name="username" required minlength="3" placeholder="ej: mario">
    <label>Apodo en Switch</label><input name="nickname" required placeholder="ej: Mario MX">
    <label>Correo electronico</label><input name="email" type="email" required placeholder="mario@amigos.local">
    <label>Contrasena</label><input name="password" type="password" required minlength="4">
    <label>Pais (codigo ISO-2)</label><input name="country" value="MX" maxlength="2">
    <button type="submit">Crear cuenta y generar Codigo de Amigo</button>
  </form>
  <div class="links"><a href="/login">Ya tengo cuenta</a><a href="/friends">Ver panel en vivo</a></div>
  {{else}}
  <form method="POST" action="/login">
    <label>Usuario o correo</label><input name="login" required>
    <label>Contrasena</label><input name="password" type="password" required>
    <button type="submit">Entrar</button>
  </form>
  <div class="links"><a href="/register">Crear cuenta nueva</a><a href="/friends">Ver panel en vivo</a></div>
  {{end}}
</div>
</body>
</html>`))

var friendsPageTpl = template.Must(template.New("friends").Parse(`<!DOCTYPE html>
<html lang="es">
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.ServerName}} — Amigos en Vivo</title>
<style>
  :root{--bg:#0d1117;--card:#161b26;--accent:#e60012;--green:#2ea043;--yellow:#d29922;--text:#f0f6fc;--muted:#8b949e;--border:#2b3245}
  body{margin:0;font-family:system-ui,-apple-system,sans-serif;background:var(--bg);color:var(--text)}
  header{background:var(--card);border-bottom:1px solid var(--border);padding:14px 24px;display:flex;flex-wrap:wrap;gap:12px;align-items:center;justify-content:space-between}
  .brand{font-size:20px;font-weight:800;display:flex;align-items:center;gap:10px}
  .dot{width:10px;height:10px;border-radius:50%;background:var(--green);display:inline-block}
  nav{display:flex;gap:12px;align-items:center;font-size:14px}
  nav a{color:#c9d1d9;text-decoration:none;padding:6px 12px;border-radius:8px;border:1px solid var(--border)}
  nav a.primary{background:var(--accent);border-color:var(--accent);color:#fff;font-weight:700}
  main{max-width:1080px;margin:24px auto;padding:0 18px;display:grid;gap:18px}
  .card{background:var(--card);border:1px solid var(--border);border-radius:14px;padding:18px}
  .grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(260px,1fr));gap:14px}
  .user-card{background:#0f1420;border:1px solid var(--border);border-radius:12px;padding:14px;display:flex;flex-direction:column;gap:6px}
  .badge{display:inline-block;padding:3px 8px;border-radius:999px;font-size:11px;font-weight:700;text-transform:uppercase}
  .b-PLAYING{background:rgba(46,160,67,.2);color:#56d364;border:1px solid #2ea043}
  .b-ONLINE{background:rgba(88,166,255,.2);color:#79c0ff;border:1px solid #388bfd}
  .b-INACTIVE{background:rgba(210,153,34,.2);color:#e3b341;border:1px solid #d29922}
  .b-OFFLINE{background:rgba(139,148,158,.15);color:#8b949e;border:1px solid #484f58}
  .fc{font-family:monospace;font-size:13px;color:#7ce8ff}
  .room{background:#231b36;border:1px solid #8957e5;color:#d2a8ff;padding:6px 8px;border-radius:8px;font-size:12px}
  .flash{background:#183324;border:1px solid #2ea043;padding:10px 14px;border-radius:10px;font-size:14px}
  form.inline{display:flex;gap:8px;flex-wrap:wrap;margin-top:8px}
  input{padding:9px 12px;border-radius:8px;border:1px solid var(--border);background:#0b0f17;color:var(--text)}
  button{padding:9px 14px;border:0;border-radius:8px;background:var(--accent);color:#fff;font-weight:700;cursor:pointer}
  button.sec{background:#2b3245}
</style>
</head>
<body>
<header>
  <div class="brand"><span class="dot"></span> {{.ServerName}}</div>
  <nav>
    <a href="/friends">Amigos en Vivo</a>
    <a href="/logs">Logs Servidor</a>
    <a href="/certs/ca.crt">Descargar CA</a>
    {{if .User}}
      <span><strong>{{.User.Nickname}}</strong> (<span class="fc">{{.User.FriendCode}}</span>)</span>
      <a href="/logout">Salir</a>
    {{else}}
      <a href="/login">Entrar</a>
      <a class="primary" href="/register">Registrarse</a>
    {{end}}
  </nav>
</header>
<main>
  {{if .FlashMsg}}<div class="flash">{{.FlashMsg}}</div>{{end}}

  {{if .User}}
  <div class="card">
    <strong>Tu perfil OvertureNX:</strong> {{.User.Nickname}} &nbsp;|&nbsp;
    Codigo de Amigo: <span class="fc">{{.User.FriendCode}}</span> &nbsp;|&nbsp;
    BAAS ID: <span class="fc">{{.User.BAASUserID}}</span>
    <form class="inline" method="POST" action="/friends/add">
      <input name="friend_code" placeholder="SW-0000-0000-0000" required>
      <button type="submit">Agregar amigo</button>
    </form>
    {{if .Inbox}}
    <div style="margin-top:12px">
      <strong>Solicitudes recibidas:</strong>
      {{range .Inbox}}
      <div style="display:flex;gap:8px;align-items:center;margin-top:6px">
        <span>{{.FromUser.Nickname}} ({{.FromUser.FriendCode}})</span>
        <form method="POST" action="/friends/accept"><input type="hidden" name="request_id" value="{{.ID}}"><button type="submit">Aceptar</button></form>
        <form method="POST" action="/friends/decline"><input type="hidden" name="request_id" value="{{.ID}}"><button class="sec" type="submit">Rechazar</button></form>
      </div>
      {{end}}
    </div>
    {{end}}
  </div>
  {{end}}

  <div class="card">
    <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:14px">
      <h2 style="margin:0;font-size:18px">Jugadores en la Red Privada (En vivo)</h2>
      <span id="sse-status" style="font-size:12px;color:#8b949e">Conectando SSE...</span>
    </div>
    <div id="grid" class="grid">
      {{range .Presence}}
      <div class="user-card" data-uid="{{.UserID}}">
        <div style="display:flex;justify-content:space-between;align-items:center">
          <strong>{{.Nickname}}</strong>
          <span class="badge b-{{.State}}">{{.State}}</span>
        </div>
        <div class="fc">{{.FriendCode}}</div>
        <div style="font-size:13px;color:#c9d1d9">{{.GameIcon}} {{.GameName}}</div>
        {{if .RoomID}}<div class="room">Sala NEX #{{.RoomID}} {{.RoomInfo}}</div>{{end}}
      </div>
      {{else}}
      <div style="color:#8b949e">Aun no hay jugadores registrados. <a href="/register" style="color:#58a6ff">Crea la primera cuenta</a>.</div>
      {{end}}
    </div>
  </div>
</main>
<script>
const grid = document.getElementById('grid');
const st = document.getElementById('sse-status');
let items = new Map();

function render() {
  if (items.size === 0) return;
  const order = {PLAYING:0, ONLINE:1, INACTIVE:2, OFFLINE:3};
  const arr = Array.from(items.values()).sort((a,b) => (order[a.state]??9) - (order[b.state]??9) || a.nickname.localeCompare(b.nickname));
  grid.innerHTML = arr.map(p => ` + "`" + `
    <div class="user-card">
      <div style="display:flex;justify-content:space-between;align-items:center">
        <strong>${esc(p.nickname)}</strong>
        <span class="badge b-${esc(p.state)}">${esc(p.state)}</span>
      </div>
      <div class="fc">${esc(p.friend_code)}</div>
      <div style="font-size:13px;color:#c9d1d9">${esc(p.game_icon || '🎮')} ${esc(p.game_name || 'Desconectado')}</div>
      ${p.room_id ? ` + "`" + `<div class="room">Sala NEX #${p.room_id} ${esc(p.room_info || '')}</div>` + "`" + ` : ''}
    </div>
  ` + "`" + `).join('');
}
function esc(s){return String(s||'').replace(/[&<>"']/g,m=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[m]));}

const ev = new EventSource('/api/presence/stream');
ev.onopen = () => { st.textContent = 'En vivo (SSE conectado)'; st.style.color = '#56d364'; };
ev.onerror = () => { st.textContent = 'Reconectando...'; st.style.color = '#e3b341'; };
ev.addEventListener('snapshot', e => {
  const arr = JSON.parse(e.data);
  items.clear();
  arr.forEach(p => items.set(p.user_id, p));
  render();
});
ev.addEventListener('update', e => {
  const p = JSON.parse(e.data);
  items.set(p.user_id, p);
  render();
});
async function pollPresence() {
  try {
    const r = await fetch('/api/presence', {cache: 'no-store'});
    if (!r.ok) return;
    const arr = await r.json();
    items.clear();
    arr.forEach(p => items.set(p.user_id, p));
    render();
  } catch (_) {}
}
setInterval(pollPresence, 5000);
</script>
</body>
</html>`))

var logsPageTpl = template.Must(template.New("logs").Parse(`<!DOCTYPE html>
<html lang="es">
<head>
<meta charset="utf-8"><title>{{.ServerName}} — Logs en Vivo</title>
<style>
  body{margin:0;background:#0a0d14;color:#d0d7de;font-family:ui-monospace,Consolas,monospace;font-size:12px}
  header{background:#161b26;padding:10px 16px;border-bottom:1px solid #2b3245;display:flex;justify-content:space-between;align-items:center}
  a{color:#58a6ff;text-decoration:none}
  #log{padding:12px 16px;white-space:pre-wrap;word-break:break-word;line-height:1.45}
  .WARN{color:#e3b341} .ERROR{color:#ff7b72} .INFO{color:#79c0ff}
</style>
</head>
<body>
<header>
  <strong>{{.ServerName}} — Consola de Logs en Vivo (logs/server.log)</strong>
  <a href="/friends">&larr; Volver al Portal</a>
</header>
<div id="log"></div>
<script>
const box = document.getElementById('log');
const es = new EventSource('/api/logs/stream');
es.onmessage = e => {
  const d = JSON.parse(e.data);
  const div = document.createElement('div');
  div.className = (d.level||'').trim();
  div.textContent = '[' + d.time + '] [' + d.level + '] [' + d.module + '] ' + d.message;
  box.appendChild(div);
  window.scrollTo(0, document.body.scrollHeight);
};
</script>
</body>
</html>`))
