package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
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
	case path == "/connect/1.0.0/qr/create":
		h.handleQRCreate(w, r)
	case path == "/connect/1.0.0/qr/status":
		h.handleQRStatus(w, r)
	case path == "/connect/1.0.0/api/token" || path == "/connect/1.0.0/api/session_token":
		h.handleToken(w, r)
	case path == "/2.0.0/users/me" || path == "/1.0.0/users/me":
		h.handleUsersMe(w, r)
	case strings.Contains(path, "/qrcode_param"):
		writeJSON(w, http.StatusOK, map[string]any{
			"url":       h.portalBaseURL() + "/login",
			"expiresIn": int(db.DefaultQRLoginTTL.Seconds()),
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
	InitialTab    string
	ErrorMsg      string
	PortalURL     string
}

var switchLoginTpl = template.Must(template.New("switch_login").Parse(`<!DOCTYPE html>
<html lang="es">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.ServerName}} - Iniciar sesión</title>
<style>
  :root { color-scheme: dark; }
  * { box-sizing: border-box; }
  body {
    margin: 0;
    min-height: 100vh;
    padding: 18px 16px;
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
    max-width: 680px;
    margin-bottom: 12px;
    padding: 9px 16px;
    border-radius: 999px;
    background: rgba(12, 10, 9, 0.62);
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
    max-width: 680px;
    background: rgba(12, 10, 9, 0.68);
    border: 1px solid rgba(68, 64, 60, 0.68);
    border-radius: 24px;
    padding: 22px 24px 20px;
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
  .card-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 14px;
    margin-bottom: 14px;
    flex-wrap: wrap;
  }
  h1 {
    margin: 0 0 4px 0;
    font-size: 23px;
    font-weight: 900;
    letter-spacing: -0.02em;
    color: #ffffff;
  }
  .sub {
    color: #a8a29e;
    font-size: 13.5px;
    margin: 0;
    line-height: 1.45;
  }
  .tabs {
    display: flex;
    gap: 6px;
    padding: 4px;
    margin-bottom: 16px;
    border-radius: 14px;
    background: rgba(12, 10, 9, 0.78);
    border: 1px solid rgba(68, 64, 60, 0.58);
  }
  .tab-btn {
    flex: 1;
    margin: 0;
    height: 42px;
    padding: 0 14px;
    border: 1px solid transparent;
    border-radius: 10px;
    background: transparent;
    color: #a8a29e;
    font-size: 14px;
    font-weight: 700;
    cursor: pointer;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
  }
  .tab-btn:hover, .tab-btn:focus {
    color: #ffffff;
    background: rgba(41, 37, 36, 0.65);
    outline: none;
  }
  .tab-btn.active {
    background: #172554;
    border-color: rgba(96, 165, 250, 0.32);
    color: #60a5fa;
  }
  .panel { display: none; }
  .panel.active { display: block; }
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
    margin: 10px 0 6px 0;
    color: #e7e5e4;
  }
  input[type=text], input[type=email], input[type=password] {
    width: 100%;
    height: 46px;
    padding: 0 14px;
    font-size: 16px;
    border-radius: 14px;
    border: 1px solid rgba(68, 64, 60, 0.75);
    background: rgba(12, 10, 9, 0.8);
    color: #ffffff;
    outline: none;
  }
  input[type=text]:focus, input[type=email]:focus, input[type=password]:focus {
    border-color: #0ab379;
    box-shadow: 0 0 0 2px rgba(10, 179, 121, 0.35);
  }
  .btn-primary {
    width: 100%;
    margin-top: 16px;
    height: 48px;
    font-size: 16px;
    font-weight: 800;
    border: none;
    border-radius: 14px;
    background: #0ab379;
    color: #041f15;
    cursor: pointer;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
  }
  .btn-primary:hover, .btn-primary:focus {
    background: #2fd898;
    outline: none;
    box-shadow: 0 0 0 2px rgba(47, 216, 152, 0.4);
  }
  .btn-secondary {
    width: 100%;
    margin-top: 10px;
    height: 46px;
    font-size: 14.5px;
    font-weight: 700;
    border-radius: 14px;
    border: 1px solid rgba(68, 64, 60, 0.75);
    background: rgba(28, 25, 23, 0.78);
    color: #2fd898;
    cursor: pointer;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
  }
  .btn-secondary:hover, .btn-secondary:focus {
    border-color: #0ab379;
    background: rgba(1, 45, 34, 0.58);
    color: #ffffff;
    outline: none;
  }
  .btn-ghost {
    height: 44px;
    padding: 0 14px;
    font-size: 14px;
    font-weight: 700;
    border-radius: 14px;
    border: 1px solid rgba(68, 64, 60, 0.75);
    background: rgba(28, 25, 23, 0.72);
    color: #e7e5e4;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 7px;
  }
  .btn-ghost:hover, .btn-ghost:focus {
    border-color: #2fd898;
    color: #ffffff;
    outline: none;
  }
  .qr-grid {
    display: flex;
    align-items: stretch;
    gap: 20px;
  }
  .qr-left {
    flex: 0 0 226px;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
  }
  .qr-frame {
    width: 218px;
    height: 218px;
    padding: 10px;
    border-radius: 18px;
    background: #ffffff;
    border: 2px solid rgba(47, 216, 152, 0.55);
    box-shadow: 0 12px 28px rgba(0, 0, 0, 0.45);
    position: relative;
    display: flex;
    align-items: center;
    justify-content: center;
    overflow: hidden;
  }
  .qr-frame.is-dim svg {
    opacity: 0.16;
  }
  .qr-svg-wrap {
    width: 100%;
    height: 100%;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .qr-svg-wrap svg {
    width: 100%;
    height: 100%;
    display: block;
  }
  .qr-overlay {
    position: absolute;
    top: 0; right: 0; bottom: 0; left: 0;
    background: rgba(12, 10, 9, 0.84);
    color: #ffffff;
    display: none;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
    padding: 14px;
    gap: 8px;
    font-size: 13.5px;
    font-weight: 700;
  }
  .qr-overlay.visible {
    display: flex;
  }
  .qr-code-pill {
    margin-top: 10px;
    padding: 6px 12px;
    border-radius: 999px;
    background: #053047;
    border: 1px solid rgba(24, 205, 248, 0.35);
    color: #18cdf8;
    font-size: 13px;
    font-weight: 800;
    letter-spacing: 0.08em;
    font-family: monospace;
  }
  .qr-right {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    justify-content: space-between;
  }
  .status-box {
    padding: 13px 14px;
    border-radius: 16px;
    border: 1px solid rgba(68, 64, 60, 0.68);
    background: rgba(12, 10, 9, 0.72);
    margin-bottom: 12px;
  }
  .status-box.st-pending {
    border-color: rgba(96, 165, 250, 0.42);
    background: rgba(23, 37, 84, 0.42);
  }
  .status-box.st-scanned {
    border-color: rgba(255, 50, 204, 0.46);
    background: rgba(87, 0, 61, 0.44);
  }
  .status-box.st-auth, .status-box.st-success {
    border-color: rgba(47, 216, 152, 0.55);
    background: rgba(1, 45, 34, 0.62);
  }
  .status-box.st-error, .status-box.st-expired {
    border-color: rgba(239, 68, 68, 0.55);
    background: rgba(69, 10, 10, 0.58);
  }
  .status-pill {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    font-size: 12px;
    font-weight: 800;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    margin-bottom: 6px;
    color: #60a5fa;
  }
  .st-scanned .status-pill { color: #ff6ad6; }
  .st-auth .status-pill, .st-success .status-pill { color: #2fd898; }
  .st-error .status-pill, .st-expired .status-pill { color: #f87171; }
  .status-dot {
    width: 8px;
    height: 8px;
    border-radius: 999px;
    background: currentColor;
  }
  .status-title {
    font-size: 16px;
    font-weight: 800;
    color: #ffffff;
    margin: 0 0 4px 0;
  }
  .status-desc {
    font-size: 13px;
    color: #e7e5e4;
    margin: 0;
    line-height: 1.42;
  }
  .qr-meta {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    margin-bottom: 10px;
    font-size: 12.5px;
    color: #a8a29e;
  }
  .timer-pill {
    padding: 4px 10px;
    border-radius: 999px;
    background: rgba(28, 25, 23, 0.85);
    border: 1px solid rgba(68, 64, 60, 0.68);
    color: #e7e5e4;
    font-family: monospace;
    font-weight: 700;
  }
  .timer-pill.low {
    border-color: rgba(234, 179, 8, 0.5);
    color: #facc15;
  }
  .qr-steps {
    margin: 0 0 12px 0;
    padding: 0;
    list-style: none;
    font-size: 12.5px;
    color: #d6d3d1;
    line-height: 1.5;
  }
  .qr-steps li {
    margin-bottom: 4px;
  }
  .qr-steps strong {
    color: #2fd898;
  }
  .qr-actions {
    display: flex;
    gap: 8px;
  }
  .qr-actions button {
    flex: 1;
    margin-top: 0;
    height: 44px;
    font-size: 13.5px;
  }
  .hint {
    margin-top: 14px;
    padding-top: 12px;
    border-top: 1px solid rgba(255, 255, 255, 0.08);
    font-size: 12px;
    color: #a8a29e;
    line-height: 1.45;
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
  @media (max-width: 600px) {
    .qr-grid { flex-direction: column; align-items: center; }
    .qr-left { flex: none; }
    .qr-right { width: 100%; }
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
    <div class="card-head">
      <div>
        <h1>Iniciar sesión</h1>
        <p class="sub">Conecta tu cuenta existente de {{.ServerName}} a esta Nintendo Switch.</p>
      </div>
    </div>

    <div class="tabs" role="tablist">
      <button id="tab-password" type="button" class="tab-btn{{if ne .InitialTab "qr"}} active{{end}}" onclick="switchTab('password')">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <rect x="3" y="11" width="18" height="11" rx="2"/>
          <path d="M7 11V7a5 5 0 0 1 10 0v4"/>
        </svg>
        <span>Contraseña</span>
      </button>
      <button id="tab-qr" type="button" class="tab-btn{{if eq .InitialTab "qr"}} active{{end}}" onclick="switchTab('qr')">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <rect x="3" y="3" width="7" height="7"/>
          <rect x="14" y="3" width="7" height="7"/>
          <rect x="3" y="14" width="7" height="7"/>
          <path d="M14 14h3v3h-3z"/>
          <path d="M20 14v3h-3"/>
          <path d="M14 20h7"/>
        </svg>
        <span>Código QR</span>
      </button>
    </div>

    {{if .ErrorMsg}}<div class="err" id="server-err">{{.ErrorMsg}}</div>{{end}}

    <div id="panel-password" class="panel{{if ne .InitialTab "qr"}} active{{end}}">
      <form method="POST" action="/connect/1.0.0/authorize" id="login-form">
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
        <button class="btn-primary" type="submit">Iniciar sesión y vincular</button>
      </form>
      <button type="button" class="btn-secondary" onclick="switchTab('qr')">
        <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <rect x="3" y="3" width="7" height="7"/>
          <rect x="14" y="3" width="7" height="7"/>
          <rect x="3" y="14" width="7" height="7"/>
          <path d="M14 14h3v3h-3z"/>
          <path d="M14 20h7"/>
        </svg>
        <span>Iniciar sesión con código QR</span>
      </button>
    </div>

    <div id="panel-qr" class="panel{{if eq .InitialTab "qr"}} active{{end}}">
      <div class="qr-grid">
        <div class="qr-left">
          <div class="qr-frame" id="qr-frame">
            <div class="qr-svg-wrap" id="qr-svg-wrap"></div>
            <div class="qr-overlay visible" id="qr-overlay">
              <span id="qr-overlay-text">Generando código QR...</span>
            </div>
          </div>
          <div class="qr-code-pill" id="qr-user-code">Código: ----</div>
        </div>

        <div class="qr-right">
          <div>
            <div class="status-box st-pending" id="qr-status-box">
              <div class="status-pill"><span class="status-dot"></span><span id="qr-status-pill">Preparando</span></div>
              <div class="status-title" id="qr-status-title">Generando código QR...</div>
              <p class="status-desc" id="qr-status-desc">Solicitando un código seguro y temporal al servidor.</p>
            </div>

            <div class="qr-meta">
              <span>Verificación segura de un solo uso</span>
              <span class="timer-pill" id="qr-timer">05:00</span>
            </div>

            <ul class="qr-steps">
              <li><strong>1.</strong> Escanea el código QR con la cámara de tu celular.</li>
              <li><strong>2.</strong> Autoriza el acceso desde el navegador de tu celular.</li>
              <li><strong>3.</strong> Esta consola iniciará sesión automáticamente.</li>
            </ul>
          </div>

          <div class="qr-actions">
            <button type="button" class="btn-primary" id="btn-qr-refresh" onclick="generateQR()">Generar nuevo QR</button>
            <button type="button" class="btn-ghost" onclick="switchTab('password')">Usar contraseña</button>
          </div>
        </div>
      </div>
    </div>

    <form method="POST" action="/connect/1.0.0/authorize" id="qr-complete-form" style="display:none">
      <input type="hidden" name="action" value="qr_complete">
      <input type="hidden" name="qr_id" id="qr-complete-id" value="">
      <input type="hidden" name="qr_secret" id="qr-complete-secret" value="">
      <input type="hidden" name="client_id" value="{{.ClientID}}">
      <input type="hidden" name="redirect_uri" value="{{.RedirectURI}}">
      <input type="hidden" name="response_type" value="{{.ResponseType}}">
      <input type="hidden" name="scope" value="{{.Scope}}">
      <input type="hidden" name="state" value="{{.State}}">
      <input type="hidden" name="session_token_code_challenge" value="{{.CodeChallenge}}">
      <input type="hidden" name="nonce" value="{{.Nonce}}">
    </form>

    <div class="hint">
      Gestiona tus amigos y estado en vivo desde <code>{{.PortalURL}}</code>
    </div>
  </div>

<script>
(function() {
  var oauthParams = {
    client_id: {{.ClientID}},
    redirect_uri: {{.RedirectURI}},
    response_type: {{.ResponseType}},
    scope: {{.Scope}},
    state: {{.State}},
    session_token_code_challenge: {{.CodeChallenge}},
    nonce: {{.Nonce}}
  };

  var qrID = "";
  var qrSecret = "";
  var pollTimer = null;
  var tickTimer = null;
  var remainingSec = 0;
  var isCompleting = false;
  var pollErrors = 0;

  function byId(id) { return document.getElementById(id); }

  function stopTimers() {
    if (pollTimer) { clearInterval(pollTimer); pollTimer = null; }
    if (tickTimer) { clearInterval(tickTimer); tickTimer = null; }
  }

  function formatTimer(sec) {
    if (sec < 0) sec = 0;
    var m = Math.floor(sec / 60);
    var s = sec % 60;
    return (m < 10 ? "0" : "") + m + ":" + (s < 10 ? "0" : "") + s;
  }

  function updateTimerUI() {
    var el = byId("qr-timer");
    if (!el) return;
    el.textContent = formatTimer(remainingSec);
    if (remainingSec > 0 && remainingSec <= 60) {
      el.className = "timer-pill low";
    } else {
      el.className = "timer-pill";
    }
  }

  function setStatus(kind, pill, title, desc, overlayText) {
    var box = byId("qr-status-box");
    var frame = byId("qr-frame");
    var ov = byId("qr-overlay");
    var ovText = byId("qr-overlay-text");
    if (box) box.className = "status-box st-" + kind;
    if (byId("qr-status-pill")) byId("qr-status-pill").textContent = pill;
    if (byId("qr-status-title")) byId("qr-status-title").textContent = title;
    if (byId("qr-status-desc")) byId("qr-status-desc").textContent = desc;
    if (overlayText) {
      if (ovText) ovText.textContent = overlayText;
      if (ov) ov.className = "qr-overlay visible";
      if (frame) frame.className = "qr-frame is-dim";
    } else {
      if (ov) ov.className = "qr-overlay";
      if (frame) frame.className = "qr-frame";
    }
  }

  function encodeForm(obj) {
    var parts = [];
    for (var k in obj) {
      if (Object.prototype.hasOwnProperty.call(obj, k)) {
        parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(obj[k] || ""));
      }
    }
    return parts.join("&");
  }

  function postForm(url, data, cb) {
    var xhr = new XMLHttpRequest();
    xhr.open("POST", url, true);
    xhr.setRequestHeader("Content-Type", "application/x-www-form-urlencoded");
    xhr.timeout = 10000;
    xhr.onreadystatechange = function() {
      if (xhr.readyState !== 4) return;
      var parsed = null;
      try { parsed = JSON.parse(xhr.responseText); } catch (e) {}
      cb(xhr.status, parsed);
    };
    xhr.onerror = function() { cb(0, null); };
    xhr.ontimeout = function() { cb(0, null); };
    xhr.send(encodeForm(data));
  }

  function pollStatus() {
    if (!qrID || !qrSecret || isCompleting) return;
    postForm("/connect/1.0.0/qr/status", { qr_id: qrID, qr_secret: qrSecret }, function(code, data) {
      if (isCompleting) return;
      if (code !== 200 || !data) {
        pollErrors++;
        if (pollErrors >= 4) {
          stopTimers();
          setStatus("error", "Error", "Error de conexión", "No se pudo consultar el estado con el servidor. Genera un nuevo QR.", "Sin conexión");
        }
        return;
      }
      pollErrors = 0;
      if (typeof data.remaining_seconds === "number") {
        remainingSec = data.remaining_seconds;
        updateTimerUI();
      }
      var st = data.status;
      if (st === "pending") {
        setStatus("pending", "Esperando escaneo", "Esperando escaneo", "Escanea el código QR con la cámara de tu celular.", "");
      } else if (st === "scanned") {
        setStatus("scanned", "Esperando autorización", "Código escaneado", "Confirma el inicio de sesión en el navegador de tu celular.", "");
      } else if (st === "authorized") {
        isCompleting = true;
        stopTimers();
        var who = data.nickname || data.username || "tu cuenta";
        setStatus("auth", "Autenticando", "Autenticando...", "Autorización confirmada para " + who + ". Validando sesión en el servidor...", "Autenticando...");
        setTimeout(function() {
          setStatus("success", "Éxito", "Inicio de sesión exitoso", "¡Bienvenido, " + who + "! Conectando tu Nintendo Switch...", "¡Listo!");
          byId("qr-complete-id").value = qrID;
          byId("qr-complete-secret").value = qrSecret;
          setTimeout(function() {
            byId("qr-complete-form").submit();
          }, 450);
        }, 350);
      } else if (st === "denied") {
        stopTimers();
        setStatus("error", "Rechazada", "Solicitud rechazada", "Se rechazó el inicio de sesión desde el celular. Genera un nuevo código QR si deseas intentarlo de nuevo.", "Solicitud rechazada");
      } else if (st === "expired" || st === "completed") {
        stopTimers();
        remainingSec = 0;
        updateTimerUI();
        setStatus("expired", "Expirado", "Solicitud expirada", "El código QR caducó o ya fue utilizado. Pulsa \"Generar nuevo QR\" para continuar.", "Código expirado");
      }
    });
  }

  window.generateQR = function() {
    stopTimers();
    isCompleting = false;
    pollErrors = 0;
    var errEl = byId("server-err");
    if (errEl) errEl.style.display = "none";

    var payload = {
      client_id: oauthParams.client_id,
      redirect_uri: oauthParams.redirect_uri,
      response_type: oauthParams.response_type,
      scope: oauthParams.scope,
      state: oauthParams.state,
      session_token_code_challenge: oauthParams.session_token_code_challenge,
      nonce: oauthParams.nonce,
      prev_qr_id: qrID,
      prev_qr_secret: qrSecret
    };

    setStatus("pending", "Generando", "Generando código QR...", "Creando un identificador temporal único en el servidor...", "Generando QR...");
    postForm("/connect/1.0.0/qr/create", payload, function(code, data) {
      if (code !== 200 || !data || !data.qr_id || !data.qr_secret || !data.qr_svg) {
        setStatus("error", "Error", "No se pudo generar el QR", "Ocurrió un error al crear la solicitud QR. Intenta nuevamente.", "Error al generar");
        return;
      }
      qrID = data.qr_id;
      qrSecret = data.qr_secret;
      remainingSec = data.expires_in || 300;
      byId("qr-svg-wrap").innerHTML = data.qr_svg;
      byId("qr-user-code").textContent = "Código: " + (data.user_code || "----");
      updateTimerUI();
      setStatus("pending", "Esperando escaneo", "Esperando escaneo", "Escanea el código QR con la cámara de tu celular.", "");

      tickTimer = setInterval(function() {
        if (isCompleting) return;
        remainingSec--;
        updateTimerUI();
        if (remainingSec <= 0) {
          stopTimers();
          setStatus("expired", "Expirado", "Solicitud expirada", "El tiempo del código QR ha terminado. Genera uno nuevo para continuar.", "Código expirado");
        }
      }, 1000);
      pollTimer = setInterval(pollStatus, 1500);
    });
  };

  window.switchTab = function(tab) {
    var isQR = (tab === "qr");
    byId("tab-password").className = "tab-btn" + (isQR ? "" : " active");
    byId("tab-qr").className = "tab-btn" + (isQR ? " active" : "");
    byId("panel-password").className = "panel" + (isQR ? "" : " active");
    byId("panel-qr").className = "panel" + (isQR ? " active" : "");
    if (isQR) {
      if (!qrID || remainingSec <= 0) {
        window.generateQR();
      } else if (!pollTimer && !isCompleting) {
        pollTimer = setInterval(pollStatus, 1500);
      }
    } else {
      stopTimers();
    }
  };

  if (byId("panel-qr").className.indexOf("active") !== -1) {
    window.generateQR();
  }
})();
</script>
</body>
</html>`))

func (h *AccountsHandler) portalBaseURL() string {
	rawHost := strings.TrimSpace(h.cfg.Server.PortalDomain)
	if rawHost == "" {
		rawHost = strings.TrimSpace(h.cfg.Server.PublicHost)
	}
	if rawHost == "" {
		rawHost = "127.0.0.1"
	}
	if strings.HasPrefix(rawHost, "http://") || strings.HasPrefix(rawHost, "https://") {
		return strings.TrimRight(rawHost, "/")
	}
	// Preserve non-default HTTP port if configured and not already in host
	host := rawHost
	if _, _, err := net.SplitHostPort(host); err != nil {
		if _, port, perr := net.SplitHostPort(strings.TrimSpace(h.cfg.Server.HTTPAddr)); perr == nil && port != "" && port != "80" {
			host = net.JoinHostPort(host, port)
		}
	}
	return "http://" + host
}

func renderQRSVG(content string) (string, error) {
	qr, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return "", err
	}
	bitmap := qr.Bitmap()
	size := len(bitmap)
	if size == 0 {
		return "", errors.New("empty qr bitmap")
	}
	var b strings.Builder
	b.Grow(size * size)
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="Código QR de inicio de sesión">`, size, size)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/>`, size, size)
	b.WriteString(`<path fill="#000000" d="`)
	for y, row := range bitmap {
		x := 0
		for x < len(row) {
			if !row[x] {
				x++
				continue
			}
			run := 1
			for x+run < len(row) && row[x+run] {
				run++
			}
			fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", x, y, run, run)
			x += run
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}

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
	codeChallenge := q.Get("session_token_code_challenge")
	if codeChallenge == "" {
		codeChallenge = q.Get("code_challenge")
	}
	initialTab := "password"
	if strings.EqualFold(q.Get("tab"), "qr") {
		initialTab = "qr"
	}

	h.log.Info("ACCOUNTS", "GET /connect/1.0.0/authorize client_id=%s resp_type=%s redirect=%s theme=%s tab=%s nonce_len=%d",
		clientID, respType, redirectURI, q.Get("theme"), initialTab, len(q.Get("nonce")))

	view := authorizeView{
		ServerName:    h.cfg.Server.Name,
		ClientID:      clientID,
		RedirectURI:   redirectURI,
		ResponseType:  respType,
		Scope:         q.Get("scope"),
		State:         q.Get("state"),
		CodeChallenge: codeChallenge,
		Nonce:         q.Get("nonce"),
		InitialTab:    initialTab,
		ErrorMsg:      errMsg,
		PortalURL:     h.portalBaseURL(),
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache")
	w.WriteHeader(http.StatusOK)
	_ = switchLoginTpl.Execute(w, view)
}

func (h *AccountsHandler) handleQRCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method_not_allowed"})
		return
	}
	var payload struct {
		ClientID      string `json:"client_id"`
		RedirectURI   string `json:"redirect_uri"`
		ResponseType  string `json:"response_type"`
		Scope         string `json:"scope"`
		State         string `json:"state"`
		CodeChallenge string `json:"session_token_code_challenge"`
		Nonce         string `json:"nonce"`
		PrevQRID      string `json:"prev_qr_id"`
		PrevQRSecret  string `json:"prev_qr_secret"`
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		_ = json.NewDecoder(r.Body).Decode(&payload)
	} else {
		_ = r.ParseForm()
		payload.ClientID = r.FormValue("client_id")
		payload.RedirectURI = r.FormValue("redirect_uri")
		payload.ResponseType = r.FormValue("response_type")
		payload.Scope = r.FormValue("scope")
		payload.State = r.FormValue("state")
		payload.CodeChallenge = r.FormValue("session_token_code_challenge")
		payload.Nonce = r.FormValue("nonce")
		payload.PrevQRID = r.FormValue("prev_qr_id")
		payload.PrevQRSecret = r.FormValue("prev_qr_secret")
	}

	// Cancel previous QR from this console if regenerating
	if payload.PrevQRID != "" && payload.PrevQRSecret != "" {
		_ = h.store.CancelQRSessionByConsole(payload.PrevQRID, payload.PrevQRSecret)
	}

	sess, err := h.store.CreateQRLoginSession(db.QRLoginParams{
		ClientID:      payload.ClientID,
		RedirectURI:   payload.RedirectURI,
		ResponseType:  payload.ResponseType,
		CodeChallenge: payload.CodeChallenge,
		Scope:         payload.Scope,
		State:         payload.State,
		Nonce:         payload.Nonce,
	}, db.DefaultQRLoginTTL)
	if err != nil {
		h.log.Error("ACCOUNTS", "Error creando sesion QR: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal_error"})
		return
	}

	qrURL := h.portalBaseURL() + "/qr/" + sess.ID
	if strings.Contains(qrURL, "127.0.0.1") || strings.Contains(strings.ToLower(qrURL), "localhost") {
		h.log.Warn("ACCOUNTS", "QR generado con host local (%s); configura server.public_host con la IP LAN o dominio accesible desde el celular.", qrURL)
	}
	svg, err := renderQRSVG(qrURL)
	if err != nil {
		h.log.Error("ACCOUNTS", "Error generando SVG QR: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "qr_render_error"})
		return
	}

	h.log.Info("ACCOUNTS", "QR login creado id=%s... code=%s url=%s ttl=%ds",
		sess.ID[:12], sess.UserCode, qrURL, int(db.DefaultQRLoginTTL.Seconds()))

	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	writeJSON(w, http.StatusOK, map[string]any{
		"qr_id":      sess.ID,
		"qr_secret":  sess.ConsoleSecret,
		"user_code":  sess.UserCode,
		"url":        qrURL,
		"qr_svg":     svg,
		"expires_in": int(sess.ExpiresAt - time.Now().Unix()),
		"status":     sess.Status,
	})
}

