package db

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

type User struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	Email        string `json:"email"`
	Nickname     string `json:"nickname"`
	PasswordHash string `json:"-"`
	Country      string `json:"country"`
	Birthday     string `json:"birthday"`
	FriendCode   string `json:"friend_code"`
	NASID        string `json:"nas_id"`
	BAASUserID   string `json:"baas_user_id"`
	BAASDeviceID string `json:"baas_device_id"`
	BAASPassword string `json:"-"`
	NEXPID       uint64 `json:"nex_pid"`
	Avatar       string `json:"avatar"`
	NXAccount    string `json:"nx_account"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

type DeviceAccount struct {
	DeviceID     string
	BAASUserID   string
	Password     string
	LinkedUserID sql.NullInt64
	CreatedAt    int64
}

type OAuthSession struct {
	Code          string
	UserID        int64
	ClientID      string
	RedirectURI   string
	CodeChallenge string
	Scope         string
	State         string
	Nonce         string
	AccessToken   string
	SessionToken  string
	IDToken       string
	ExpiresAt     int64
	CreatedAt     int64
}

type Presence struct {
	UserID          int64  `json:"user_id"`
	Username        string `json:"username"`
	Nickname        string `json:"nickname"`
	FriendCode      string `json:"friend_code"`
	BAASUserID      string `json:"baas_user_id"`
	State           string `json:"state"`
	TitleID         string `json:"title_id"`
	PresenceGroupID string `json:"presence_group_id"`
	AppField        string `json:"app_field"`
	RoomID          uint32 `json:"room_id"`
	RoomInfo        string `json:"room_info"`
	LastSeen        int64  `json:"last_seen"`
}

type FriendRequest struct {
	ID         int64  `json:"id"`
	FromUserID int64  `json:"from_user_id"`
	ToUserID   int64  `json:"to_user_id"`
	Status     string `json:"status"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
	FromUser   *User  `json:"from_user,omitempty"`
	ToUser     *User  `json:"to_user,omitempty"`
}

const (
	DefaultPresenceTTL = 2 * time.Minute
	DefaultQRLoginTTL  = 5 * time.Minute

	QRStatusPending    = "pending"
	QRStatusScanned    = "scanned"
	QRStatusAuthorized = "authorized"
	QRStatusCompleted  = "completed"
	QRStatusDenied     = "denied"
	QRStatusExpired    = "expired"
)

var (
	ErrQRNotFound      = errors.New("qr session not found")
	ErrQRInvalidSecret = errors.New("invalid qr console secret")
	ErrQRExpired       = errors.New("qr session expired")
	ErrQRInvalidState  = errors.New("qr session not in expected state")
)

type QRLoginParams struct {
	ClientID      string
	RedirectURI   string
	ResponseType  string
	CodeChallenge string
	Scope         string
	State         string
	Nonce         string
}

type QRLoginSession struct {
	ID            string
	ConsoleSecret string
	UserCode      string
	Status        string
	UserID        sql.NullInt64
	ClientID      string
	RedirectURI   string
	ResponseType  string
	CodeChallenge string
	Scope         string
	State         string
	Nonce         string
	CreatedAt     int64
	ExpiresAt     int64
	ScannedAt     int64
	AuthorizedAt  int64
	CompletedAt   int64
}

type Store struct {
	sqlDB *sql.DB

	mu             sync.Mutex
	presence       map[chan Presence]struct{}
	activeSessions map[int64]int // userID -> active NEX Secure WS sessions
	presenceTTL    time.Duration
	reaperStop     chan struct{}
	reaperOnce     sync.Once
}

