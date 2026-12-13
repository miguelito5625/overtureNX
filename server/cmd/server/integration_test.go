package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"overture-nx/server/internal/auth"
	"overture-nx/server/internal/baas"
	"overture-nx/server/internal/certs"
	"overture-nx/server/internal/config"
	"overture-nx/server/internal/db"
	"overture-nx/server/internal/logging"
	"overture-nx/server/internal/nex"
	"overture-nx/server/internal/nex/games/mk8d"
	"overture-nx/server/internal/nncs"
	"overture-nx/server/internal/portal"
	"overture-nx/server/internal/stubs"
)

func setupTestEnv(t *testing.T) (*config.Config, *db.Store, *certs.Manager, *logging.Logger) {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.Database.Path = filepath.Join(tmp, "test.db")
	cfg.Certs.Dir = filepath.Join(tmp, "certs")
	cfg.Logging.File = filepath.Join(tmp, "server.log")
	cfg.Titles["0100152000022000"] = config.TitleInfo{Name: "Mario Kart 8 Deluxe", Short: "MK8D", Icon: "🏎️"}

	log, err := logging.New(cfg.Logging.File)
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}
	t.Cleanup(log.Close)

	store, err := db.Open(cfg.Database.Path)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cm, err := certs.LoadOrCreate(cfg.Certs.Dir, "127.0.0.1", "", []string{"127.0.0.1", "localhost"})
	if err != nil {
		t.Fatalf("certs.LoadOrCreate: %v", err)
	}
	return cfg, store, cm, log
}