func (h *AccountsHandler) handleQRStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method_not_allowed"})
		return
	}
	var qrID, qrSecret string
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var body struct {
			QRID     string `json:"qr_id"`
			QRSecret string `json:"qr_secret"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		qrID = body.QRID
		qrSecret = body.QRSecret
	} else {
		_ = r.ParseForm()
		qrID = r.FormValue("qr_id")
		qrSecret = r.FormValue("qr_secret")
	}

	sess, err := h.store.GetQRLoginSession(qrID)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not_found", "status": db.QRStatusExpired})
		return
	}
	if !h.store.VerifyQRConsoleSecret(sess, qrSecret) {
		h.log.Warn("ACCOUNTS", "Intento no autorizado de consulta QR id=%s...", sess.ID[:12])
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}

	rem := sess.ExpiresAt - time.Now().Unix()
	if rem < 0 {
		rem = 0
	}
	resp := map[string]any{
		"status":            sess.Status,
		"remaining_seconds": rem,
		"user_code":         sess.UserCode,
	}
	if sess.Status == db.QRStatusAuthorized && sess.UserID.Valid {
		if u, uerr := h.store.GetUserByID(sess.UserID.Int64); uerr == nil && u != nil {
			resp["nickname"] = u.Nickname
			resp["username"] = u.Username
		}
	}

	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	writeJSON(w, http.StatusOK, resp)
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

	reRender := func(tab, msg string) {
		q := url.Values{
			"client_id":                    {clientID},
			"redirect_uri":                 {redirectURI},
			"response_type":                {respType},
			"scope":                        {scope},
			"state":                        {state},
			"session_token_code_challenge": {challenge},
			"nonce":                        {nonce},
		}
		if tab != "" {
			q.Set("tab", tab)
		}
		r.URL.RawQuery = q.Encode()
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
		h.log.Warn("ACCOUNTS", "Intento de registro bloqueado en LoginApplet (registro deshabilitado en consola)")
		reRender("password", "El registro de cuentas no está disponible desde la consola. Inicia sesión con una cuenta existente o usa el código QR.")
		return
	} else if user == nil && action == "qr_complete" {
		qrID := strings.TrimSpace(r.FormValue("qr_id"))
		qrSecret := strings.TrimSpace(r.FormValue("qr_secret"))
		qrSess, qrUser, qerr := h.store.ConsumeAuthorizedQRSession(qrID, qrSecret)
		if qerr != nil {
			h.log.Warn("ACCOUNTS", "Completado QR rechazado id=%q err=%v", qrID, qerr)
			msg := "La autorización por código QR expiró, ya fue utilizada o no es válida. Genera un nuevo código QR."
			if errors.Is(qerr, db.ErrQRInvalidSecret) {
				msg = "Autorización QR no válida para esta consola."
			}
			reRender("qr", msg)
			return
		}
		// Always bind OAuth parameters from the server-stored QR session (prevents tampering)
		user = qrUser
		clientID = qrSess.ClientID
		redirectURI = qrSess.RedirectURI
		respType = qrSess.ResponseType
		scope = qrSess.Scope
		state = qrSess.State
		challenge = qrSess.CodeChallenge
		nonce = qrSess.Nonce
		h.log.Info("ACCOUNTS", "QR login completado en consola id=%s... user=%s (nas_id=%s)", qrSess.ID[:12], user.Username, user.NASID)
	} else if user == nil {
		login := strings.TrimSpace(r.FormValue("login"))
		password := r.FormValue("password")
		user, err = h.store.GetUserByLogin(login)
		if err != nil || !h.store.VerifyPassword(user, password) {
			h.log.Warn("ACCOUNTS", "Login fallido en Web Applet para %q", login)
			reRender("password", "Correo/usuario o contraseña incorrectos.")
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
	hasCode, hasIDToken, hasToken, hasSessCode := false, false, false, false
	for _, rt := range strings.Fields(respType) {
		switch rt {
		case "code":
			hasCode = true
		case "id_token":
			hasIDToken = true
		case "token":
			hasToken = true
		case "session_token_code":
			hasSessCode = true
		}
	}
	if hasSessCode {
		params.Set("session_token_code", code)
		target := redirectURI + "#" + params.Encode()
		http.Redirect(w, r, target, http.StatusFound)
		return
	}
	if hasIDToken || hasToken {
		if hasIDToken {
			params.Set("id_token", idTok)
		}
		if hasToken {
			params.Set("access_token", accessTok)
			params.Set("token_type", "Bearer")
			params.Set("expires_in", "3600")
		}
		if hasCode {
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
