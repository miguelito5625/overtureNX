package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/config"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
)

type AccountsHandler struct {
	cfg   *config.Config
	store *db.Store
	certs *certs.Manager
	log   *logging.Logger
}

func NewAccounts(cfg *config.Config, store *db.Store, cm *certs.Manager, log *logging.Logger) *AccountsHandler {
	return &AccountsHandler{cfg: cfg, store: store, certs: cm, log: log}
}

func (h *AccountsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	switch {
	case path == "/connect/1.0.0/authorize":
		if r.Method == http.MethodPost {
			h.handleAuthorizePost(w, r)
		} else {
			h.handleAuthorizeGet(w, r, "")
		}
	case path == "/connect/1.0.0/api/token" || path == "/connect/1.0.0/api/session_token":
		h.handleToken(w, r)
	case path == "/2.0.0/users/me" || path == "/1.0.0/users/me":
		h.handleUsersMe(w, r)
	case strings.Contains(path, "/qrcode_param"):
		writeJSON(w, http.StatusOK, map[string]any{
			"url":       fmt.Sprintf("https://%s/register", h.cfg.Server.PublicHost),
			"expiresIn": 600,
		})
	case path == "/connect/1.0.0/authorize/supervisor_consent":
		h.handleAuthorizeGet(w, r, "")
	case path == "/.well-known/jwks.json" || strings.HasSuffix(path, "/certificates"):
		writeJSON(w, http.StatusOK, h.certs.JWKS("accounts"))
	default:
		h.log.Warn("ACCOUNTS", "[UNHANDLED] host=%s %s %s", r.Host, r.Method, r.URL.RequestURI())
		if strings.Contains(strings.ToLower(r.Host), "api.accounts") {
			writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
			return
		}
		h.handleAuthorizeGet(w, r, "")
	}
}

type authorizeView struct {
	ServerName    string
	ClientID      string
	RedirectURI   string
	ResponseType  string
	Scope         string
	State         string
	CodeChallenge string
	Nonce         string
	Mode          string
	SwitchURL     string
	ErrorMsg      string
	PortalURL     string
}

