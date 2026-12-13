package logging

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Entry struct {
	Time    string `json:"time"`
	Level   string `json:"level"`
	Module  string `json:"module"`
	Message string `json:"message"`
}

type Logger struct {
	mu      sync.Mutex
	file    *os.File
	recent  []Entry
	maxKeep int
	subs    map[chan Entry]struct{}
}

func New(logFilePath string) (*Logger, error) {
	l := &Logger{
		maxKeep: 500,
		subs:    make(map[chan Entry]struct{}),
	}
	if logFilePath != "" {
		if err := os.MkdirAll(filepath.Dir(logFilePath), 0o755); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(logFilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return nil, err
		}
		l.file = f
		_, _ = fmt.Fprintf(f, "\n==================== OvertureNX Server Start %s ====================\n",
			time.Now().Format(time.RFC3339))
	}
	return l, nil
}

func (l *Logger) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

func (l *Logger) logf(level, module, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	ts := time.Now().Format("2006-01-02 15:04:05.000")
	entry := Entry{
		Time:    ts,
		Level:   level,
		Module:  module,
		Message: msg,
	}
	line := fmt.Sprintf("[%s] [%s] [%-7s] %s\n", ts, level, module, msg)

	l.mu.Lock()
	_, _ = os.Stdout.WriteString(line)
	if l.file != nil {
		_, _ = l.file.WriteString(line)
	}
	l.recent = append(l.recent, entry)
	if len(l.recent) > l.maxKeep {
		l.recent = l.recent[len(l.recent)-l.maxKeep:]
	}
	for ch := range l.subs {
		select {
		case ch <- entry:
		default:
		}
	}
	l.mu.Unlock()
}

func (l *Logger) Info(module, format string, args ...any)  { l.logf("INFO ", module, format, args...) }
func (l *Logger) Warn(module, format string, args ...any)  { l.logf("WARN ", module, format, args...) }
func (l *Logger) Error(module, format string, args ...any) { l.logf("ERROR", module, format, args...) }
func (l *Logger) Debug(module, format string, args ...any) { l.logf("DEBUG", module, format, args...) }

func (l *Logger) Recent() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Entry, len(l.recent))
	copy(out, l.recent)
	return out
}

func (l *Logger) Subscribe() chan Entry {
	ch := make(chan Entry, 64)
	l.mu.Lock()
	l.subs[ch] = struct{}{}
	l.mu.Unlock()
	return ch
}

func (l *Logger) Unsubscribe(ch chan Entry) {
	l.mu.Lock()
	delete(l.subs, ch)
	l.mu.Unlock()
	close(ch)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
	maxCap int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(p []byte) (int, error) {
	if sr.status == 0 {
		sr.status = http.StatusOK
	}
	if sr.body.Len() < sr.maxCap {
		rem := sr.maxCap - sr.body.Len()
		if len(p) > rem {
			sr.body.Write(p[:rem])
		} else {
			sr.body.Write(p)
		}
	}
	return sr.ResponseWriter.Write(p)
}

func (sr *statusRecorder) Flush() {
	if fl, ok := sr.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (sr *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := sr.ResponseWriter.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, fmt.Errorf("underlying ResponseWriter does not implement http.Hijacker")
}

type readCloser struct {
	io.Reader
	io.Closer
}

func (l *Logger) HTTPMiddleware(module string, verbose bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Do not buffer SSE or WebSocket upgrades
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") ||
			r.Header.Get("Sec-WebSocket-Key") != "" ||
			strings.Contains(r.Header.Get("Accept"), "text/event-stream") ||
			strings.HasSuffix(r.URL.Path, "/stream") {
			sni := ""
			if r.TLS != nil {
				sni = r.TLS.ServerName
			}
			l.Info(module, "STREAM/WS %s host=%s sni=%s path=%s remote=%s ua=%q wsProto=%q",
				r.Method, r.Host, sni, r.URL.RequestURI(), r.RemoteAddr, r.UserAgent(), r.Header.Get("Sec-WebSocket-Protocol"))
			next.ServeHTTP(w, r)
			return
		}

		start := time.Now()
		var reqBodyPreview string
		if verbose && r.Body != nil && r.Method != http.MethodGet && r.Method != http.MethodHead {
			origBody := r.Body
			raw, _ := io.ReadAll(io.LimitReader(origBody, 16384))
			// Preserve full unread remainder (e.g. >16KB JPEG uploads on /1.0.0/image_upload)
			r.Body = &readCloser{
				Reader: io.MultiReader(bytes.NewReader(raw), origBody),
				Closer: origBody,
			}
			reqBodyPreview = sanitizePreview(raw, 1024)
		}

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK, maxCap: 4096}
		next.ServeHTTP(rec, r)

		dur := time.Since(start).Round(time.Millisecond)
		sni := ""
		hasClientCert := false
		if r.TLS != nil {
			sni = r.TLS.ServerName
			hasClientCert = len(r.TLS.PeerCertificates) > 0
		}

		if verbose {
			authHdr := ""
			if a := r.Header.Get("Authorization"); a != "" {
				if len(a) > 28 {
					authHdr = a[:28] + "..."
				} else {
					authHdr = a
				}
			}
			respPreview := sanitizePreview(rec.body.Bytes(), 3400)
			if ct := rec.Header().Get("Content-Type"); strings.HasPrefix(strings.ToLower(ct), "image/") {
				respPreview = "<" + ct + ">"
			}
			l.Info(module, "%s %s%s -> %d (%s) | sni=%s mTLS=%v remote=%s ua=%q auth=%q req=%q resp=%q",
				r.Method, r.Host, r.URL.RequestURI(), rec.status, dur,
				sni, hasClientCert, r.RemoteAddr, r.UserAgent(), authHdr,
				reqBodyPreview, respPreview)
		} else {
			l.Info(module, "%s %s%s -> %d (%s) sni=%s remote=%s",
				r.Method, r.Host, r.URL.RequestURI(), rec.status, dur, sni, r.RemoteAddr)
		}
	})
}

func sanitizePreview(b []byte, maxLen int) string {
	if len(b) == 0 {
		return ""
	}
	s := strings.ReplaceAll(string(b), "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > maxLen {
		s = s[:maxLen] + "..."
	}
	return s
}
