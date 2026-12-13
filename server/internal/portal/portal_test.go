package portal

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/config"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
)

func TestPortalScreensAndAssets(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.Database.Path = filepath.Join(tmp, "portal.db")
	cfg.Certs.Dir = filepath.Join(tmp, "certs")
	cfg.Logging.File = filepath.Join(tmp, "server.log")
	cfg.Titles["0100152000022000"] = config.TitleInfo{Name: "Mario Kart 8 Deluxe", Short: "MK8D", Icon: "🏎️"}

	log, err := logging.New(cfg.Logging.File)
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}
	defer log.Close()

	store, err := db.Open(cfg.Database.Path)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	cm, err := certs.LoadOrCreate(cfg.Certs.Dir, "127.0.0.1", "", []string{"127.0.0.1", "localhost"})
	if err != nil {
		t.Fatalf("certs.LoadOrCreate: %v", err)
	}

	h := New(cfg, store, cm, log)

	// 1. Static embedded Themezer CSS, JS, and favicon
	for _, tc := range []struct {
		path string
		ct   string
		want string
	}{
		{"/assets/themezer.css", "text/css", "--tz-primary: #0ab379"},
		{"/assets/portal.js", "application/javascript", "tz-menu-popover"},
		{"/favicon.ico", "image/svg+xml", "#ff00ce"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", tc.path, rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), tc.ct) {
			t.Fatalf("GET %s unexpected Content-Type: %q", tc.path, rec.Header().Get("Content-Type"))
		}
		if !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("GET %s missing expected content %q", tc.path, tc.want)
		}
	}

	// 2. Render guest pages (/friends, /login, /register, /logs)
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/friends", "tz-player-grid"},
		{"/login", "tz-auth-card"},
		{"/register", "Crear cuenta y generar"},
		{"/logs", "tz-log-console"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", tc.path, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "/assets/themezer.css") || !strings.Contains(body, tc.want) {
			t.Fatalf("GET %s missing Themezer stylesheet or expected markup %q", tc.path, tc.want)
		}
	}

	// 3. Register + authenticated /friends render with live presence and friend request
	form := url.Values{
		"username": {"peach"},
		"nickname": {"Peach"},
		"email":    {"peach@test.local"},
		"password": {"secret123"},
		"country":  {"MX"},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/friends" {
		t.Fatalf("POST /register failed: %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected overture_sid session cookie")
	}

	u2, err := store.CreateUser("toad", "toad@test.local", "Toad", "secret123", "MX")
	if err != nil {
		t.Fatalf("CreateUser u2: %v", err)
	}
	_, _ = store.UpsertPresence(u2.ID, "PLAYING", "0100152000022000", "", "", 77, "Copa Estrella")
	u1, _ := store.GetUserByLogin("peach")
	_, _ = store.SendFriendRequest(u2.ID, u1.ID)

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/friends", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /friends (authed) = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"Peach", "Toad", "Mario Kart 8 Deluxe", "Sala NEX #77", "Solicitudes recibidas"} {
		if !strings.Contains(body, want) {
			t.Fatalf("authenticated /friends missing %q", want)
		}
	}

	// 4. Verify OFFLINE user never shows stale game name in /api/presence
	_, _ = store.UpsertPresence(u2.ID, "OFFLINE", "0100152000022000", "", "", 77, "Copa Estrella")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/presence", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/presence = %d", rec.Code)
	}
	apiBody := rec.Body.String()
	if strings.Contains(apiBody, "Mario Kart 8 Deluxe") || !strings.Contains(apiBody, `"Desconectado"`) {
		t.Fatalf("expected OFFLINE user to show Desconectado without stale game, got %s", apiBody)
	}
}