var switchLoginTpl = template.Must(template.New("switch_login").Parse(`<!DOCTYPE html>
<html lang="es">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.ServerName}} - Vincular Cuenta</title>
<style>
  :root { color-scheme: dark; }
  * { box-sizing: border-box; }
  body {
    margin: 0;
    min-height: 100vh;
    padding: 20px 16px;
    background-color: #0c0a09;
    background-image:
      url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='40' height='24' viewBox='0 0 40 24'%3E%3Cpath d='M0 16 L20 4 L40 16 L40 22 L20 10 L0 22 Z' fill='%23ffffff' fill-opacity='0.045'/%3E%3C/svg%3E"),
      radial-gradient(ellipse 75% 65% at 15% 18%, rgba(7, 114, 78, 0.52) 0%, transparent 66%),
      radial-gradient(ellipse 75% 65% at 88% 14%, rgba(126, 16, 102, 0.44) 0%, transparent 64%),
      linear-gradient(135deg, #07261c 0%, #0c0a09 50%, #21081d 100%);
    color: #ffffff;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
  }
  .top-pill {
    width: 100%;
    max-width: 520px;
    margin-bottom: 14px;
    padding: 10px 16px;
    border-radius: 999px;
    background: rgba(12, 10, 9, 0.58);
    border: 1px solid rgba(68, 64, 60, 0.62);
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: 17px;
    font-weight: 800;
    letter-spacing: -0.02em;
  }
  .brand-mark {
    width: 32px;
    height: 32px;
    border-radius: 10px;
    background: linear-gradient(135deg, #ff00ce 0%, #00d079 100%);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .switch-badge {
    padding: 5px 11px;
    border-radius: 999px;
    background: #500006;
    border: 1px solid rgba(255, 89, 102, 0.38);
    color: #ff5966;
    font-size: 12px;
    font-weight: 700;
  }
  .card {
    width: 100%;
    max-width: 520px;
    background: rgba(12, 10, 9, 0.66);
    border: 1px solid rgba(68, 64, 60, 0.68);
    border-radius: 24px;
    padding: 26px 24px 22px;
    box-shadow: 0 20px 40px rgba(0, 0, 0, 0.55);
    position: relative;
    overflow: hidden;
  }
  .card-accent {
    position: absolute;
    top: 0; left: 0; right: 0;
    height: 3px;
    background: linear-gradient(90deg, #ff00ce 0%, #00d079 100%);
  }
  h1 {
    margin: 0 0 6px 0;
    font-size: 24px;
    font-weight: 900;
    letter-spacing: -0.02em;
    color: #ffffff;
  }
  .sub {
    color: #a8a29e;
    font-size: 14px;
    margin-bottom: 18px;
    line-height: 1.45;
  }
  .tabs {
    display: flex;
    gap: 6px;
    padding: 4px;
    margin-bottom: 18px;
    border-radius: 14px;
    background: rgba(12, 10, 9, 0.72);
    border: 1px solid rgba(68, 64, 60, 0.58);
  }
  .tab {
    flex: 1;
    text-align: center;
    padding: 10px 12px;
    border-radius: 10px;
    font-size: 14px;
    font-weight: 700;
    color: #a8a29e;
    text-decoration: none;
  }
  .tab.active {
    background: #172554;
    color: #60a5fa;
  }
  .err {
    background: rgba(69, 10, 10, 0.85);
    border: 1px solid rgba(239, 68, 68, 0.55);
    color: #fca5a5;
    padding: 11px 14px;
    border-radius: 12px;
    margin-bottom: 14px;
    font-size: 14px;
    font-weight: 600;
  }
  label {
    display: block;
    font-size: 13px;
    font-weight: 700;
    margin: 12px 0 6px 0;
    color: #e7e5e4;
  }
  input[type=text], input[type=email], input[type=password] {
    width: 100%;
    height: 46px;
    padding: 0 14px;
    font-size: 16px;
    border-radius: 14px;
    border: 1px solid rgba(68, 64, 60, 0.75);
    background: rgba(12, 10, 9, 0.78);
    color: #ffffff;
    outline: none;
  }
  input[type=text]:focus, input[type=email]:focus, input[type=password]:focus {
    border-color: #0ab379;
    box-shadow: 0 0 0 2px rgba(10, 179, 121, 0.35);
  }
  button {
    width: 100%;
    margin-top: 18px;
    height: 48px;
    font-size: 16px;
    font-weight: 800;
    border: none;
    border-radius: 14px;
    background: #0ab379;
    color: #041f15;
    cursor: pointer;
  }
  button:hover, button:focus {
    background: #2fd898;
  }
  .alt {
    display: block;
    text-align: center;
    margin-top: 12px;
    padding: 12px;
    border-radius: 14px;
    border: 1px solid rgba(68, 64, 60, 0.68);
    background: rgba(28, 25, 23, 0.65);
    color: #2fd898;
    text-decoration: none;
    font-size: 14px;
    font-weight: 700;
  }
  .hint {
    margin-top: 16px;
    padding-top: 14px;
    border-top: 1px solid rgba(255, 255, 255, 0.08);
    font-size: 12px;
    color: #a8a29e;
    line-height: 1.5;
    text-align: center;
  }
  code {
    background: #053047;
    border: 1px solid rgba(24, 205, 248, 0.32);
    padding: 2px 8px;
    border-radius: 8px;
    color: #18cdf8;
    font-family: monospace;
  }
</style>
</head>
<body>
  <div class="top-pill">
    <div class="brand">
      <span class="brand-mark">
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="#ffffff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
          <rect x="2" y="6" width="20" height="12" rx="4"/>
          <line x1="6" y1="12" x2="10" y2="12"/>
          <line x1="8" y1="10" x2="8" y2="14"/>
          <circle cx="15.5" cy="11" r="1" fill="#ffffff"/>
          <circle cx="17.5" cy="13" r="1" fill="#ffffff"/>
        </svg>
      </span>
      <span>{{.ServerName}}</span>
    </div>
    <span class="switch-badge">Nintendo Switch</span>
  </div>

  <div class="card">
    <div class="card-accent"></div>
    {{if eq .Mode "register"}}
    <h1>Crear cuenta</h1>
    <div class="sub">Registra una cuenta nueva y vincúlala al instante a este perfil de Nintendo Switch.</div>
    <div class="tabs">
      <a class="tab" href="{{.SwitchURL}}">Iniciar sesión</a>
      <span class="tab active">Crear cuenta</span>
    </div>
    {{if .ErrorMsg}}<div class="err">{{.ErrorMsg}}</div>{{end}}
    <form method="POST" action="/connect/1.0.0/authorize">
      <input type="hidden" name="action" value="register">
      <input type="hidden" name="client_id" value="{{.ClientID}}">
      <input type="hidden" name="redirect_uri" value="{{.RedirectURI}}">
      <input type="hidden" name="response_type" value="{{.ResponseType}}">
      <input type="hidden" name="scope" value="{{.Scope}}">
      <input type="hidden" name="state" value="{{.State}}">
      <input type="hidden" name="session_token_code_challenge" value="{{.CodeChallenge}}">
      <input type="hidden" name="nonce" value="{{.Nonce}}">
      <label for="username">Usuario</label>
      <input id="username" name="username" type="text" required placeholder="Ej: jugador1">
      <label for="email">Correo electrónico</label>
      <input id="email" name="email" type="email" required placeholder="tu@correo.com">
      <label for="password">Contraseña (mín. 4 caracteres)</label>
      <input id="password" name="password" type="password" required placeholder="Contraseña">
      <button type="submit">Crear cuenta y vincular</button>
    </form>
    <a class="alt" href="{{.SwitchURL}}">Ya tengo cuenta — Iniciar sesión</a>
    {{else}}
    <h1>Vincular perfil</h1>
    <div class="sub">Inicia sesión con tu cuenta de {{.ServerName}} para conectar tu Nintendo Switch.</div>
    <div class="tabs">
      <span class="tab active">Iniciar sesión</span>
      <a class="tab" href="{{.SwitchURL}}">Crear cuenta</a>
    </div>
    {{if .ErrorMsg}}<div class="err">{{.ErrorMsg}}</div>{{end}}
    <form method="POST" action="/connect/1.0.0/authorize">
      <input type="hidden" name="action" value="login">
      <input type="hidden" name="client_id" value="{{.ClientID}}">
      <input type="hidden" name="redirect_uri" value="{{.RedirectURI}}">
      <input type="hidden" name="response_type" value="{{.ResponseType}}">
      <input type="hidden" name="scope" value="{{.Scope}}">
      <input type="hidden" name="state" value="{{.State}}">
      <input type="hidden" name="session_token_code_challenge" value="{{.CodeChallenge}}">
      <input type="hidden" name="nonce" value="{{.Nonce}}">
      <label for="login">Correo o Usuario</label>
      <input id="login" name="login" type="text" required placeholder="tu@correo.com o usuario">
      <label for="password">Contraseña</label>
      <input id="password" name="password" type="password" required placeholder="Tu contraseña">
      <button type="submit">Vincular esta cuenta</button>
    </form>
    <a class="alt" href="{{.SwitchURL}}">No tengo cuenta — Crear una aquí</a>
    <div class="hint">
      También puedes gestionar amigos en vivo desde tu PC o móvil en <code>{{.PortalURL}}</code>
    </div>
    {{end}}
  </div>
</body>
</html>`))