func TestSwitchAuthBAASAndPortalFlow(t *testing.T) {
	cfg, store, cm, log := setupTestEnv(t)

	// 1. Register 2 users via Portal
	u1, err := store.CreateUser("mario", "mario@test.local", "Mario", "secret123", "MX")
	if err != nil {
		t.Fatalf("CreateUser u1: %v", err)
	}
	u2, err := store.CreateUser("luigi", "luigi@test.local", "Luigi", "secret123", "MX")
	if err != nil {
		t.Fatalf("CreateUser u2: %v", err)
	}

	// 2. DAuth v8 (fw 23.0.1 batch JSON)
	dauthH := auth.NewDAuth(cm, log)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "https://dauth-lp1.ndas.srv.nintendo.net/v8/challenge", strings.NewReader("key_generation=23"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	dauthH.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"challenge"`) {
		t.Fatalf("dauth challenge failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	v8Body := `{"system_version":"00170001","fw_revision":"198d3f45b4044350ef6de12b8803f8774518800c","ist":false,"token_requests":[{"client_id":"8f849b5d34778d8e"},{"client_id":"81333c548b2e876d"}],"key_generation":23,"challenge":"abc","mac":"xyz"}`
	req = httptest.NewRequest(http.MethodPost, "https://dauth-lp1.ndas.srv.nintendo.net/v8/device_auth_tokens", strings.NewReader(v8Body))
	req.Header.Set("Content-Type", "application/json")
	dauthH.ServeHTTP(rec, req)
	var dauthResp struct {
		Results []struct {
			ClientID        string `json:"client_id"`
			DeviceAuthToken string `json:"device_auth_token"`
		} `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &dauthResp); err != nil || len(dauthResp.Results) != 2 {
		t.Fatalf("dauth v8 failed: %d %s", rec.Code, rec.Body.String())
	}
	devToken := dauthResp.Results[0].DeviceAuthToken

	// 3. AAuth v5 (aauth.hac.lp1.ndas.srv.nintendo.net)
	aauthH := auth.NewAAuth(cm, log)
	rec = httptest.NewRecorder()
	form := url.Values{
		"application_id":      {"0100152000022000"},
		"application_version": {"00030000"},
		"device_auth_token":   {devToken},
		"auth_type":           {"DIGITAL"},
	}
	req = httptest.NewRequest(http.MethodPost, "https://aauth.hac.lp1.ndas.srv.nintendo.net/v5/application_auth_token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	aauthH.ServeHTTP(rec, req)
	var aauthResp struct {
		ApplicationAuthToken string `json:"application_auth_token"`
		OnlinePlayPolicy     string `json:"online_play_policy"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &aauthResp); err != nil || aauthResp.ApplicationAuthToken == "" {
		t.Fatalf("aauth v5 failed: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Accounts Web Applet OAuth flow
	accH := auth.NewAccounts(cfg, store, cm, log)
	rec = httptest.NewRecorder()
	loginForm := url.Values{
		"login":         {"mario@test.local"},
		"password":      {"secret123"},
		"client_id":     {"6ffd70c434d303c8"},
		"redirect_uri":  {"nintendo://account.nx.sys"},
		"response_type": {"code"},
		"state":         {"st123"},
		"nonce":         {"nonce-xyz-23"},
	}
	req = httptest.NewRequest(http.MethodPost, "https://accounts.nintendo.com/connect/1.0.0/authorize", strings.NewReader(loginForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	accH.ServeHTTP(rec, req)
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusFound || !strings.HasPrefix(loc, "nintendo://account.nx.sys?") {
		t.Fatalf("accounts authorize redirect failed: %d loc=%q", rec.Code, loc)
	}
	parsedLoc, _ := url.Parse(loc)
	code := parsedLoc.Query().Get("code")

	rec = httptest.NewRecorder()
	fw23Scope := "openid offline napps urn:oauth:init-sso user user.birthday user.email user.links user.links[].id user.loginId user.screenName user.terms"
	tokForm := url.Values{
		"grant_type": {"authorization_code"},
		"code":       {code},
		"client_id":  {"6ffd70c434d303c8"},
		"scope":      {fw23Scope},
	}
	req = httptest.NewRequest(http.MethodPost, "https://accounts.nintendo.com/connect/1.0.0/api/token", strings.NewReader(tokForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	accH.ServeHTTP(rec, req)
	var tokResp struct {
		AccessToken string   `json:"access_token"`
		IDToken     string   `json:"id_token"`
		Scope       []string `json:"scope"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tokResp); err != nil || tokResp.IDToken == "" || len(tokResp.Scope) != 12 {
		t.Fatalf("accounts token failed: %d %s", rec.Code, rec.Body.String())
	}
	if claims, err := certs.ParseJWTClaims(tokResp.IDToken); err != nil || claims["nonce"] != "nonce-xyz-23" || claims["typ"] != "id_token" || claims["at_hash"] == "" || claims["country"] != "MX" {
		t.Fatalf("accounts id_token missing expected claims: err=%v claims=%+v", err, claims)
	}

	// 4b. GET api.accounts.nintendo.com/2.0.0/users/me (Switch FW 23.0.1 profile schema)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "https://api.accounts.nintendo.com/2.0.0/users/me", nil)
	req.Header.Set("Authorization", "Bearer "+tokResp.AccessToken)
	accH.ServeHTTP(rec, req)
	var meResp map[string]any
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &meResp) != nil {
		t.Fatalf("users/me failed: %d %s", rec.Code, rec.Body.String())
	}
	for _, k := range []string{"id", "nickname", "screenName", "loginId", "email", "country", "language", "timezone", "links", "eachEmailOptedIn", "analyticsPermissions", "clientFriendsOptedIn", "emailOptedInUpdatedAt"} {
		if _, ok := meResp[k]; !ok {
			t.Fatalf("users/me missing required key %q: %s", k, rec.Body.String())
		}
	}
	if meResp["language"] != "es-MX" {
		t.Fatalf("users/me unexpected language=%v", meResp["language"])
	}
	if _, ok := meResp["links"].(map[string]any); !ok {
		t.Fatalf("users/me links must be a JSON object, got %T", meResp["links"])
	}

	// 5. BAAS lifecycle on m-lp1.baas.nintendo.com (fw 21.0.0-23.0.1)
	baasH := baas.New(cfg, store, cm, log)

	// 5a. Application token
	rec = httptest.NewRecorder()
	appForm := url.Values{"grantType": {"public_client"}, "assertion": {devToken}}
	req = httptest.NewRequest(http.MethodPost, "https://m-lp1.baas.nintendo.com/1.0.0/application/token", strings.NewReader(appForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	baasH.ServeHTTP(rec, req)
	var appTokResp struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &appTokResp); err != nil || appTokResp.AccessToken == "" {
		t.Fatalf("baas app token failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5b. Register device account -> 201 Created
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "https://m-lp1.baas.nintendo.com/1.0.0/users", nil)
	req.Header.Set("Authorization", "Bearer "+appTokResp.AccessToken)
	baasH.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("baas register failed: %d %s", rec.Code, rec.Body.String())
	}
	var regResp struct {
		DeviceAccounts []struct {
			ID       string `json:"id"`
			Password string `json:"password"`
		} `json:"deviceAccounts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &regResp)
	if len(regResp.DeviceAccounts) == 0 {
		t.Fatalf("missing deviceAccounts in register response")
	}

	// 5c. Federation (links Switch device to Mario + returns NSO membership!)
	rec = httptest.NewRecorder()
	fedForm := url.Values{
		"id":            {regResp.DeviceAccounts[0].ID},
		"password":      {regResp.DeviceAccounts[0].Password},
		"idp":           {"nintendoAccount"},
		"idToken":       {tokResp.IDToken},
		"appAuthNToken": {aauthResp.ApplicationAuthToken},
		"naCountry":     {"MX"},
	}
	req = httptest.NewRequest(http.MethodPost, "https://m-lp1.baas.nintendo.com/1.0.0/federation", strings.NewReader(fedForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+appTokResp.AccessToken)
	baasH.ServeHTTP(rec, req)
	var fedResp struct {
		AccessToken string `json:"accessToken"`
		IDToken     string `json:"idToken"`
		User        struct {
			ThumbnailURL string `json:"thumbnailUrl"`
			Extras       struct {
				Self struct {
					NXAccount string `json:"nxAccount"`
				} `json:"self"`
			} `json:"extras"`
		} `json:"user"`
		Summary struct {
			Nintendo struct {
				HasMembership bool `json:"hasMembership"`
			} `json:"nintendo"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &fedResp); err != nil || !fedResp.Summary.Nintendo.HasMembership || fedResp.User.ThumbnailURL == "" || !strings.HasPrefix(fedResp.User.Extras.Self.NXAccount, "01606150") || len(fedResp.User.Extras.Self.NXAccount) != 232 {
		t.Fatalf("baas federation failed (expected 232-char 01606150 nxAccountBlob): %d %s", rec.Code, rec.Body.String())
	}
	// Verify distinct JWT kids across accounts vs BAAS idToken vs BAAS accessToken
	jwtHeaderKID := func(tok string) string {
		parts := strings.Split(tok, ".")
		if len(parts) < 2 {
			return ""
		}
		raw, _ := base64.RawURLEncoding.DecodeString(parts[0])
		var h map[string]any
		_ = json.Unmarshal(raw, &h)
		k, _ := h["kid"].(string)
		return k
	}
	accKID := jwtHeaderKID(tokResp.IDToken)
	baasIDKID := jwtHeaderKID(fedResp.IDToken)
	baasAccKID := jwtHeaderKID(fedResp.AccessToken)
	if accKID == "" || baasIDKID == "" || baasAccKID == "" || accKID == baasIDKID || accKID == baasAccKID || baasIDKID == baasAccKID {
		t.Fatalf("expected distinct kids per issuer, got accounts=%q baasID=%q baasAccess=%q", accKID, baasIDKID, baasAccKID)
	}

	// Verify PUT /1.0.0/push_channels/{uid}/{did} returns PushChannel resource JSON (prevents 2124-3121)
	rec = httptest.NewRecorder()
	pcBody := `{"service":"npns","deviceToken":"00112233445566778899aabbccddeeff0011","deviceAttributes":{}}`
	req = httptest.NewRequest(http.MethodPut, "https://m-lp1.baas.nintendo.com/1.0.0/push_channels/"+u1.BAASUserID+"/"+regResp.DeviceAccounts[0].ID, strings.NewReader(pcBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+fedResp.AccessToken)
	baasH.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"deviceToken":"00112233445566778899aabbccddeeff0011"`) || !strings.Contains(rec.Body.String(), `"service":"npns"`) {
		t.Fatalf("baas PUT push_channels failed: %d %s", rec.Code, rec.Body.String())
	}

	// Verify default avatar JPEG is served cleanly on cdn-image-*.baas.nintendo.com
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, fedResp.User.ThumbnailURL, nil)
	baasH.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Body.Len() < 100 || rec.Body.Bytes()[0] != 0xFF || rec.Body.Bytes()[1] != 0xD8 {
		t.Fatalf("default BAAS avatar fetch failed: code=%d ct=%q len=%d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}

	// Verify PATCH /1.0.0/users/{id} persists /extras/self/nxAccount
	rec = httptest.NewRecorder()
	nxPatch := `[{"op":"add","path":"/extras/self/nxAccount","value":"nx-test-id-123"}]`
	req = httptest.NewRequest(http.MethodPatch, "https://m-lp1.baas.nintendo.com/1.0.0/users/"+u1.BAASUserID, strings.NewReader(nxPatch))
	req.Header.Set("Content-Type", "application/json-patch+json")
	req.Header.Set("Authorization", "Bearer "+fedResp.AccessToken)
	baasH.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"nxAccount":"nx-test-id-123"`) {
		t.Fatalf("baas PATCH nxAccount failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5c2. Create-new-user -> link flow for u2 (POST /1.0.0/users -> /login -> /users/{X}/link -> PATCH /users/{X})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "https://m-lp1.baas.nintendo.com/1.0.0/users", nil)
	req.Header.Set("Authorization", "Bearer "+appTokResp.AccessToken)
	baasH.ServeHTTP(rec, req)
	var reg2 struct {
		ID             string `json:"id"`
		DeviceAccounts []struct {
			ID       string `json:"id"`
			Password string `json:"password"`
		} `json:"deviceAccounts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &reg2)
	if rec.Code != http.StatusCreated || reg2.ID == "" || len(reg2.DeviceAccounts) == 0 {
		t.Fatalf("baas register u2 failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	loginForm2 := url.Values{"id": {reg2.DeviceAccounts[0].ID}, "password": {reg2.DeviceAccounts[0].Password}, "naCountry": {"MX"}, "isPersistent": {"true"}}
	req = httptest.NewRequest(http.MethodPost, "https://m-lp1.baas.nintendo.com/1.0.0/login", strings.NewReader(loginForm2.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+appTokResp.AccessToken)
	baasH.ServeHTTP(rec, req)
	var login2 struct {
		AccessToken string `json:"accessToken"`
		User        struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &login2)
	if rec.Code != 200 || login2.User.ID != reg2.ID {
		t.Fatalf("baas unlinked login u2 failed: %d %s", rec.Code, rec.Body.String())
	}
	// Link u2 using a NAS JWT for u2.NASID
	u2IDTok, _ := cm.SignJWT("https://accounts.nintendo.com/1.0.0/certificates", map[string]any{"sub": u2.NASID, "iss": "https://accounts.nintendo.com"})
	rec = httptest.NewRecorder()
	linkForm2 := url.Values{"idp": {"nintendoAccount"}, "idToken": {u2IDTok}}
	req = httptest.NewRequest(http.MethodPost, "https://m-lp1.baas.nintendo.com/1.0.0/users/"+reg2.ID+"/link", strings.NewReader(linkForm2.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+login2.AccessToken)
	baasH.ServeHTTP(rec, req)
	var linked2 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &linked2)
	if rec.Code != 200 || linked2.ID != reg2.ID {
		t.Fatalf("baas /link must adopt and keep reg2.ID=%s, got %d %s", reg2.ID, rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "https://m-lp1.baas.nintendo.com/1.0.0/users/"+reg2.ID, strings.NewReader(`[{"op":"replace","path":"/nickname","value":"LuigiNX"},{"op":"add","path":"/extras/self/nxAccount","value":"real-nx-val"}]`))
	req.Header.Set("Content-Type", "application/json-patch+json")
	req.Header.Set("Authorization", "Bearer "+login2.AccessToken)
	baasH.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"nickname":"LuigiNX"`) || !strings.Contains(rec.Body.String(), `"nxAccount":"real-nx-val"`) {
		t.Fatalf("baas PATCH after /link failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5d. Friends & Presence on classic BAAS host
	fr, err := store.SendFriendRequest(u1.ID, u2.ID)
	if err != nil {
		t.Fatalf("SendFriendRequest: %v", err)
	}
	if err := store.AcceptFriendRequest(fr.ID, u2.ID); err != nil {
		t.Fatalf("AcceptFriendRequest: %v", err)
	}

	patchBody := `[{"op":"replace","path":"/presence/state","value":"PLAYING"},{"op":"add","path":"/presence/extras/friends/appInfo:appId","value":"0100152000022000"}]`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "https://e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com/1.0.0/users/"+u1.BAASUserID+"/device_accounts/"+regResp.DeviceAccounts[0].ID, strings.NewReader(patchBody))
	req.Header.Set("Content-Type", "application/json-patch+json")
	req.Header.Set("Authorization", "Bearer "+fedResp.AccessToken)
	baasH.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("presence patch failed: %d %s", rec.Code, rec.Body.String())
	}
	pr, _ := store.GetPresence(u1.ID)
	if pr.State != "PLAYING" || pr.TitleID != "0100152000022000" {
		t.Fatalf("presence not stored: %+v", pr)
	}

	// 6. CTest HTTP check & BVC SafeSystemVersion 404 check
	stubH := stubs.New(log)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "http://ctest.cdn.nintendo.net/", nil)
	req.Header.Set("User-Agent", "NX NIFM/00")
	stubH.ServeCTest(rec, req)
	if rec.Code != 200 || rec.Header().Get("X-Organization") != "Nintendo" || rec.Body.String() != "ok" {
		t.Fatalf("ctest failed: %d hdr=%q body=%q", rec.Code, rec.Header().Get("X-Organization"), rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodHead, "https://bvc-hac-lp1.cdn.nintendo.net/23-0-1", nil)
	stubH.ServeMiscStub(rec, req)
	if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
		t.Fatalf("bvc HEAD must return 404 empty (safe firmware), got %d body=%q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "https://bvc-hac-lp1.cdn.nintendo.net/23-0-1", nil)
	stubH.ServeMiscStub(rec, req)
	if rec.Code != http.StatusNotFound || rec.Body.String() != "Not found\n" {
		t.Fatalf("bvc GET must return 404 'Not found\\n', got %d body=%q", rec.Code, rec.Body.String())
	}

	// 7. Portal /health, /api/presence, /friends & /api/covers check
	portalH := portal.New(cfg, store, cm, log)
	rec = httptest.NewRecorder()
	portalH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://127.0.0.1/health", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("portal health failed: %d %s", rec.Code, rec.Body.String())
	}

	// Verify /api/presence exposes cover URLs only for PLAYING users with a valid game title_id
	rec = httptest.NewRecorder()
	portalH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/presence", nil))
	if rec.Code != 200 {
		t.Fatalf("portal /api/presence failed: %d", rec.Code)
	}
	var presList []struct {
		UserID       int64  `json:"user_id"`
		State        string `json:"state"`
		GameCoverURL string `json:"game_cover_url"`
		GameIconURL  string `json:"game_icon_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &presList); err != nil {
		t.Fatalf("decode /api/presence: %v", err)
	}
	var sawPlayingCover, sawOfflineNoCover bool
	for _, p := range presList {
		if p.UserID == u1.ID && p.State == "PLAYING" &&
			p.GameCoverURL == "/api/covers/0100152000022000" &&
			p.GameIconURL == "/api/covers/0100152000022000?type=icon" {
			sawPlayingCover = true
		}
		if p.UserID == u2.ID && p.State == "OFFLINE" && p.GameCoverURL == "" && p.GameIconURL == "" {
			sawOfflineNoCover = true
		}
	}
	if !sawPlayingCover || !sawOfflineNoCover {
		t.Fatalf("unexpected presence cover URLs: %s", rec.Body.String())
	}

	// Verify /friends SSR HTML renders cover markup for PLAYING card
	rec = httptest.NewRecorder()
	portalH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/friends", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `src="/api/covers/0100152000022000"`) || !strings.Contains(rec.Body.String(), `has-cover`) {
		t.Fatalf("portal /friends missing cover art markup: code=%d", rec.Code)
	}

	// Verify /api/covers/{title_id} fetches, validates JPEG, caches to disk, and serves offline afterwards
	var sampleJPG bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 64, 36))
	for y := 0; y < 36; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 10, G: 179, B: 121, A: 255})
		}
	}
	if err := jpeg.Encode(&sampleJPG, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	upstreamHits := 0
	mockCovers := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits++
		if strings.Contains(r.URL.Path, "0100152000022000") {
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(sampleJPG.Bytes())
			return
		}
		http.NotFound(w, r)
	}))
	portalH.SetCoverUpstream(mockCovers.URL)

	rec = httptest.NewRecorder()
	portalH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/covers/0100152000022000", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Body.Len() < 256 {
		t.Fatalf("cover banner fetch failed: code=%d ct=%q len=%d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
	rec = httptest.NewRecorder()
	portalH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/covers/0100152000022000?type=icon", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Body.Len() < 256 {
		t.Fatalf("cover icon fetch failed: code=%d ct=%q len=%d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
	hitsBeforeClose := upstreamHits
	mockCovers.Close()

	// Must still serve cached banner from disk even with upstream offline
	rec = httptest.NewRecorder()
	portalH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/covers/0100152000022000", nil))
	if rec.Code != 200 || upstreamHits != hitsBeforeClose {
		t.Fatalf("expected disk cache hit for banner: code=%d hits=%d->%d", rec.Code, hitsBeforeClose, upstreamHits)
	}

	// Reject system titles & invalid paths
	for _, badPath := range []string{"/api/covers/0100000000001000", "/api/covers/not-a-title", "/api/covers/..%2Fsecret"} {
		rec = httptest.NewRecorder()
		portalH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+badPath, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for %s, got %d", badPath, rec.Code)
		}
	}
}

func TestNEXPRUDPLiteMK8DAndNNCS(t *testing.T) {
	cfg, store, _, log := setupTestEnv(t)
	u, _ := store.CreateUser("racer1", "racer1@test.local", "Racer 1", "pass1234", "MX")

	mk8 := mk8d.New(cfg, store, log)
	ts := httptest.NewServer(mk8.Server)
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	dialer := websocket.Dialer{Subprotocols: []string{"NEX"}}
	conn, wsResp, err := dialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer conn.Close()
	if wsResp.Header.Get("Sec-WebSocket-Protocol") != "NEX" {
		t.Fatalf("expected Sec-WebSocket-Protocol=NEX, got %q", wsResp.Header.Get("Sec-WebSocket-Protocol"))
	}

	// 1. SYN to Auth Server (virtual port 1)
	syn := &nex.PRUDPLitePacket{
		SrcStreamType: 10, DstStreamType: 10, SrcPort: 0x1F, DstPort: 1,
		Type: nex.PktTypeSYN, Flags: nex.FlagNeedAck, SeqID: 0,
		HasSupportedFuncs: true, SupportedFuncs: 4,
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, syn.Encode()); err != nil {
		t.Fatalf("write SYN: %v", err)
	}
	_, rawAck, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read SYN+ACK: %v", err)
	}
	synAck, err := nex.ParsePRUDPLite(rawAck)
	if err != nil || synAck.Type != nex.PktTypeSYN || (synAck.Flags&nex.FlagACK) == 0 || len(synAck.ConnSignature) != 16 {
		t.Fatalf("bad SYN+ACK: err=%v pkt=%+v", err, synAck)
	}

	// 2. CONNECT with valid LiteSignature
	connPkt := &nex.PRUDPLitePacket{
		SrcStreamType: 10, DstStreamType: 10, SrcPort: 0x1F, DstPort: 1,
		Type: nex.PktTypeCONNECT, Flags: nex.FlagReliable | nex.FlagNeedAck, SeqID: 1,
		HasSupportedFuncs: true, SupportedFuncs: 4,
		LiteSignature: nex.ComputeLiteSignature(mk8d.AccessKey, synAck.ConnSignature),
	}
	_ = conn.WriteMessage(websocket.BinaryMessage, connPkt.Encode())
	_, rawCAck, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read CONNECT+ACK: %v", err)
	}
	cAck, err := nex.ParsePRUDPLite(rawCAck)
	if err != nil || cAck.Type != nex.PktTypeCONNECT || (cAck.Flags&nex.FlagACK) == 0 {
		t.Fatalf("bad CONNECT+ACK: %+v", cAck)
	}

	// 3. RMC Auth method 2 (LoginEx) -> get Kerberos ticket & sourceKey
	authParams := nex.NewStreamOut()
	authParams.String(u.BAASUserID)
	rmcReq := nex.BuildRMCRequest(nex.ProtoAuthentication, 1, 2, authParams.Bytes())
	dataPkt := &nex.PRUDPLitePacket{
		SrcStreamType: 10, DstStreamType: 10, SrcPort: 0x1F, DstPort: 1,
		Type: nex.PktTypeDATA, Flags: nex.FlagReliable | nex.FlagNeedAck | nex.FlagHasSize, SeqID: 2,
		Payload: rmcReq,
	}
	_ = conn.WriteMessage(websocket.BinaryMessage, dataPkt.Encode())

	// Expect ACK + RMC DATA response
	var respPayload []byte
	for i := 0; i < 2; i++ {
		_, b, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read auth resp: %v", err)
		}
		p, _ := nex.ParsePRUDPLite(b)
		if p.Type == nex.PktTypeDATA && (p.Flags&nex.FlagACK) == 0 {
			respPayload = p.Payload
		}
	}
	if len(respPayload) < 20 {
		t.Fatalf("empty RMC auth response")
	}

	// Parse RMC success response -> decrypt Kerberos outer ticket with returned source_key!
	ri := nex.NewStreamIn(respPayload[4:]) // skip size
	_, _ = ri.U8()                         // proto
	okFlag, _ := ri.U8()
	if okFlag != 1 {
		t.Fatalf("RMC auth returned error flag=%d", okFlag)
	}
	_, _ = ri.U32() // callID
	_, _ = ri.U32() // methodID | 0x8000
	_, _ = ri.U32() // ResultSuccess
	pid, _ := ri.U64()
	outerTicket, _ := ri.Buffer()
	_, _, _ = ri.StructureBody() // RVConnectionData
	_, _ = ri.String()           // server_name
	sourceKeyHex, _ := ri.String()
	srcKey, _ := hex.DecodeString(sourceKeyHex)
	if len(srcKey) != 32 {
		t.Fatalf("expected 32-byte Switch Kerberos sourceKey, got %d bytes", len(srcKey))
	}

	pt, err := nex.DecryptKerberos(srcKey, outerTicket)
	if err != nil {
		t.Fatalf("DecryptKerberos outer ticket: %v", err)
	}
	if pid != u.NEXPID || len(pt) < 40 {
		t.Fatalf("unexpected Kerberos ticket PID=%d expected=%d ptLen=%d", pid, u.NEXPID, len(pt))
	}
	if pr, err := store.GetPresence(u.ID); err != nil || pr.State != "PLAYING" || pr.TitleID != mk8d.TitleID {
		t.Fatalf("expected live MK8D PLAYING presence after NEX Auth, got err=%v pr=%+v", err, pr)
	}

	// 4. NNCS UDP NAT Check test
	nncsSrv := nncs.New("127.0.0.1:0", "127.0.0.1:0", true, log)
	// Use fixed ephemeral test ports
	nncsSrv = nncs.New("127.0.0.1:19025", "127.0.0.1:19125", true, log)
	if err := nncsSrv.Start(); err != nil {
		t.Fatalf("nncs Start: %v", err)
	}
	defer nncsSrv.Close()

	uConn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 19025})
	if err != nil {
		t.Fatalf("dial nncs: %v", err)
	}
	defer uConn.Close()
	_ = uConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	probe := make([]byte, 16)
	binary.BigEndian.PutUint32(probe[0:4], 1)
	_, _ = uConn.Write(probe)
	reply := make([]byte, 32)
	n, err := uConn.Read(reply)
	if err != nil || n != 16 || binary.BigEndian.Uint32(reply[0:4]) != 1 {
		t.Fatalf("nncs probe failed: n=%d err=%v reply=%x", n, err, bytes.TrimRight(reply, "\x00"))
	}
}
