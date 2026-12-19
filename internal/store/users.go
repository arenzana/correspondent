package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID       int64
	Username string
	HasAPI   bool
	Prefs    string // opaque JSON owned by the UI
	Role     string // RoleAdmin or RoleUser
	Demo     bool   // a shared demo account (see demo.go)
}

// Roles.
const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// ErrDisabled is returned for a disabled account, but only once its
// password was right, so it never reveals which accounts exist.
var ErrDisabled = errors.New("this account is disabled")

func (s *Store) CreateUser(ctx context.Context, username, password string) (int64, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return 0, err
	}
	// The first account on a server is its admin.
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, created_at, role)
		 VALUES (?, ?, ?, CASE WHEN EXISTS (SELECT 1 FROM users) THEN 'user' ELSE 'admin' END)`,
		username, string(hash), time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SetAI stores a user's sealed AI key and AI config (JSON); nil and "" clear
// them.
func (s *Store) SetAI(ctx context.Context, userID int64, sealed []byte, config string) error {
	return checkAffected(s.db.ExecContext(ctx, `UPDATE users SET ai_key = ?, ai_config = ? WHERE id = ?`, sealed, config, userID))
}

// AI returns a user's sealed AI key (nil if none) and AI config.
func (s *Store) AI(ctx context.Context, userID int64) (sealed []byte, config string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT ai_key, ai_config FROM users WHERE id = ?`, userID).Scan(&sealed, &config)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return sealed, config, err
}

// SetSpeech stores a user's sealed text-to-speech key and config (JSON);
// nil and "" clear them.
func (s *Store) SetSpeech(ctx context.Context, userID int64, sealed []byte, config string) error {
	return checkAffected(s.db.ExecContext(ctx, `UPDATE users SET speech_key = ?, speech_config = ? WHERE id = ?`, sealed, config, userID))
}

// Speech returns a user's sealed text-to-speech key (nil if none) and config.
func (s *Store) Speech(ctx context.Context, userID int64) (sealed []byte, config string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT speech_key, speech_config FROM users WHERE id = ?`, userID).Scan(&sealed, &config)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return sealed, config, err
}

// SetAPIPassword sets the separate password used by Reeder and other Google
// Reader clients. The web password never authenticates the API. Clients
// signed in with the old one are signed out: changing it is how a reader
// shuts out a lost device.
func (s *Store) SetAPIPassword(ctx context.Context, userID int64, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET api_hash = ? WHERE id = ?`, string(hash), userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND kind = 'greader'`, userID)
		return err
	})
}

// dummyHash keeps failed logins for unknown users as slow as for known ones.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("correspondent"), bcrypt.DefaultCost)

// CheckPassword verifies a web (api=false) or API (api=true) password.
func (s *Store) CheckPassword(ctx context.Context, username, password string, api bool) (*User, error) {
	var (
		u        User
		webHash  string
		apiHash  sql.NullString
		disabled sql.NullInt64
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, username, password_hash, api_hash, prefs, role, demo, disabled_at FROM users WHERE username = ?`, username).
		Scan(&u.ID, &u.Username, &webHash, &apiHash, &u.Prefs, &u.Role, &u.Demo, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	hash := webHash
	if api {
		if !apiHash.Valid {
			bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
			return nil, ErrNotFound
		}
		hash = apiHash.String
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil, ErrNotFound
	}
	if disabled.Valid {
		return nil, ErrDisabled
	}
	u.HasAPI = apiHash.Valid
	return &u, nil
}

func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	var (
		u       User
		apiHash sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, username, api_hash, prefs, role, demo FROM users WHERE id = ?`, id).
		Scan(&u.ID, &u.Username, &apiHash, &u.Prefs, &u.Role, &u.Demo)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	u.HasAPI = apiHash.Valid
	return &u, err
}

// Active reports whether the account exists and isn't disabled.
func (s *Store) Active(ctx context.Context, id int64) bool {
	var one int
	return s.db.QueryRowContext(ctx, `SELECT 1 FROM users WHERE id = ? AND disabled_at IS NULL`, id).Scan(&one) == nil
}

func (s *Store) UserIDByName(ctx context.Context, username string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, username).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

func (s *Store) SetPrefs(ctx context.Context, userID int64, prefs string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET prefs = ? WHERE id = ?`, prefs, userID)
	return err
}

// MergePrefs applies a JSON merge patch (RFC 7396) to the stored
// preferences in one statement, so devices changing different settings at
// the same time don't undo each other: only the keys sent change, and a
// null removes one.
func (s *Store) MergePrefs(ctx context.Context, userID int64, patch string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE users SET prefs = json_patch(CASE WHEN json_valid(prefs) AND json_type(prefs) = 'object' THEN prefs ELSE '{}' END, ?) WHERE id = ?`,
		patch, userID)
	return err
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CreateSession issues an opaque random token; only its hash is stored.
// client names the device ("Safari on iPhone"), for the reader's list of
// sessions.
func (s *Store) CreateSession(ctx context.Context, userID int64, kind string, ttl time.Duration, client ...string) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	now := time.Now()
	name := ""
	if len(client) > 0 {
		name = client[0]
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, kind, created_at, expires_at, client, last_seen_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		hashToken(token), userID, kind, now.Unix(), now.Add(ttl).Unix(), name, now.Unix())
	if err == nil {
		_, err = s.db.ExecContext(ctx, `UPDATE users SET last_seen_at = ? WHERE id = ?`, now.Unix(), userID)
	}
	return token, err
}

// SessionUser returns the account a session belongs to, if the session is
// current and the account enabled. It notes when the session was last used
// (at most every few minutes, to keep writes rare).
func (s *Store) SessionUser(ctx context.Context, token, kind string) (int64, error) {
	var userID, seen int64
	hash := hashToken(token)
	now := time.Now().Unix()
	err := s.db.QueryRowContext(ctx,
		`SELECT s.user_id, s.last_seen_at FROM sessions s JOIN users u ON u.id = s.user_id
		  WHERE s.token_hash = ? AND s.kind = ? AND s.expires_at > ? AND u.disabled_at IS NULL AND `+codeCurrent("s"),
		hash, kind, now, now).Scan(&userID, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err == nil && now-seen > 300 {
		s.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, now, hash)
		s.db.ExecContext(ctx, `UPDATE users SET last_seen_at = ? WHERE id = ?`, now, userID)
	}
	return userID, err
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// PurgeSessions deletes expired sessions.
func (s *Store) PurgeSessions(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