func (h *AccountsHandler) handleAuthorizeGet(w http.ResponseWriter, r *http.Request, errMsg string) {
	q := r.URL.Query()
	clientID := q.Get("client_id")
	if clientID == "" {
		clientID = "6ffd70c434d303c8"
	}
	redirectURI := q.Get("redirect_uri")
	if redirectURI == "" {
		redirectURI = "nintendo://account.nx.sys"
	}
	respType := q.Get("response_type")
	if respType == "" {
		respType = "code"
	}
	portalURL := "http://" + h.cfg.Server.PublicHost
	if h.cfg.Server.PortalDomain != "" {
		portalURL = "http://" + h.cfg.Server.PortalDomain
	}
	codeChallenge := q.Get("session_token_code_challenge")
	if codeChallenge == "" {
		codeChallenge = q.Get("code_challenge")
	}
	mode := q.Get("mode")
	if mode == "" && q.Get("theme") == "register" {
		// Allow user to login directly even if they pressed "Crear cuenta", or switch with 1 tap
		mode = "login"
	}
	altMode := "register"
	if mode == "register" {
		altMode = "login"
	}
	switchParams := url.Values{
		"client_id":                    {clientID},
		"redirect_uri":                 {redirectURI},
		"response_type":                {respType},
		"scope":                        {q.Get("scope")},
		"state":                        {q.Get("state")},
		"session_token_code_challenge": {codeChallenge},
		"nonce":                        {q.Get("nonce")},
		"mode":                         {altMode},
	}

	h.log.Info("ACCOUNTS", "GET /connect/1.0.0/authorize client_id=%s resp_type=%s redirect=%s theme=%s mode=%s nonce_len=%d",
		clientID, respType, redirectURI, q.Get("theme"), mode, len(q.Get("nonce")))

	view := authorizeView{
		ServerName:    h.cfg.Server.Name,
		ClientID:      clientID,
		RedirectURI:   redirectURI,
		ResponseType:  respType,
		Scope:         q.Get("scope"),
		State:         q.Get("state"),
		CodeChallenge: codeChallenge,
		Nonce:         q.Get("nonce"),
		Mode:          mode,
		SwitchURL:     "/connect/1.0.0/authorize?" + switchParams.Encode(),
		ErrorMsg:      errMsg,
		PortalURL:     portalURL,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache")
	w.WriteHeader(http.StatusOK)
	_ = switchLoginTpl.Execute(w, view)
}

func (h *AccountsHandler) handleAuthorizePost(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	action := strings.TrimSpace(r.FormValue("action"))
	clientID := r.FormValue("client_id")
	if clientID == "" {
		clientID = "6ffd70c434d303c8"
	}
	redirectURI := r.FormValue("redirect_uri")
	if redirectURI == "" {
		redirectURI = "nintendo://account.nx.sys"
	}
	respType := r.FormValue("response_type")
	if respType == "" {
		respType = "code"
	}
	state := r.FormValue("state")
	scope := r.FormValue("scope")
	challenge := r.FormValue("session_token_code_challenge")
	nonce := r.FormValue("nonce")

	reRender := func(mode, msg string) {
		r.URL.RawQuery = url.Values{
			"client_id":                    {clientID},
			"redirect_uri":                 {redirectURI},
			"response_type":                {respType},
			"scope":                        {scope},
			"state":                        {state},
			"session_token_code_challenge": {challenge},
			"nonce":                        {nonce},
			"mode":                         {mode},
		}.Encode()
		h.handleAuthorizeGet(w, r, msg)
	}

	var user *db.User
	var err error
	// Handle silent background OAuth requests from nnAccount (e.g. prompt=none + Bearer token for e-license.nx.sys)
	if strings.EqualFold(r.FormValue("prompt"), "none") || (action == "" && r.Header.Get("Authorization") != "") {
		bearer := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer"))
		if bearer != "" {
			if claims, cerr := certs.ParseJWTClaims(bearer); cerr == nil {
				if sub, ok := claims["sub"].(string); ok && sub != "" {
					user, _ = h.store.GetUserByNASID(sub)
				}
			}
			if user == nil {
				if sess, serr := h.store.GetOAuthByAccessToken(bearer); serr == nil {
					user, _ = h.store.GetUserByID(sess.UserID)
				}
			}
		}
	}
	if user == nil && action == "register" {
		username := strings.TrimSpace(r.FormValue("username"))
		email := strings.TrimSpace(r.FormValue("email"))
		password := r.FormValue("password")
		if len(username) < 2 || !strings.Contains(email, "@") || len(password) < 4 {
			reRender("register", "Completa usuario (min. 2), correo valido y contrasena (min. 4).")
			return
		}
		user, err = h.store.CreateUser(username, email, username, password, "MX")
		if err != nil {
			h.log.Warn("ACCOUNTS", "Registro en Web Applet fallido (%s / %s): %v", username, email, err)
			reRender("register", "Ese usuario o correo ya existe. Prueba con otro o inicia sesion.")
			return
		}
		h.log.Info("ACCOUNTS", "Nueva cuenta creada desde Web Applet Switch: user=%s email=%s fc=%s", user.Username, user.Email, user.FriendCode)
	} else if user == nil {
		login := strings.TrimSpace(r.FormValue("login"))
		password := r.FormValue("password")
		user, err = h.store.GetUserByLogin(login)
		if err != nil || !h.store.VerifyPassword(user, password) {
			h.log.Warn("ACCOUNTS", "Login fallido en Web Applet para %q", login)
			reRender("login", "Correo/usuario o contrasena incorrectos.")
			return
		}
	}

	code := db.RandomHex(24)
	accessTok := h.signAccountsAccessToken(user, clientID)
	sessionTok := h.signAccountsSessionToken(user, clientID)
	idTok, _ := h.signAccountsIDToken(user, clientID, nonce, accessTok)

	now := time.Now().Unix()
	sess := &db.OAuthSession{
		Code:          code,
		UserID:        user.ID,
		ClientID:      clientID,
		RedirectURI:   redirectURI,
		CodeChallenge: challenge,
		Scope:         scope,
		State:         state,
		Nonce:         nonce,
		AccessToken:   accessTok,
		SessionToken:  sessionTok,
		IDToken:       idTok,
		ExpiresAt:     now + 86400,
		CreatedAt:     now,
	}
	if err := h.store.SaveOAuthSession(sess); err != nil {
		h.log.Error("ACCOUNTS", "Error guardando sesion OAuth: %v", err)
		http.Error(w, "Error interno", http.StatusInternalServerError)
		return
	}

	h.log.Info("ACCOUNTS", "Web Applet login OK user=%s (nas_id=%s) -> redirect=%s response_type=%s",
		user.Username, user.NASID, redirectURI, respType)

	params := url.Values{}
	if state != "" {
		params.Set("state", state)
	}
	if strings.Contains(respType, "session_token_code") {
		params.Set("session_token_code", code)
		target := redirectURI + "#" + params.Encode()
		http.Redirect(w, r, target, http.StatusFound)
		return
	}
	if strings.Contains(respType, "id_token") || strings.Contains(respType, "token") {
		params.Set("id_token", idTok)
		params.Set("access_token", accessTok)
		params.Set("token_type", "Bearer")
		params.Set("expires_in", "3600")
		if strings.Contains(respType, "code") {
			params.Set("code", code)
		}
		target := redirectURI + "#" + params.Encode()
		http.Redirect(w, r, target, http.StatusFound)
		return
	}

	// Default authorization code flow (used by Switch NxAccount `nintendo://account.nx.sys`)
	params.Set("code", code)
	sep := "?"
	if strings.Contains(redirectURI, "?") {
		sep = "&"
	}
	target := redirectURI + sep + params.Encode()
	http.Redirect(w, r, target, http.StatusFound)
}

func randomUUIDv4() string {
	h := db.RandomHex(16)
	return fmt.Sprintf("%s-%s-4%s-8%s-%s", h[0:8], h[8:12], h[13:16], h[17:20], h[20:32])
}

func computeAtHash(accessToken string) string {
	sum := sha256.Sum256([]byte(accessToken))
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}

func countryToLanguage(country string) string {
	switch strings.ToUpper(strings.TrimSpace(country)) {
	case "MX", "GT", "CO", "AR", "CL", "PE", "EC", "VE", "CR", "PA", "SV", "HN", "NI", "DO", "UY", "PY", "BO", "PR":
		return "es-MX"
	case "ES":
		return "es-ES"
	case "BR":
		return "pt-BR"
	case "PT":
		return "pt-PT"
	case "GB", "AU", "NZ", "IE":
		return "en-GB"
	case "JP":
		return "ja-JP"
	case "FR":
		return "fr-FR"
	case "DE", "AT", "CH":
		return "de-DE"
	case "IT":
		return "it-IT"
	case "NL":
		return "nl-NL"
	case "KR":
		return "ko-KR"
	case "RU":
		return "ru-RU"
	default:
		return "en-US"
	}
}

func (h *AccountsHandler) signAccountsAccessToken(u *db.User, clientID string) string {
	now := time.Now().Unix()
	claims := map[string]any{
		"iss":    "https://accounts.nintendo.com",
		"sub":    u.NASID,
		"aud":    clientID,
		"iat":    now,
		"exp":    now + 3600,
		"jti":    randomUUIDv4(),
		"typ":    "token",
		"ac:grt": 1,
		"ac:scp": []int{0, 1, 8, 9, 10, 12, 23},
	}
	tok, err := h.certs.SignJWT("https://accounts.nintendo.com/1.0.0/certificates", claims)
	if err != nil || tok == "" {
		return db.RandomHex(32)
	}
	return tok
}

func (h *AccountsHandler) signAccountsSessionToken(u *db.User, clientID string) string {
	now := time.Now().Unix()
	claims := map[string]any{
		"iss":    "https://accounts.nintendo.com",
		"sub":    u.NASID,
		"aud":    clientID,
		"iat":    now,
		"exp":    now + 365*86400,
		"jti":    randomUUIDv4(),
		"typ":    "session_token",
		"st:scp": []int{0, 1, 8, 9, 10, 12, 23},
	}
	tok, err := h.certs.SignJWT("https://accounts.nintendo.com/1.0.0/certificates", claims)
	if err != nil || tok == "" {
		return db.RandomHex(32)
	}
	return tok
}

func (h *AccountsHandler) signAccountsIDToken(u *db.User, clientID, nonce, accessToken string) (string, error) {
	now := time.Now().Unix()
	claims := map[string]any{
		"iss":       "https://accounts.nintendo.com",
		"sub":       u.NASID,
		"aud":       clientID,
		"iat":       now,
		"exp":       now + 86400,
		"auth_time": now,
		"jti":       randomUUIDv4(),
		"typ":       "id_token",
		"country":   u.Country,
	}
	if accessToken != "" {
		claims["at_hash"] = computeAtHash(accessToken)
	}
	if nonce != "" {
		claims["nonce"] = nonce
	}
	return h.certs.SignJWT("https://accounts.nintendo.com/1.0.0/certificates", claims)
}

func (h *AccountsHandler) handleToken(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	grantType := r.FormValue("grant_type")
	code := r.FormValue("code")
	if code == "" {
		code = r.FormValue("session_token_code")
	}
	sessionTok := r.FormValue("session_token")
	refreshTok := r.FormValue("refresh_token")
	clientID := r.FormValue("client_id")
	if clientID == "" {
		clientID = "6ffd70c434d303c8"
	}
	reqScopeRaw := strings.TrimSpace(r.FormValue("scope"))

	var sess *db.OAuthSession
	var err error
	if code != "" {
		sess, err = h.store.GetOAuthByCode(code)
	} else if sessionTok != "" {
		sess, err = h.store.GetOAuthByAccessToken(sessionTok)
	} else if refreshTok != "" {
		sess, err = h.store.GetOAuthByAccessToken(refreshTok)
	}

	var user *db.User
	if err == nil && sess != nil {
		user, _ = h.store.GetUserByID(sess.UserID)
	}
	// Fallback: resolve user from JWT subject on refresh_token/session_token
	if user == nil {
		tokCandidate := refreshTok
		if tokCandidate == "" {
			tokCandidate = sessionTok
		}
		if tokCandidate != "" {
			if claims, cerr := certs.ParseJWTClaims(tokCandidate); cerr == nil {
				if sub, ok := claims["sub"].(string); ok && sub != "" {
					user, _ = h.store.GetUserByNASID(sub)
				}
			}
		}
	}
	if user == nil {
		h.log.Warn("ACCOUNTS", "Token exchange sin sesion previa (grant_type=%s code=%q)", grantType, code)
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":             "invalid_grant",
			"error_description": "Authorization code or session token not found.",
		})
		return
	}

	nonce := ""
	if sess != nil {
		nonce = sess.Nonce
	}
	newAccess := h.signAccountsAccessToken(user, clientID)
	idTok, _ := h.signAccountsIDToken(user, clientID, nonce, newAccess)
	now := time.Now().Unix()

	if sess == nil {
		sess = &db.OAuthSession{
			Code:         db.RandomHex(24),
			UserID:       user.ID,
			ClientID:     clientID,
			RedirectURI:  "nintendo://account.nx.sys",
			Scope:        reqScopeRaw,
			AccessToken:  newAccess,
			SessionToken: h.signAccountsSessionToken(user, clientID),
			IDToken:      idTok,
			ExpiresAt:    now + 86400,
			CreatedAt:    now,
		}
	} else {
		sess.AccessToken = newAccess
		sess.IDToken = idTok
		if sess.SessionToken == "" {
			sess.SessionToken = h.signAccountsSessionToken(user, clientID)
		}
		sess.ExpiresAt = now + 86400
	}
	_ = h.store.SaveOAuthSession(sess)

	scopes := strings.Fields(reqScopeRaw)
	if len(scopes) == 0 {
		scopes = []string{
			"openid", "offline", "napps", "urn:oauth:init-sso",
			"user", "user.birthday", "user.email",
			"user.links", "user.links[].id", "user.loginId",
			"user.screenName", "user.terms",
		}
	}

	h.log.Info("ACCOUNTS", "OAuth token emitido para user=%s (nas_id=%s, grant=%s, scopes=%d)", user.Username, user.NASID, grantType, len(scopes))
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  newAccess,
		"token_type":    "Bearer",
		"expires_in":    3600,
		"refresh_token": sess.SessionToken,
		"session_token": sess.SessionToken,
		"id_token":      idTok,
		"user_id":       user.NASID,
		"scope":         scopes,
	})
}

