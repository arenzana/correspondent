package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Access codes let someone into one account without its password or
// passkeys: an admin makes one for, say, Apple's App Review. They are long
// and random (never chosen by hand), stored only as a hash, may expire, and
// revoking one ends every session and token it opened.

// codeAlphabet leaves out characters that are easy to misread (0 o 1 i l).
const codeAlphabet = "23456789abcdefghjkmnpqrstuvwxyz"

// codeLength is 28 characters of a 31-letter alphabet: about 139 bits.
const codeLength = 28

// AccessCode is a code as the admin sees it (never the code itself).
type AccessCode struct {
	ID         int64  `json:"id"`
	UserID     int64  `json:"userId"`
	Username   string `json:"username"`
	Note       string `json:"note"`
	CreatedBy  string `json:"createdBy"`
	CreatedAt  int64  `json:"createdAt"`
	ExpiresAt  int64  `json:"expiresAt"` // 0: never
	LastUsedAt int64  `json:"lastUsedAt"`
	Uses       int    `json:"uses"`
}

// newCode returns a random code, grouped in fours for reading aloud and
// typing: "k7mq-3xhz-…".
func newCode() (string, error) {
	buf := make([]byte, codeLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	var b strings.Builder
	n := byte(len(codeAlphabet))
	limit := 256 - 256%int(n) // reject bytes that would bias the draw
	for i := 0; i < codeLength; {
		if int(buf[i]) >= limit {
			if _, err := rand.Read(buf[i : i+1]); err != nil {
				return "", err
			}
			continue
		}
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(codeAlphabet[buf[i]%n])
		i++
	}
	return b.String(), nil
}

// NormalizeCode reads a code as typed: case, spaces and dashes don't matter.
func NormalizeCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(code) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func hashCode(code string) string { return hashToken("access:" + NormalizeCode(code)) }

// CreateAccessCode makes a code for an account; it is returned once. ttl 0
// never expires. by is the admin who made it (0: the command line).
func (s *Store) CreateAccessCode(ctx context.Context, userID int64, note string, by int64, ttl time.Duration) (string, AccessCode, error) {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 120 {
		return "", AccessCode{}, errors.New("keep the note short")
	}
	var username string
	if err := s.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, userID).Scan(&username); errors.Is(err, sql.ErrNoRows) {
		return "", AccessCode{}, ErrNotFound
	} else if err != nil {
		return "", AccessCode{}, err
	}
	code, err := newCode()
	if err != nil {
		return "", AccessCode{}, err
	}
	now := time.Now()
	var expires, creator any
	if ttl > 0 {
		expires = now.Add(ttl).Unix()
	}
	if by != 0 {
		creator = by
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO access_codes (user_id, code_hash, note, created_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)`, userID, hashCode(code), note, creator, now.Unix(), expires)
	if err != nil {
		return "", AccessCode{}, err
	}
	id, _ := res.LastInsertId()
	c := AccessCode{ID: id, UserID: userID, Username: username, Note: note, CreatedAt: now.Unix()}
	if ttl > 0 {
		c.ExpiresAt = now.Add(ttl).Unix()
	}
	return code, c, nil
}

// AccessCodes lists every unexpired code, newest first, for the admin.
func (s *Store) AccessCodes(ctx context.Context) ([]AccessCode, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id, c.user_id, u.username, c.note, COALESCE(b.username, ''), c.created_at,
		COALESCE(c.expires_at, 0), c.last_used_at, c.uses
		FROM access_codes c JOIN users u ON u.id = c.user_id LEFT JOIN users b ON b.id = c.created_by
		WHERE c.expires_at IS NULL OR c.expires_at > ? ORDER BY c.created_at DESC, c.id DESC`, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccessCode
	for rows.Next() {
		var c AccessCode
		if err := rows.Scan(&c.ID, &c.UserID, &c.Username, &c.Note, &c.CreatedBy, &c.CreatedAt, &c.ExpiresAt, &c.LastUsedAt, &c.Uses); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// RevokeAccessCode deletes a code; the sessions and tokens it opened end
// with it.
func (s *Store) RevokeAccessCode(ctx context.Context, id int64) error {
	return checkAffected(s.db.ExecContext(ctx, `DELETE FROM access_codes WHERE id = ?`, id))
}

// CheckAccessCode returns the account a current code opens and the code's
// ID, and notes its use. A username, if given, must be the code's account.
// Like CheckPassword, ErrDisabled comes only after the code was right.
func (s *Store) CheckAccessCode(ctx context.Context, username, code string) (*User, int64, error) {
	if len(NormalizeCode(code)) != codeLength {
		return nil, 0, ErrNotFound
	}
	var (
		u        User
		codeID   int64
		apiHash  sql.NullString
		disabled sql.NullInt64
	)
	now := time.Now().Unix()
	err := s.db.QueryRowContext(ctx, `SELECT c.id, u.id, u.username, u.api_hash, u.prefs, u.role, u.demo, u.disabled_at
		FROM access_codes c JOIN users u ON u.id = c.user_id
		WHERE c.code_hash = ? AND (c.expires_at IS NULL OR c.expires_at > ?)`, hashCode(code), now).
		Scan(&codeID, &u.ID, &u.Username, &apiHash, &u.Prefs, &u.Role, &u.Demo, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNotFound
	} else if err != nil {
		return nil, 0, err
	}
	if username = strings.TrimSpace(username); username != "" && !strings.EqualFold(username, u.Username) {
		return nil, 0, ErrNotFound
	}
	if disabled.Valid {
		return nil, 0, ErrDisabled
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE access_codes SET last_used_at = ?, uses = uses + 1 WHERE id = ?`, now, codeID); err != nil {
		return nil, 0, err
	}
	u.HasAPI = apiHash.Valid
	return &u, codeID, nil
}

// TieToAccessCode marks a session or API token (by its secret) as opened
// with a code, so it ends when the code is revoked or expires.
func (s *Store) TieToAccessCode(ctx context.Context, secret string, codeID int64) error {
	h := hashToken(secret)
	if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET access_code_id = ? WHERE token_hash = ?`, codeID, h); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET access_code_id = ? WHERE token_hash = ?`, codeID, h)
	return err
}

// codeCurrent is a SQL condition with one parameter (now): the row of the
// given table alias wasn't opened with a code that has since expired.
// Revoked codes take their rows with them.
func codeCurrent(alias string) string {
	return `(` + alias + `.access_code_id IS NULL OR EXISTS (SELECT 1 FROM access_codes c
	WHERE c.id = ` + alias + `.access_code_id AND (c.expires_at IS NULL OR c.expires_at > ?)))`
}
