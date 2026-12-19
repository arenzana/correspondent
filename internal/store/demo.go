package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// A demo account (the App Review account) is shared by whoever holds its
// access code, so it keeps nothing personal: no AI or read-aloud keys, no
// integrations, no app password or passkeys. It follows at most
// DemoMaxFeeds feeds, and every night it goes back to its sample state.

// DemoMaxFeeds bounds what a demo account stores.
const DemoMaxFeeds = 25

// ErrDemo refuses a change a shared demo account must not keep.
var ErrDemo = errors.New("this is a shared demo account, so it can't keep keys, passwords or passkeys")

// ErrDemoLimit is returned when a demo account would follow too many feeds.
var ErrDemoLimit = fmt.Errorf("the demo account follows at most %d feeds", DemoMaxFeeds)

// SetDemo marks an account as a demo account, or not.
func (s *Store) SetDemo(ctx context.Context, userID int64, demo bool) error {
	return checkAffected(s.db.ExecContext(ctx, `UPDATE users SET demo = ? WHERE id = ?`, demo, userID))
}

// IsDemo reports whether an account is a demo account.
func (s *Store) IsDemo(ctx context.Context, userID int64) bool {
	var demo bool
	s.db.QueryRowContext(ctx, `SELECT demo FROM users WHERE id = ?`, userID).Scan(&demo)
	return demo
}

// DemoAccounts lists the demo accounts' IDs.
func (s *Store) DemoAccounts(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM users WHERE demo = 1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// feedRoom checks a demo account may follow one more feed (url it already
// follows doesn't count).
func (s *Store) feedRoom(ctx context.Context, userID int64, url string) error {
	var demo bool
	var n int
	var has bool
	err := s.db.QueryRowContext(ctx, `SELECT demo, (SELECT COUNT(*) FROM feeds WHERE user_id = ?1),
		EXISTS (SELECT 1 FROM feeds WHERE user_id = ?1 AND url = ?2) FROM users WHERE id = ?1`, userID, url).Scan(&demo, &n, &has)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if demo && !has && n >= DemoMaxFeeds {
		return ErrDemoLimit
	}
	return nil
}

// ClearAccountData removes everything an account holds but keeps the
// account itself and its access codes: feeds and articles, folders,
// searches, preferences, keys, integrations, passkeys, app password, API
// tokens and notification devices. endSessions also signs every device out.
// It is how a demo account goes back to empty, before its samples return.
func (s *Store) ClearAccountData(ctx context.Context, userID int64, endSessions bool) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkAffected(tx.ExecContext(ctx, `UPDATE users SET prefs = '{}', ai_key = NULL, ai_config = '',
			speech_key = NULL, speech_config = '', api_hash = NULL, legacy_auth = 0 WHERE id = ?`, userID)); err != nil {
			return err
		}
		for _, q := range []string{
			`DELETE FROM feeds WHERE user_id = ?`, // articles go with them
			`DELETE FROM folders WHERE user_id = ?`,
			`DELETE FROM searches WHERE user_id = ?`,
			`DELETE FROM integrations WHERE user_id = ?`,
			`DELETE FROM passkeys WHERE user_id = ?`,
			`DELETE FROM api_tokens WHERE user_id = ?`,
			`DELETE FROM push_subscriptions WHERE user_id = ?`,
			`DELETE FROM apns_devices WHERE user_id = ?`,
			`DELETE FROM journal WHERE user_id = ?`,
			`DELETE FROM sessions WHERE user_id = ? AND kind = 'greader'`,
		} {
			if _, err := tx.ExecContext(ctx, q, userID); err != nil {
				return err
			}
		}
		if endSessions {
			_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
			return err
		}
		return nil
	})
}