func (h *AccountsHandler) handleUsersMe(w http.ResponseWriter, r *http.Request) {
	authHdr := r.Header.Get("Authorization")
	tok := strings.TrimSpace(strings.TrimPrefix(authHdr, "Bearer"))

	var u *db.User
	if sess, err := h.store.GetOAuthByAccessToken(tok); err == nil && sess != nil {
		u, _ = h.store.GetUserByID(sess.UserID)
	}
	if u == nil && tok != "" {
		if claims, err := certs.ParseJWTClaims(tok); err == nil {
			if sub, ok := claims["sub"].(string); ok && sub != "" {
				u, _ = h.store.GetUserByNASID(sub)
			}
		}
	}
	if u == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error":             "invalid_token",
			"error_description": "The access token is invalid.",
		})
		return
	}

	lang := countryToLanguage(u.Country)
	updatedAt := u.UpdatedAt
	if updatedAt == 0 {
		updatedAt = time.Now().Unix()
	}

	h.log.Info("ACCOUNTS", "GET /2.0.0/users/me -> user=%s (nas_id=%s country=%s lang=%s acceptLang=%q)",
		u.Username, u.NASID, u.Country, lang, r.Header.Get("Accept-Language"))
	w.Header().Set("ETag", fmt.Sprintf(`"%016x"`, updatedAt))
	writeJSON(w, http.StatusOK, map[string]any{
		"id":                 u.NASID,
		"nickname":           u.Nickname,
		"screenName":         u.Username,
		"loginId":            u.Username,
		"email":              u.Email,
		"emailVerified":      true,
		"phoneNumberEnabled": false,
		"iconUri":            "",
		"country":            u.Country,
		"region":             nil,
		"language":           lang,
		"birthday":           u.Birthday,
		"gender":             "unknown",
		"isChild":            false,
		"timezone": map[string]any{
			"id":               "America/Mexico_City",
			"name":             "America/Mexico_City",
			"utcOffset":        "-06:00",
			"utcOffsetSeconds": -21600,
		},
		"links": map[string]any{
			"nintendoNetwork": nil,
			"twitter":         nil,
			"facebook":        nil,
			"google":          nil,
			"apple":           nil,
		},
		"mii":           nil,
		"candidateMiis": []any{},
		"emailOptedIn":  false,
		"emailOptedInUpdatedAt": updatedAt,
		"eachEmailOptedIn": map[string]any{
			"survey": map[string]any{"optedIn": false, "updatedAt": updatedAt},
			"deals":  map[string]any{"optedIn": false, "updatedAt": updatedAt},
		},
		"clientFriendsOptedIn":          true,
		"clientFriendsOptedInUpdatedAt": updatedAt,
		"analyticsOptedIn":              false,
		"analyticsOptedInUpdatedAt":     updatedAt,
		"analyticsPermissions": map[string]any{
			"internalAnalysis": map[string]any{"permitted": false, "updatedAt": updatedAt},
			"targetMarketing":  map[string]any{"permitted": false, "updatedAt": updatedAt},
		},
		"createdAt": u.CreatedAt,
		"updatedAt": updatedAt,
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
