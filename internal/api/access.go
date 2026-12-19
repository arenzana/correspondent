package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/arenzana/correspondent/internal/store"
)

// --- access codes ------------------------------------------------------------

// maxCodeDays bounds how long an access code may last when it expires.
const maxCodeDays = 365

// codeUser checks an access code at sign-in, throttled per client like a
// password. It writes the failure itself and returns nil then.
func (a *API) codeUser(w http.ResponseWriter, r *http.Request, username, code string) (*store.User, int64) {
	ip := a.ClientIP.Of(r)
	if !a.Limiter.Attempt(ip) {
		fail(w, http.StatusTooManyRequests, "Too many sign-in attempts. Wait a minute and try again.")
		return nil, 0
	}
	u, codeID, err := a.Store.CheckAccessCode(r.Context(), username, code)
	switch {
	case errors.Is(err, store.ErrDisabled):
		fail(w, http.StatusForbidden, "This account is disabled. Ask your admin.")
		return nil, 0
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusUnauthorized, "That access code isn't valid: check it, or ask for a new one.")
		return nil, 0
	case err != nil:
		a.internal(w, err)
		return nil, 0
	}
	a.Limiter.Forgive(ip)
	return u, codeID
}

// adminCreateAccessCode makes a code for an account; it is shown once.
func (a *API) adminCreateAccessCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID int64  `json:"userId"`
		Note   string `json:"note"`
		Days   int    `json:"days"` // 0: never expires
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Days < 0 || in.Days > maxCodeDays {
		fail(w, http.StatusBadRequest, "Choose an expiry of at most a year, or none.")
		return
	}
	code, info, err := a.Store.CreateAccessCode(r.Context(), in.UserID, in.Note, userID(r), time.Duration(in.Days)*24*time.Hour)
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "That account doesn't exist.")
		return
	case err != nil && strings.HasPrefix(err.Error(), "keep"):
		fail(w, http.StatusBadRequest, sentence(err.Error()))
		return
	case err != nil:
		a.internal(w, err)
		return
	}
	a.Log.Info("access code created", "for", info.Username, "by", userID(r), "expires", info.ExpiresAt)
	reply(w, map[string]any{"code": code, "info": info})
}

func (a *API) adminRevokeAccessCode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	a.result(w, a.Store.RevokeAccessCode(r.Context(), id))
}

// --- demo accounts -----------------------------------------------------------

// demoGuard refuses a change a shared demo account must not keep (keys,
// passwords, passkeys, credentials for other services).
func (a *API) demoGuard(w http.ResponseWriter, r *http.Request) bool {
	if a.Store.IsDemo(r.Context(), userID(r)) {
		fail(w, http.StatusForbidden, sentence(store.ErrDemo.Error()))
		return false
	}
	return true
}

// noDemo wraps a handler with demoGuard.
func (a *API) noDemo(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.demoGuard(w, r) {
			next(w, r)
		}
	}
}

// adminResetDemo puts a demo account back to its sample state now, as the
// nightly reset does.
func (a *API) adminResetDemo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.Store.IsDemo(r.Context(), id) {
		fail(w, http.StatusBadRequest, "Only a demo account can be reset.")
		return
	}
	if a.ResetDemo == nil {
		fail(w, http.StatusNotImplemented, "Demo accounts can't be reset on this server.")
		return
	}
	// Subscribing fetches every sample feed: let it finish even if the
	// page stops waiting.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
	defer cancel()
	if err := a.ResetDemo(ctx, id); err != nil {
		a.internal(w, err)
		return
	}
	a.Notify(id)
	w.WriteHeader(http.StatusNoContent)
}

// --- deleting your own account -----------------------------------------------

// deleteOwnAccount removes the signed-in account and everything that is
// theirs, from the web or the apps (with an API token). The reader confirms
// with their username and proves it's them again with their password or an
// access code, so a stolen session or token alone can't do it. The last
// admin can't delete themselves. A demo account is emptied and signed out
// instead, so the next reviewer can still sign in; its samples return in
// the nightly reset.
func (a *API) deleteOwnAccount(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password, Code string }
	if !decode(w, r, &in) {
		return
	}
	uid := userID(r)
	u, err := a.Store.UserByID(r.Context(), uid)
	if err != nil {
		a.result(w, err)
		return
	}
	if !strings.EqualFold(strings.TrimSpace(in.Username), u.Username) {
		fail(w, http.StatusBadRequest, "Type your username to confirm.")
		return
	}
	key := "delete:" + strconv.FormatInt(uid, 10)
	if !a.Limiter.Attempt(key) {
		fail(w, http.StatusTooManyRequests, "Too many attempts. Wait a minute and try again.")
		return
	}
	proved := false
	if in.Code != "" {
		cu, _, err := a.Store.CheckAccessCode(r.Context(), u.Username, in.Code)
		proved = err == nil && cu.ID == uid
	} else {
		proved = a.Store.CheckUserPassword(r.Context(), uid, in.Password)
	}
	if !proved {
		fail(w, http.StatusUnauthorized, "That password or access code isn't right.")
		return
	}
	a.Limiter.Forgive(key)
	if u.Demo {
		err = a.Store.ClearAccountData(r.Context(), uid, true)
	} else {
		err = a.Store.DeleteAccount(r.Context(), uid)
	}
	if errors.Is(err, store.ErrLastAdmin) {
		fail(w, http.StatusConflict, "You're the server's only admin. Make someone else an admin first.")
		return
	}
	if err != nil {
		a.internal(w, err)
		return
	}
	a.Log.Info("account deleted by its owner", "user", uid, "demo", u.Demo)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.Secure})
	w.WriteHeader(http.StatusNoContent)
}
