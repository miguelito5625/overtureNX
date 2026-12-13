package portal

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	defaultCoverUpstream = "https://tinfoil.media"
	coverNegCacheTTL     = 10 * time.Minute
	maxCoverBytes        = 5 * 1024 * 1024
)

type coverFlight struct {
	done chan struct{}
	data []byte
	ct   string
	ok   bool
}

type coverCache struct {
	dir          string
	upstreamBase string
	httpClient   *http.Client

	mu       sync.Mutex
	negCache map[string]time.Time
	inflight map[string]*coverFlight
}

func newCoverCache(dbPath string) *coverCache {
	dir := filepath.Join(filepath.Dir(dbPath), "covers")
	_ = os.MkdirAll(dir, 0o755)
	return &coverCache{
		dir:          dir,
		upstreamBase: defaultCoverUpstream,
		httpClient: &http.Client{
			Timeout: 6 * time.Second,
		},
		negCache: make(map[string]time.Time),
		inflight: make(map[string]*coverFlight),
	}
}

// normalizeGameTitleID validates a 16-hex Nintendo Switch game Title ID and rejects
// empty/zero/system applet IDs (010000000000xxxx) and path-traversal inputs.
func normalizeGameTitleID(raw string) (string, bool) {
	tid := strings.ToLower(strings.TrimSpace(raw))
	tid = strings.TrimPrefix(tid, "0x")
	if len(tid) != 16 {
		return "", false
	}
	for i := 0; i < len(tid); i++ {
		c := tid[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", false
		}
	}
	if tid == "0000000000000000" || strings.HasPrefix(tid, "010000000000") {
		return "", false
	}
	return tid, true
}

func (h *Handler) handleGameCover(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	rawID := strings.TrimPrefix(r.URL.Path, "/api/covers/")
	rawID = strings.Trim(rawID, "/")
	// Strip optional extension if someone requests /api/covers/<tid>.jpg
	if dot := strings.IndexByte(rawID, '.'); dot > 0 {
		rawID = rawID[:dot]
	}
	tid, ok := normalizeGameTitleID(rawID)
	if !ok {
		http.NotFound(w, r)
		return
	}

	kind := "banner"
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("type")), "icon") {
		kind = "icon"
	}

	data, ct, found := h.resolveCover(tid, kind)
	if !found {
		w.Header().Set("Cache-Control", "public, max-age=120")
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(data)
}

func (h *Handler) resolveCover(tid, kind string) ([]byte, string, bool) {
	cc := h.covers
	if cc == nil {
		return nil, "", false
	}

	// 1. Check local disk cache / custom local overrides first
	if data, ct, ok := cc.readFromDisk(tid, kind); ok {
		return data, ct, true
	}

	key := tid + "_" + kind

	// 2. Check negative cache + deduplicate concurrent upstream fetches
	cc.mu.Lock()
	if exp, failed := cc.negCache[key]; failed {
		if time.Now().Before(exp) {
			cc.mu.Unlock()
			return nil, "", false
		}
		delete(cc.negCache, key)
	}
	if fl, active := cc.inflight[key]; active {
		cc.mu.Unlock()
		<-fl.done
		return fl.data, fl.ct, fl.ok
	}
	fl := &coverFlight{done: make(chan struct{})}
	cc.inflight[key] = fl
	cc.mu.Unlock()

	defer func() {
		cc.mu.Lock()
		delete(cc.inflight, key)
		if !fl.ok {
			cc.negCache[key] = time.Now().Add(coverNegCacheTTL)
		}
		cc.mu.Unlock()
		close(fl.done)
	}()

	// 3. Build upstream candidate URLs
	urls := h.coverCandidateURLs(tid, kind)
	for _, u := range urls {
		data, ct, ext, err := cc.downloadImage(u)
		if err != nil {
			continue
		}
		cc.saveToDisk(tid, kind, ext, data)
		if h.log != nil {
			h.log.Info("COVERS", "Caratula %s cacheada para %s (%s, %d bytes)", kind, tid, ct, len(data))
		}
		fl.data = data
		fl.ct = ct
		fl.ok = true
		return data, ct, true
	}

	if h.log != nil {
		h.log.Debug("COVERS", "No se encontro caratula %s para title_id=%s", kind, tid)
	}
	return nil, "", false
}

func (h *Handler) coverCandidateURLs(tid, kind string) []string {
	var out []string
	if info, ok := h.cfg.Titles[tid]; ok {
		if kind == "icon" {
			if u := strings.TrimSpace(info.IconURL); u != "" {
				out = append(out, u)
			}
			if u := strings.TrimSpace(info.CoverURL); u != "" {
				out = append(out, u)
			}
		} else {
			if u := strings.TrimSpace(info.CoverURL); u != "" {
				out = append(out, u)
			}
			if u := strings.TrimSpace(info.IconURL); u != "" {
				out = append(out, u)
			}
		}
	}

	base := strings.TrimRight(h.covers.upstreamBase, "/")
	if base != "" {
		upper := strings.ToUpper(tid)
		if kind == "icon" {
			out = append(out, fmt.Sprintf("%s/ti/%s/256/256/", base, upper))
		} else {
			// Prefer 16:9 widescreen hero cover art, fall back to square box/icon cover
			out = append(out,
				fmt.Sprintf("%s/thi/%s/640/360/", base, upper),
				fmt.Sprintf("%s/ti/%s/512/512/", base, upper),
			)
		}
	}
	return out
}

func (cc *coverCache) readFromDisk(tid, kind string) ([]byte, string, bool) {
	prefixes := []string{
		filepath.Join(cc.dir, tid+"_"+kind),
		filepath.Join(cc.dir, tid),
	}
	exts := []struct {
		ext string
		ct  string
	}{
		{".jpg", "image/jpeg"},
		{".jpeg", "image/jpeg"},
		{".png", "image/png"},
		{".webp", "image/webp"},
	}
	for _, p := range prefixes {
		for _, e := range exts {
			b, err := os.ReadFile(p + e.ext)
			if err == nil && len(b) > 128 {
				return b, e.ct, true
			}
		}
	}
	return nil, "", false
}

func (cc *coverCache) saveToDisk(tid, kind, ext string, data []byte) {
	if cc.dir == "" || len(data) == 0 {
		return
	}
	_ = os.MkdirAll(cc.dir, 0o755)
	dst := filepath.Join(cc.dir, tid+"_"+kind+ext)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		_ = os.Rename(tmp, dst)
	}
}

func (cc *coverCache) downloadImage(targetURL string) ([]byte, string, string, error) {
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("User-Agent", "OvertureNX/1.0")
	req.Header.Set("Accept", "image/jpeg,image/png,image/webp,*/*;q=0.8")

	resp, err := cc.httpClient.Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCoverBytes+1))
	if err != nil {
		return nil, "", "", err
	}
	if len(data) < 256 || len(data) > maxCoverBytes {
		return nil, "", "", fmt.Errorf("invalid image size %d", len(data))
	}

	ct := http.DetectContentType(data)
	switch {
	case strings.HasPrefix(ct, "image/jpeg"):
		return data, "image/jpeg", ".jpg", nil
	case strings.HasPrefix(ct, "image/png"):
		return data, "image/png", ".png", nil
	case strings.HasPrefix(ct, "image/webp"):
		return data, "image/webp", ".webp", nil
	default:
		return nil, "", "", fmt.Errorf("unsupported content-type %s", ct)
	}
}