func Open(dbPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	dsn := dbPath + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{
		sqlDB:          db,
		presence:       make(map[chan Presence]struct{}),
		activeSessions: make(map[int64]int),
		presenceTTL:    DefaultPresenceTTL,
		reaperStop:     make(chan struct{}),
	}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	s.reaperOnce.Do(func() {
		close(s.reaperStop)
	})
	return s.sqlDB.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	email TEXT NOT NULL UNIQUE,
	nickname TEXT NOT NULL,
	password_hash TEXT NOT NULL,
	country TEXT NOT NULL DEFAULT 'US',
	birthday TEXT NOT NULL DEFAULT '1995-01-01',
	friend_code TEXT NOT NULL UNIQUE,
	nas_id TEXT NOT NULL UNIQUE,
	baas_user_id TEXT NOT NULL UNIQUE,
	baas_device_id TEXT NOT NULL,
	baas_password TEXT NOT NULL,
	nex_pid INTEGER NOT NULL UNIQUE,
	avatar TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS device_accounts (
	device_id TEXT PRIMARY KEY,
	baas_user_id TEXT NOT NULL,
	password TEXT NOT NULL,
	linked_user_id INTEGER,
	created_at INTEGER NOT NULL,
	FOREIGN KEY(linked_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS oauth_sessions (
	code TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL,
	client_id TEXT NOT NULL,
	redirect_uri TEXT NOT NULL,
	code_challenge TEXT NOT NULL DEFAULT '',
	scope TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT '',
	nonce TEXT NOT NULL DEFAULT '',
	access_token TEXT NOT NULL DEFAULT '',
	session_token TEXT NOT NULL DEFAULT '',
	id_token TEXT NOT NULL DEFAULT '',
	expires_at INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS friendships (
	user_id INTEGER NOT NULL,
	friend_user_id INTEGER NOT NULL,
	favorite INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	PRIMARY KEY(user_id, friend_user_id),
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE,
	FOREIGN KEY(friend_user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS friend_requests (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	from_user_id INTEGER NOT NULL,
	to_user_id INTEGER NOT NULL,
	status TEXT NOT NULL DEFAULT 'PENDING',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	FOREIGN KEY(from_user_id) REFERENCES users(id) ON DELETE CASCADE,
	FOREIGN KEY(to_user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS presence (
	user_id INTEGER PRIMARY KEY,
	state TEXT NOT NULL DEFAULT 'OFFLINE',
	title_id TEXT NOT NULL DEFAULT '',
	presence_group_id TEXT NOT NULL DEFAULT '',
	app_field TEXT NOT NULL DEFAULT '{}',
	room_id INTEGER NOT NULL DEFAULT 0,
	room_info TEXT NOT NULL DEFAULT '',
	last_seen INTEGER NOT NULL DEFAULT 0,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS portal_sessions (
	token TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS qr_login_sessions (
	id TEXT PRIMARY KEY,
	console_secret TEXT NOT NULL,
	user_code TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'pending',
	user_id INTEGER,
	client_id TEXT NOT NULL,
	redirect_uri TEXT NOT NULL,
	response_type TEXT NOT NULL DEFAULT 'code',
	code_challenge TEXT NOT NULL DEFAULT '',
	scope TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT '',
	nonce TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	scanned_at INTEGER NOT NULL DEFAULT 0,
	authorized_at INTEGER NOT NULL DEFAULT 0,
	completed_at INTEGER NOT NULL DEFAULT 0,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);
`
	_, err := s.sqlDB.Exec(schema)
	if err != nil {
		return err
	}
	// Non-destructive column migrations for existing SQLite databases
	_, _ = s.sqlDB.Exec(`ALTER TABLE oauth_sessions ADD COLUMN nonce TEXT NOT NULL DEFAULT ''`)
	_, _ = s.sqlDB.Exec(`ALTER TABLE users ADD COLUMN nx_account TEXT NOT NULL DEFAULT ''`)
	return nil
}

func RandomHex(bytesLen int) string {
	b := make([]byte, bytesLen)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func RandomAlnum(n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	out := make([]byte, n)
	max := big.NewInt(int64(len(chars)))
	for i := 0; i < n; i++ {
		v, _ := rand.Int(rand.Reader, max)
		out[i] = chars[v.Int64()]
	}
	return string(out)
}

func GenerateFriendCode() string {
	seg := func() string {
		n, _ := rand.Int(rand.Reader, big.NewInt(10000))
		return fmt.Sprintf("%04d", n.Int64())
	}
	return fmt.Sprintf("SW-%s-%s-%s", seg(), seg(), seg())
}

func NormalizeFriendCode(code string) string {
	digits := strings.Builder{}
	for _, r := range code {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	if len(d) != 12 {
		return strings.ToUpper(strings.TrimSpace(code))
	}
	return fmt.Sprintf("SW-%s-%s-%s", d[0:4], d[4:8], d[8:12])
}

func (s *Store) CreateUser(username, email, nickname, rawPassword, country string) (*User, error) {
	username = strings.TrimSpace(username)
	email = strings.ToLower(strings.TrimSpace(email))
	nickname = strings.TrimSpace(nickname)
	if nickname == "" {
		nickname = username
	}
	if country == "" {
		country = "US"
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(rawPassword), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	now := time.Now().Unix()
	nasID := RandomHex(8)
	baasUserID := RandomHex(8)
	baasDeviceID := RandomHex(8)
	baasPass := RandomAlnum(40)
	fc := GenerateFriendCode()
	// Derive positive 63-bit NEX PID from baasUserID (SQLite INTEGER is signed 64-bit)
	pidVal, _ := strconv.ParseUint(baasUserID, 16, 64)
	pidVal &= 0x7FFFFFFFFFFFFFFF
	if pidVal < 100000 {
		pidVal += 1000000
	}

	res, err := s.sqlDB.Exec(`
		INSERT INTO users (username, email, nickname, password_hash, country, birthday, friend_code, nas_id, baas_user_id, baas_device_id, baas_password, nex_pid, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, '1995-01-01', ?, ?, ?, ?, ?, ?, ?, ?)`,
		username, email, nickname, string(hash), country, fc, nasID, baasUserID, baasDeviceID, baasPass, int64(pidVal), now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()

	_, _ = s.sqlDB.Exec(`INSERT OR IGNORE INTO device_accounts (device_id, baas_user_id, password, linked_user_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		baasDeviceID, baasUserID, baasPass, id, now)
	_, _ = s.sqlDB.Exec(`INSERT OR IGNORE INTO presence (user_id, state, last_seen) VALUES (?, 'OFFLINE', ?)`, id, now)

	return s.GetUserByID(id)
}

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	var pid int64
	err := row.Scan(&u.ID, &u.Username, &u.Email, &u.Nickname, &u.PasswordHash, &u.Country, &u.Birthday,
		&u.FriendCode, &u.NASID, &u.BAASUserID, &u.BAASDeviceID, &u.BAASPassword, &pid, &u.Avatar, &u.NXAccount, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return nil, err
	}
	u.NEXPID = uint64(pid)
	return &u, nil
}

const userCols = `id, username, email, nickname, password_hash, country, birthday, friend_code, nas_id, baas_user_id, baas_device_id, baas_password, nex_pid, avatar, COALESCE(nx_account,''), created_at, updated_at`

func (s *Store) GetUserByID(id int64) (*User, error) {
	return scanUser(s.sqlDB.QueryRow(`SELECT `+userCols+` FROM users WHERE id=?`, id))
}

func (s *Store) GetUserByLogin(login string) (*User, error) {
	q := strings.TrimSpace(login)
	return scanUser(s.sqlDB.QueryRow(`SELECT `+userCols+` FROM users WHERE lower(email)=lower(?) OR lower(username)=lower(?)`, q, q))
}

func (s *Store) GetUserByBAASID(baasID string) (*User, error) {
	return scanUser(s.sqlDB.QueryRow(`SELECT `+userCols+` FROM users WHERE lower(baas_user_id)=lower(?)`, strings.TrimSpace(baasID)))
}

func (s *Store) GetUserByNASID(nasID string) (*User, error) {
	return scanUser(s.sqlDB.QueryRow(`SELECT `+userCols+` FROM users WHERE lower(nas_id)=lower(?)`, strings.TrimSpace(nasID)))
}

func (s *Store) GetUserByFriendCode(fc string) (*User, error) {
	norm := NormalizeFriendCode(fc)
	return scanUser(s.sqlDB.QueryRow(`SELECT `+userCols+` FROM users WHERE friend_code=? OR replace(friend_code,'-','')=replace(?,'-','')`, norm, norm))
}

func (s *Store) GetUserByNEXPID(pid uint64) (*User, error) {
	return scanUser(s.sqlDB.QueryRow(`SELECT `+userCols+` FROM users WHERE nex_pid=?`, int64(pid)))
}

func (s *Store) VerifyPassword(u *User, raw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(raw)) == nil
}

func (s *Store) UpdateUserProfile(userID int64, nickname, country, birthday string) error {
	now := time.Now().Unix()
	if nickname != "" {
		_, err := s.sqlDB.Exec(`UPDATE users SET nickname=?, updated_at=? WHERE id=?`, nickname, now, userID)
		if err != nil {
			return err
		}
	}
	if country != "" {
		_, err := s.sqlDB.Exec(`UPDATE users SET country=?, updated_at=? WHERE id=?`, country, now, userID)
		if err != nil {
			return err
		}
	}
	if birthday != "" {
		_, err := s.sqlDB.Exec(`UPDATE users SET birthday=?, updated_at=? WHERE id=?`, birthday, now, userID)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) UpdateUserAvatar(userID int64, avatarURL string) error {
	_, err := s.sqlDB.Exec(`UPDATE users SET avatar=?, updated_at=? WHERE id=?`, avatarURL, time.Now().Unix(), userID)
	return err
}

func (s *Store) UpdateUserNXAccount(userID int64, nxAccount string) error {
	_, err := s.sqlDB.Exec(`UPDATE users SET nx_account=?, updated_at=? WHERE id=?`, nxAccount, time.Now().Unix(), userID)
	return err
}

func (s *Store) AdoptBAASUserID(userID int64, newBAASUserID, deviceID string) error {
	newBAASUserID = strings.ToLower(strings.TrimSpace(newBAASUserID))
	if newBAASUserID == "" {
		return nil
	}
	now := time.Now().Unix()
	if deviceID != "" {
		_, err := s.sqlDB.Exec(`UPDATE users SET baas_user_id=?, baas_device_id=?, updated_at=? WHERE id=?`,
			newBAASUserID, strings.ToLower(strings.TrimSpace(deviceID)), now, userID)
		if err != nil {
			return err
		}
	} else {
		_, err := s.sqlDB.Exec(`UPDATE users SET baas_user_id=?, updated_at=? WHERE id=?`,
			newBAASUserID, now, userID)
		if err != nil {
			return err
		}
	}
	_, _ = s.sqlDB.Exec(`UPDATE device_accounts SET baas_user_id=? WHERE linked_user_id=?`, newBAASUserID, userID)
	return nil
}

func (s *Store) RegenerateFriendCode(userID int64) (string, error) {
	fc := GenerateFriendCode()
	_, err := s.sqlDB.Exec(`UPDATE users SET friend_code=?, updated_at=? WHERE id=?`, fc, time.Now().Unix(), userID)
	return fc, err
}

func (s *Store) ListAllUsers() ([]*User, error) {
	rows, err := s.sqlDB.Query(`SELECT ` + userCols + ` FROM users ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

// Device accounts for BAAS /1.0.0/users -> /1.0.0/federation -> /1.0.0/login

func (s *Store) CreateUnlinkedDeviceAccount() (*DeviceAccount, error) {
	now := time.Now().Unix()
	da := &DeviceAccount{
		DeviceID:   RandomHex(8),
		BAASUserID: RandomHex(8),
		Password:   RandomAlnum(40),
		CreatedAt:  now,
	}
	_, err := s.sqlDB.Exec(`INSERT INTO device_accounts (device_id, baas_user_id, password, created_at) VALUES (?, ?, ?, ?)`,
		da.DeviceID, da.BAASUserID, da.Password, da.CreatedAt)
	if err != nil {
		return nil, err
	}
	return da, nil
}

func (s *Store) GetDeviceAccount(deviceID string) (*DeviceAccount, error) {
	var da DeviceAccount
	err := s.sqlDB.QueryRow(`SELECT device_id, baas_user_id, password, linked_user_id, created_at FROM device_accounts WHERE lower(device_id)=lower(?)`,
		strings.TrimSpace(deviceID)).Scan(&da.DeviceID, &da.BAASUserID, &da.Password, &da.LinkedUserID, &da.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &da, nil
}

func (s *Store) GetDeviceAccountByBAASUserID(baasUserID string) (*DeviceAccount, error) {
	var da DeviceAccount
	err := s.sqlDB.QueryRow(`SELECT device_id, baas_user_id, password, linked_user_id, created_at FROM device_accounts WHERE lower(baas_user_id)=lower(?) ORDER BY created_at DESC LIMIT 1`,
		strings.TrimSpace(baasUserID)).Scan(&da.DeviceID, &da.BAASUserID, &da.Password, &da.LinkedUserID, &da.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &da, nil
}

func (s *Store) LinkDeviceToUser(deviceID string, userID int64, baasUserID string) error {
	res, err := s.sqlDB.Exec(`UPDATE device_accounts SET linked_user_id=?, baas_user_id=? WHERE lower(device_id)=lower(?)`,
		userID, baasUserID, strings.TrimSpace(deviceID))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		_, err = s.sqlDB.Exec(`INSERT OR REPLACE INTO device_accounts (device_id, baas_user_id, password, linked_user_id, created_at) VALUES (?, ?, ?, ?, ?)`,
			deviceID, baasUserID, RandomAlnum(40), userID, time.Now().Unix())
		return err
	}
	return nil
}

func (s *Store) ListDeviceAccountsByUserID(userID int64) ([]*DeviceAccount, error) {
	rows, err := s.sqlDB.Query(`SELECT device_id, baas_user_id, password, linked_user_id, created_at FROM device_accounts WHERE linked_user_id=? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*DeviceAccount
	for rows.Next() {
		var da DeviceAccount
		if err := rows.Scan(&da.DeviceID, &da.BAASUserID, &da.Password, &da.LinkedUserID, &da.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &da)
	}
	return out, nil
}

func (s *Store) DeleteDeviceAccount(deviceID string) error {
	_, err := s.sqlDB.Exec(`DELETE FROM device_accounts WHERE lower(device_id)=lower(?)`, strings.TrimSpace(deviceID))
	return err
}

func (s *Store) UnlinkDeviceAccount(deviceID string) error {
	_, err := s.sqlDB.Exec(`UPDATE device_accounts SET linked_user_id=NULL WHERE lower(device_id)=lower(?)`, strings.TrimSpace(deviceID))
	return err
}

// OAuth sessions

func (s *Store) SaveOAuthSession(sess *OAuthSession) error {
	_, err := s.sqlDB.Exec(`
		INSERT OR REPLACE INTO oauth_sessions
		(code, user_id, client_id, redirect_uri, code_challenge, scope, state, nonce, access_token, session_token, id_token, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sess.Code, sess.UserID, sess.ClientID, sess.RedirectURI, sess.CodeChallenge, sess.Scope, sess.State, sess.Nonce,
		sess.AccessToken, sess.SessionToken, sess.IDToken, sess.ExpiresAt, sess.CreatedAt)
	return err
}

func (s *Store) GetOAuthByCode(code string) (*OAuthSession, error) {
	var o OAuthSession
	err := s.sqlDB.QueryRow(`
		SELECT code, user_id, client_id, redirect_uri, code_challenge, scope, state, COALESCE(nonce,''), access_token, session_token, id_token, expires_at, created_at
		FROM oauth_sessions WHERE code=?`, code).
		Scan(&o.Code, &o.UserID, &o.ClientID, &o.RedirectURI, &o.CodeChallenge, &o.Scope, &o.State, &o.Nonce,
			&o.AccessToken, &o.SessionToken, &o.IDToken, &o.ExpiresAt, &o.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &o, nil
}

func (s *Store) GetOAuthByAccessToken(tok string) (*OAuthSession, error) {
	var o OAuthSession
	err := s.sqlDB.QueryRow(`
		SELECT code, user_id, client_id, redirect_uri, code_challenge, scope, state, COALESCE(nonce,''), access_token, session_token, id_token, expires_at, created_at
		FROM oauth_sessions WHERE access_token=? OR session_token=? ORDER BY created_at DESC LIMIT 1`, tok, tok).
		Scan(&o.Code, &o.UserID, &o.ClientID, &o.RedirectURI, &o.CodeChallenge, &o.Scope, &o.State, &o.Nonce,
			&o.AccessToken, &o.SessionToken, &o.IDToken, &o.ExpiresAt, &o.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &o, nil
}

// Friendships & Friend Requests

func (s *Store) SendFriendRequest(fromID, toID int64) (*FriendRequest, error) {
	if fromID == toID {
		return nil, fmt.Errorf("no puedes agregarte a ti mismo")
	}
	// Already friends?
	var cnt int
	_ = s.sqlDB.QueryRow(`SELECT COUNT(*) FROM friendships WHERE user_id=? AND friend_user_id=?`, fromID, toID).Scan(&cnt)
	if cnt > 0 {
		return nil, fmt.Errorf("ya son amigos")
	}
	// If reverse pending request exists, auto-accept!
	var revID int64
	err := s.sqlDB.QueryRow(`SELECT id FROM friend_requests WHERE from_user_id=? AND to_user_id=? AND status='PENDING'`, toID, fromID).Scan(&revID)
	if err == nil {
		if err := s.AcceptFriendRequest(revID, fromID); err != nil {
			return nil, err
		}
		return s.GetFriendRequest(revID)
	}
	// Existing outgoing pending request?
	var existID int64
	if err := s.sqlDB.QueryRow(`SELECT id FROM friend_requests WHERE from_user_id=? AND to_user_id=? AND status='PENDING'`, fromID, toID).Scan(&existID); err == nil {
		return s.GetFriendRequest(existID)
	}

	now := time.Now().Unix()
	res, err := s.sqlDB.Exec(`INSERT INTO friend_requests (from_user_id, to_user_id, status, created_at, updated_at) VALUES (?, ?, 'PENDING', ?, ?)`,
		fromID, toID, now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetFriendRequest(id)
}

func (s *Store) GetFriendRequest(id int64) (*FriendRequest, error) {
	var fr FriendRequest
	err := s.sqlDB.QueryRow(`SELECT id, from_user_id, to_user_id, status, created_at, updated_at FROM friend_requests WHERE id=?`, id).
		Scan(&fr.ID, &fr.FromUserID, &fr.ToUserID, &fr.Status, &fr.CreatedAt, &fr.UpdatedAt)
	if err != nil {
		return nil, err
	}
	fr.FromUser, _ = s.GetUserByID(fr.FromUserID)
	fr.ToUser, _ = s.GetUserByID(fr.ToUserID)
	return &fr, nil
}

func (s *Store) AcceptFriendRequest(reqID, actorUserID int64) error {
	fr, err := s.GetFriendRequest(reqID)
	if err != nil {
		return err
	}
	if fr.ToUserID != actorUserID && actorUserID != 0 {
		return fmt.Errorf("no autorizado para aceptar esta solicitud")
	}
	now := time.Now().Unix()
	_, err = s.sqlDB.Exec(`UPDATE friend_requests SET status='ACCEPTED', updated_at=? WHERE id=?`, now, reqID)
	if err != nil {
		return err
	}
	_, _ = s.sqlDB.Exec(`INSERT OR IGNORE INTO friendships (user_id, friend_user_id, created_at) VALUES (?, ?, ?)`, fr.FromUserID, fr.ToUserID, now)
	_, _ = s.sqlDB.Exec(`INSERT OR IGNORE INTO friendships (user_id, friend_user_id, created_at) VALUES (?, ?, ?)`, fr.ToUserID, fr.FromUserID, now)
	return nil
}

func (s *Store) DeclineFriendRequest(reqID int64) error {
	_, err := s.sqlDB.Exec(`UPDATE friend_requests SET status='DECLINED', updated_at=? WHERE id=?`, time.Now().Unix(), reqID)
	return err
}

func (s *Store) RemoveFriend(userID, friendID int64) error {
	_, _ = s.sqlDB.Exec(`DELETE FROM friendships WHERE user_id=? AND friend_user_id=?`, userID, friendID)
	_, _ = s.sqlDB.Exec(`DELETE FROM friendships WHERE user_id=? AND friend_user_id=?`, friendID, userID)
	return nil
}

func (s *Store) ListFriends(userID int64) ([]*User, error) {
	rows, err := s.sqlDB.Query(`
		SELECT u.id, u.username, u.email, u.nickname, u.password_hash, u.country, u.birthday,
		       u.friend_code, u.nas_id, u.baas_user_id, u.baas_device_id, u.baas_password, u.nex_pid, u.avatar, COALESCE(u.nx_account,''), u.created_at, u.updated_at
		FROM friendships f
		JOIN users u ON u.id = f.friend_user_id
		WHERE f.user_id = ?
		ORDER BY u.nickname ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

func (s *Store) ListFriendRequestsInbox(userID int64) ([]*FriendRequest, error) {
	return s.listFriendRequests(`SELECT id, from_user_id, to_user_id, status, created_at, updated_at FROM friend_requests WHERE to_user_id=? AND status='PENDING' ORDER BY created_at DESC`, userID)
}

func (s *Store) ListFriendRequestsOutbox(userID int64) ([]*FriendRequest, error) {
	return s.listFriendRequests(`SELECT id, from_user_id, to_user_id, status, created_at, updated_at FROM friend_requests WHERE from_user_id=? AND status='PENDING' ORDER BY created_at DESC`, userID)
}

func (s *Store) listFriendRequests(q string, uid int64) ([]*FriendRequest, error) {
	rows, err := s.sqlDB.Query(q, uid)
	if err != nil {
		return nil, err
	}
	var out []*FriendRequest
	for rows.Next() {
		var fr FriendRequest
		if err := rows.Scan(&fr.ID, &fr.FromUserID, &fr.ToUserID, &fr.Status, &fr.CreatedAt, &fr.UpdatedAt); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, &fr)
	}
	_ = rows.Close()
	for _, fr := range out {
		fr.FromUser, _ = s.GetUserByID(fr.FromUserID)
		fr.ToUser, _ = s.GetUserByID(fr.ToUserID)
	}
	return out, nil
}

// Presence & Live Pub/Sub

func (s *Store) SetPresenceTTL(d time.Duration) {
	s.mu.Lock()
	s.presenceTTL = d
	s.mu.Unlock()
}

func (s *Store) PresenceTTL() time.Duration {
	s.mu.Lock()
	d := s.presenceTTL
	s.mu.Unlock()
	return d
}

// StartPresenceReaper periodically marks inactive users (without an active NEX session)
// as OFFLINE and broadcasts live SSE updates to connected portal clients.
func (s *Store) StartPresenceReaper(interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-s.reaperStop:
				return
			case <-ticker.C:
				_, _ = s.ExpireStalePresence()
			}
		}
	}()
}

// ResetAllPresenceOffline clears any persisted ONLINE/PLAYING states on server startup
// so users from previous runs do not appear online while their Switch is disconnected.
func (s *Store) ResetAllPresenceOffline() error {
	_, err := s.sqlDB.Exec(`
		UPDATE presence
		SET state='OFFLINE', title_id='', presence_group_id='', app_field='{}', room_id=0, room_info=''
		WHERE state != 'OFFLINE' OR title_id != '' OR room_id != 0`)
	return err
}

func (s *Store) BeginGameSession(userID int64) {
	if userID == 0 {
		return
	}
	s.mu.Lock()
	s.activeSessions[userID]++
	s.mu.Unlock()
}

func (s *Store) EndGameSession(userID int64) int {
	if userID == 0 {
		return 0
	}
	s.mu.Lock()
	n := s.activeSessions[userID] - 1
	if n <= 0 {
		delete(s.activeSessions, userID)
		n = 0
	} else {
		s.activeSessions[userID] = n
	}
	s.mu.Unlock()
	return n
}

func (s *Store) HasActiveGameSession(userID int64) bool {
	if userID == 0 {
		return false
	}
	s.mu.Lock()
	ok := s.activeSessions[userID] > 0
	s.mu.Unlock()
	return ok
}

// TouchPresence refreshes last_seen for an already-online/playing user without firing SSE spam.
func (s *Store) TouchPresence(userID int64) {
	if userID == 0 {
		return
	}
	_, _ = s.sqlDB.Exec(`UPDATE presence SET last_seen=? WHERE user_id=? AND state != 'OFFLINE'`, time.Now().Unix(), userID)
}

func (s *Store) UpsertPresence(userID int64, state, titleID, groupID, appField string, roomID uint32, roomInfo string) (*Presence, error) {
	state = strings.ToUpper(strings.TrimSpace(state))
	if state == "" {
		state = "ONLINE"
	}
	titleID = strings.ToLower(strings.TrimSpace(titleID))
	if titleID == "0000000000000000" {
		titleID = ""
	}
	groupID = strings.ToLower(strings.TrimSpace(groupID))
	if groupID == "0000000000000000" {
		groupID = ""
	}
	if appField == "" {
		appField = "{}"
	}
	if state == "OFFLINE" {
		titleID = ""
		groupID = ""
		appField = "{}"
		roomID = 0
		roomInfo = ""
	}
	now := time.Now().Unix()
	_, err := s.sqlDB.Exec(`
		INSERT INTO presence (user_id, state, title_id, presence_group_id, app_field, room_id, room_info, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET
			state=excluded.state,
			title_id=CASE
				WHEN excluded.state = 'PLAYING' AND excluded.title_id = '' THEN presence.title_id
				ELSE excluded.title_id
			END,
			presence_group_id=CASE
				WHEN excluded.state = 'PLAYING' AND excluded.presence_group_id = '' THEN presence.presence_group_id
				ELSE excluded.presence_group_id
			END,
			app_field=CASE
				WHEN excluded.state = 'PLAYING' AND excluded.app_field = '{}' AND presence.app_field != '' THEN presence.app_field
				ELSE excluded.app_field
			END,
			room_id=CASE WHEN excluded.state = 'PLAYING' THEN excluded.room_id ELSE 0 END,
			room_info=CASE WHEN excluded.state = 'PLAYING' THEN excluded.room_info ELSE '' END,
			last_seen=excluded.last_seen`,
		userID, state, titleID, groupID, appField, int64(roomID), roomInfo, now)
	if err != nil {
		return nil, err
	}
	p, err := s.getPresenceRaw(userID)
	if err == nil && p != nil {
		s.broadcastPresence(*p)
	}
	return p, err
}

func (s *Store) ExpireStalePresence() ([]Presence, error) {
	ttl := s.PresenceTTL()
	if ttl <= 0 {
		return nil, nil
	}
	cutoff := time.Now().Add(-ttl).Unix()
	rows, err := s.sqlDB.Query(`SELECT user_id FROM presence WHERE state != 'OFFLINE' AND last_seen < ?`, cutoff)
	if err != nil {
		return nil, err
	}
	var staleIDs []int64
	for rows.Next() {
		var uid int64
		if err := rows.Scan(&uid); err == nil {
			if !s.HasActiveGameSession(uid) {
				staleIDs = append(staleIDs, uid)
			}
		}
	}
	_ = rows.Close()

	if len(staleIDs) == 0 {
		return nil, nil
	}
	var expired []Presence
	for _, uid := range staleIDs {
		res, err := s.sqlDB.Exec(`
			UPDATE presence
			SET state='OFFLINE', title_id='', presence_group_id='', app_field='{}', room_id=0, room_info=''
			WHERE user_id=? AND state != 'OFFLINE' AND last_seen < ?`, uid, cutoff)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			if p, err := s.getPresenceRaw(uid); err == nil && p != nil {
				expired = append(expired, *p)
				s.broadcastPresence(*p)
			}
		}
	}
	return expired, nil
}

func (s *Store) SetUserRoom(userID int64, roomID uint32, roomInfo string) {
	now := time.Now().Unix()
	_, _ = s.sqlDB.Exec(`
		INSERT INTO presence (user_id, state, room_id, room_info, last_seen)
		VALUES (?, 'PLAYING', ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET room_id=excluded.room_id, room_info=excluded.room_info, last_seen=excluded.last_seen`,
		userID, int64(roomID), roomInfo, now)
	if p, err := s.getPresenceRaw(userID); err == nil && p != nil {
		s.broadcastPresence(*p)
	}
}

func (s *Store) getPresenceRaw(userID int64) (*Presence, error) {
	var p Presence
	var rid int64
	err := s.sqlDB.QueryRow(`
		SELECT u.id, u.username, u.nickname, u.friend_code, u.baas_user_id,
		       COALESCE(pr.state, 'OFFLINE'), COALESCE(pr.title_id, ''), COALESCE(pr.presence_group_id, ''),
		       COALESCE(pr.app_field, '{}'), COALESCE(pr.room_id, 0), COALESCE(pr.room_info, ''), COALESCE(pr.last_seen, 0)
		FROM users u
		LEFT JOIN presence pr ON pr.user_id = u.id
		WHERE u.id = ?`, userID).
		Scan(&p.UserID, &p.Username, &p.Nickname, &p.FriendCode, &p.BAASUserID,
			&p.State, &p.TitleID, &p.PresenceGroupID, &p.AppField, &rid, &p.RoomInfo, &p.LastSeen)
	if err != nil {
		return nil, err
	}
	p.RoomID = uint32(rid)
	return &p, nil
}

func (s *Store) GetPresence(userID int64) (*Presence, error) {
	_, _ = s.ExpireStalePresence()
	return s.getPresenceRaw(userID)
}

func (s *Store) ListAllPresence() ([]Presence, error) {
	_, _ = s.ExpireStalePresence()
	rows, err := s.sqlDB.Query(`
		SELECT u.id, u.username, u.nickname, u.friend_code, u.baas_user_id,
		       COALESCE(pr.state, 'OFFLINE'), COALESCE(pr.title_id, ''), COALESCE(pr.presence_group_id, ''),
		       COALESCE(pr.app_field, '{}'), COALESCE(pr.room_id, 0), COALESCE(pr.room_info, ''), COALESCE(pr.last_seen, 0)
		FROM users u
		LEFT JOIN presence pr ON pr.user_id = u.id
		ORDER BY CASE COALESCE(pr.state,'OFFLINE') WHEN 'PLAYING' THEN 0 WHEN 'ONLINE' THEN 1 WHEN 'INACTIVE' THEN 2 ELSE 3 END, u.nickname ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Presence
	for rows.Next() {
		var p Presence
		var rid int64
		if err := rows.Scan(&p.UserID, &p.Username, &p.Nickname, &p.FriendCode, &p.BAASUserID,
			&p.State, &p.TitleID, &p.PresenceGroupID, &p.AppField, &rid, &p.RoomInfo, &p.LastSeen); err != nil {
			return nil, err
		}
		p.RoomID = uint32(rid)
		out = append(out, p)
	}
	return out, nil
}

func (s *Store) SubscribePresence() chan Presence {
	ch := make(chan Presence, 32)
	s.mu.Lock()
	s.presence[ch] = struct{}{}
	s.mu.Unlock()
	return ch
}

func (s *Store) UnsubscribePresence(ch chan Presence) {
	s.mu.Lock()
	delete(s.presence, ch)
	s.mu.Unlock()
	close(ch)
}

func (s *Store) broadcastPresence(p Presence) {
	s.mu.Lock()
	for ch := range s.presence {
		select {
		case ch <- p:
		default:
		}
	}
	s.mu.Unlock()
}

// Persistent Portal Web Sessions

func (s *Store) SavePortalSession(token string, userID int64, ttl time.Duration) error {
	now := time.Now().Unix()
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	_, _ = s.sqlDB.Exec(`DELETE FROM portal_sessions WHERE expires_at < ?`, now)
	_, err := s.sqlDB.Exec(
		`INSERT OR REPLACE INTO portal_sessions (token, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		token, userID, now+int64(ttl.Seconds()), now,
	)
	return err
}

func (s *Store) GetPortalSessionUserID(token string) (int64, bool) {
	if token == "" {
		return 0, false
	}
	var uid, exp int64
	err := s.sqlDB.QueryRow(`SELECT user_id, expires_at FROM portal_sessions WHERE token=?`, token).Scan(&uid, &exp)
	if err != nil {
		return 0, false
	}
	if time.Now().Unix() > exp {
		_, _ = s.sqlDB.Exec(`DELETE FROM portal_sessions WHERE token=?`, token)
		return 0, false
	}
	return uid, true
}

func (s *Store) DeletePortalSession(token string) error {
	if token == "" {
		return nil
	}
	_, err := s.sqlDB.Exec(`DELETE FROM portal_sessions WHERE token=?`, token)
	return err
}

// QR Login Sessions (Console LoginApplet <-> Mobile Browser)

func GenerateQRUserCode() string {
	// Unambiguous uppercase characters (no 0/O/1/I)
	const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	max := big.NewInt(int64(len(alphabet)))
	raw := make([]byte, 8)
	for i := range raw {
		n, _ := rand.Int(rand.Reader, max)
		raw[i] = alphabet[n.Int64()]
	}
	return string(raw[:4]) + "-" + string(raw[4:])
}

func (s *Store) CreateQRLoginSession(p QRLoginParams, ttl time.Duration) (*QRLoginSession, error) {
	if ttl <= 0 {
		ttl = DefaultQRLoginTTL
	}
	if p.ClientID == "" {
		p.ClientID = "6ffd70c434d303c8"
	}
	if p.RedirectURI == "" {
		p.RedirectURI = "nintendo://account.nx.sys"
	}
	if p.ResponseType == "" {
		p.ResponseType = "code"
	}

	now := time.Now().Unix()
	// Prune stale QR rows older than 1 hour to keep SQLite tidy
	_, _ = s.sqlDB.Exec(`DELETE FROM qr_login_sessions WHERE expires_at < ?`, now-3600)

	sess := &QRLoginSession{
		ID:            RandomHex(32),
		ConsoleSecret: RandomHex(32),
		UserCode:      GenerateQRUserCode(),
		Status:        QRStatusPending,
		ClientID:      p.ClientID,
		RedirectURI:   p.RedirectURI,
		ResponseType:  p.ResponseType,
		CodeChallenge: p.CodeChallenge,
		Scope:         p.Scope,
		State:         p.State,
		Nonce:         p.Nonce,
		CreatedAt:     now,
		ExpiresAt:     now + int64(ttl.Seconds()),
	}
	if sess.ExpiresAt <= now {
		sess.ExpiresAt = now + 1
	}

	_, err := s.sqlDB.Exec(`
		INSERT INTO qr_login_sessions
		(id, console_secret, user_code, status, client_id, redirect_uri, response_type, code_challenge, scope, state, nonce, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sess.ID, sess.ConsoleSecret, sess.UserCode, sess.Status,
		sess.ClientID, sess.RedirectURI, sess.ResponseType, sess.CodeChallenge, sess.Scope, sess.State, sess.Nonce,
		sess.CreatedAt, sess.ExpiresAt,
	)
	if err != nil {
		return nil, err
	}
	return sess, nil
}

func scanQRLoginSession(row interface{ Scan(...any) error }) (*QRLoginSession, error) {
	var q QRLoginSession
	err := row.Scan(
		&q.ID, &q.ConsoleSecret, &q.UserCode, &q.Status, &q.UserID,
		&q.ClientID, &q.RedirectURI, &q.ResponseType, &q.CodeChallenge, &q.Scope, &q.State, &q.Nonce,
		&q.CreatedAt, &q.ExpiresAt, &q.ScannedAt, &q.AuthorizedAt, &q.CompletedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrQRNotFound
		}
		return nil, err
	}
	return &q, nil
}

const qrCols = `id, console_secret, user_code, status, user_id, client_id, redirect_uri, response_type, code_challenge, scope, state, nonce, created_at, expires_at, scanned_at, authorized_at, completed_at`

func (s *Store) GetQRLoginSession(id string) (*QRLoginSession, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrQRNotFound
	}
	q, err := scanQRLoginSession(s.sqlDB.QueryRow(`SELECT `+qrCols+` FROM qr_login_sessions WHERE id=?`, id))
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	if now >= q.ExpiresAt && (q.Status == QRStatusPending || q.Status == QRStatusScanned || q.Status == QRStatusAuthorized) {
		_, _ = s.sqlDB.Exec(`UPDATE qr_login_sessions SET status=? WHERE id=? AND status IN (?,?,?)`,
			QRStatusExpired, q.ID, QRStatusPending, QRStatusScanned, QRStatusAuthorized)
		q.Status = QRStatusExpired
	}
	return q, nil
}

func (s *Store) VerifyQRConsoleSecret(q *QRLoginSession, secret string) bool {
	if q == nil || secret == "" || len(q.ConsoleSecret) != len(secret) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(q.ConsoleSecret), []byte(secret)) == 1
}

func (s *Store) MarkQRSessionScanned(id string) (*QRLoginSession, error) {
	now := time.Now().Unix()
	_, _ = s.sqlDB.Exec(`
		UPDATE qr_login_sessions
		SET status=?, scanned_at=?
		WHERE id=? AND status=? AND expires_at > ?`,
		QRStatusScanned, now, strings.TrimSpace(id), QRStatusPending, now)
	return s.GetQRLoginSession(id)
}

func (s *Store) AuthorizeQRSession(id string, userID int64) (*QRLoginSession, error) {
	q, err := s.GetQRLoginSession(id)
	if err != nil {
		return nil, err
	}
	if q.Status == QRStatusExpired {
		return q, ErrQRExpired
	}
	now := time.Now().Unix()
	res, err := s.sqlDB.Exec(`
		UPDATE qr_login_sessions
		SET status=?, user_id=?, authorized_at=?
		WHERE id=? AND status IN (?,?) AND expires_at > ?`,
		QRStatusAuthorized, userID, now, q.ID, QRStatusPending, QRStatusScanned, now)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		latest, _ := s.GetQRLoginSession(q.ID)
		if latest != nil && latest.Status == QRStatusExpired {
			return latest, ErrQRExpired
		}
		return latest, ErrQRInvalidState
	}
	return s.GetQRLoginSession(q.ID)
}

func (s *Store) DenyQRSession(id string) error {
	q, err := s.GetQRLoginSession(id)
	if err != nil {
		return err
	}
	if q.Status == QRStatusExpired {
		return ErrQRExpired
	}
	now := time.Now().Unix()
	res, err := s.sqlDB.Exec(`
		UPDATE qr_login_sessions
		SET status=?
		WHERE id=? AND status IN (?,?) AND expires_at > ?`,
		QRStatusDenied, q.ID, QRStatusPending, QRStatusScanned, now)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrQRInvalidState
	}
	return nil
}

func (s *Store) CancelQRSessionByConsole(id, consoleSecret string) error {
	q, err := s.GetQRLoginSession(id)
	if err != nil {
		return err
	}
	if !s.VerifyQRConsoleSecret(q, consoleSecret) {
		return ErrQRInvalidSecret
	}
	_, err = s.sqlDB.Exec(`
		UPDATE qr_login_sessions
		SET status=?
		WHERE id=? AND status IN (?,?,?)`,
		QRStatusExpired, q.ID, QRStatusPending, QRStatusScanned, QRStatusAuthorized)
	return err
}

// ConsumeAuthorizedQRSession atomically marks an authorized QR session as completed
// (single-use) after verifying console_secret and expiration, and returns the session + user.
func (s *Store) ConsumeAuthorizedQRSession(id, consoleSecret string) (*QRLoginSession, *User, error) {
	q, err := s.GetQRLoginSession(id)
	if err != nil {
		return nil, nil, err
	}
	if !s.VerifyQRConsoleSecret(q, consoleSecret) {
		return nil, nil, ErrQRInvalidSecret
	}
	if q.Status == QRStatusExpired {
		return nil, nil, ErrQRExpired
	}
	if q.Status != QRStatusAuthorized || !q.UserID.Valid {
		return nil, nil, ErrQRInvalidState
	}

	now := time.Now().Unix()
	res, err := s.sqlDB.Exec(`
		UPDATE qr_login_sessions
		SET status=?, completed_at=?
		WHERE id=? AND status=? AND expires_at > ?`,
		QRStatusCompleted, now, q.ID, QRStatusAuthorized, now)
	if err != nil {
		return nil, nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, nil, ErrQRInvalidState
	}

	u, err := s.GetUserByID(q.UserID.Int64)
	if err != nil {
		return nil, nil, err
	}
	q.Status = QRStatusCompleted
	q.CompletedAt = now
	return q, u, nil
}

// ExpireQRSessionNow marks a QR session as expired immediately (useful for testing/admin).
func (s *Store) ExpireQRSessionNow(id string) error {
	_, err := s.sqlDB.Exec(`UPDATE qr_login_sessions SET status=?, expires_at=? WHERE id=?`,
		QRStatusExpired, time.Now().Unix()-1, strings.TrimSpace(id))
	return err
}
