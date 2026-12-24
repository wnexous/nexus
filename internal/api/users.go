package api

import (
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"nexus/internal/db"
)

// The people who use Nexus are all the same: each sees and does what the
// others do, and lets others in. All of it is for a person logged in on the
// web: an agent or an API token, which an agent may hold, lets nobody in.

const maxLogins = 100 // of a listing

// userView is a user, as the others see it.
type userView struct {
	Handle     string     `json:"handle"`
	Email      string     `json:"email"`
	Name       string     `json:"name"`
	Enabled    bool       `json:"enabled"`
	MustChange bool       `json:"must_change"` // it still logs in with a password someone else chose
	TwoStep    bool       `json:"two_step"`
	CreatedAt  time.Time  `json:"created_at"`
	LastLogin  *time.Time `json:"last_login"`
	Sessions   int64      `json:"sessions"` // where it is logged in now
}

func (s *Server) listUsers(_ http.ResponseWriter, r *http.Request) (any, error) {
	users, err := s.q.ListUsers(r.Context())
	if err != nil {
		return nil, err
	}
	logins, err := s.q.LastLogins(r.Context())
	if err != nil {
		return nil, err
	}
	last := map[int64]*time.Time{}
	for _, l := range logins {
		last[l.UserID] = &l.At
	}
	out := []userView{}
	for _, u := range users {
		out = append(out, userView{u.Handle, u.Email, u.Name, u.Enabled, u.MustChange, u.TwoStep, u.CreatedAt, last[u.ID], u.Sessions})
	}
	return out, nil
}

// checkUser checks what is said of a user.
func checkUser(email, name string) error {
	at := strings.Index(email, "@")
	if at < 1 || at == len(email)-1 || strings.ContainsAny(email, " \t\r\n") || len(email) > 254 {
		return fail(http.StatusBadRequest, "the email isn't one")
	}
	if strings.TrimSpace(name) == "" || len(name) > 100 {
		return fail(http.StatusBadRequest, "the name needs 1 to 100 characters")
	}
	return nil
}

// createUser lets someone in, with a password that who creates it chose and
// passes on: the new user chooses its own at the first login.
func (s *Server) createUser(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Email    string `json:"email"`
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	in.Email, in.Name = strings.TrimSpace(in.Email), strings.TrimSpace(in.Name)
	if err := checkUser(in.Email, in.Name); err != nil {
		return nil, err
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	handle, err := s.q.CreateUser(r.Context(), db.CreateUserParams{Email: in.Email, Name: in.Name, PasswordHash: hash})
	if err != nil {
		return nil, err
	}
	return map[string]string{"handle": handle}, nil
}

// updateUser changes a user's email and name, and turns it on or off: one
// that is off logs in nowhere, and what it did keeps its name. Nobody turns
// itself off, so there is always someone who gets in.
func (s *Server) updateUser(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Email   string `json:"email"`
		Name    string `json:"name"`
		Enabled *bool  `json:"enabled"` // left out, it stays as it is
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	in.Email, in.Name = strings.TrimSpace(in.Email), strings.TrimSpace(in.Name)
	if err := checkUser(in.Email, in.Name); err != nil {
		return nil, err
	}
	handle := r.PathValue("handle")
	if isFalse(in.Enabled) && handle == person(r).Handle {
		return nil, fail(http.StatusBadRequest, "you can't turn yourself off: someone else does it")
	}
	return nil, s.inTx(r.Context(), func(q *db.Queries) error {
		user, err := q.UserByHandle(r.Context(), handle)
		if err != nil {
			return err
		}
		_, err = q.UpdateUser(r.Context(), db.UpdateUserParams{Handle: handle, Email: in.Email, Name: in.Name, Enabled: in.Enabled})
		if err != nil || !isFalse(in.Enabled) {
			return err
		}
		return q.DeleteUserSessions(r.Context(), user.ID)
	})
}

// other is the user a route names, who isn't the one asking: what one does
// to its own login asks for its password, in the routes of /api/me.
func (s *Server) other(r *http.Request) (db.User, error) {
	handle := r.PathValue("handle")
	if handle == person(r).Handle {
		return db.User{}, fail(http.StatusBadRequest, "for your own login, use the routes of /api/me")
	}
	return s.q.UserByHandle(r.Context(), handle)
}

// resetPassword gives a user a password, for one who forgot its own: it is
// logged out everywhere, and chooses another at the next login.
func (s *Server) resetPassword(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Password string `json:"password"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	user, err := s.other(r)
	if err != nil {
		return nil, err
	}
	return nil, s.inTx(r.Context(), func(q *db.Queries) error {
		if err := q.SetPassword(r.Context(), db.SetPasswordParams{ID: user.ID, PasswordHash: hash, MustChange: true}); err != nil {
			return err
		}
		return q.DeleteUserSessions(r.Context(), user.ID)
	})
}

// resetTwoStep turns a user's two-step login off, for one who lost the
// phone: it logs in with the password alone until it sets it up again.
func (s *Server) resetTwoStep(_ http.ResponseWriter, r *http.Request) (any, error) {
	user, err := s.other(r)
	if err != nil {
		return nil, err
	}
	return nil, s.q.TurnTotpOff(r.Context(), user.ID)
}

// logOutUser logs a user out everywhere, itself too.
func (s *Server) logOutUser(_ http.ResponseWriter, r *http.Request) (any, error) {
	user, err := s.q.UserByHandle(r.Context(), r.PathValue("handle"))
	if err != nil {
		return nil, err
	}
	return nil, s.q.DeleteUserSessions(r.Context(), user.ID)
}

func (s *Server) listLogins(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListLogins(r.Context(), maxLogins)
}

// myself is the user who asks, once its password is given again: what
// changes a login isn't done with a stolen cookie alone. Wrong passwords are
// counted as wrong logins of the user are.
func (s *Server) myself(r *http.Request, password string) (db.User, error) {
	user, err := s.q.UserByHandle(r.Context(), person(r).Handle)
	if err != nil {
		return db.User{}, err
	}
	now := time.Now()
	if !s.tries.take("user "+user.Email, triesPerUser, now) {
		return db.User{}, fail(http.StatusTooManyRequests, "too many attempts, wait a little")
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return db.User{}, fail(http.StatusForbidden, "wrong password")
	}
	s.tries.forgive("user "+user.Email, now)
	return user, nil
}

// changePassword changes the password of who asks, and logs it out
// everywhere else.
func (s *Server) changePassword(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	user, err := s.myself(r, in.Current)
	if err != nil {
		return nil, err
	}
	if in.Password == in.Current {
		return nil, fail(http.StatusBadRequest, "the new password is the old one")
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	return nil, s.inTx(r.Context(), func(q *db.Queries) error {
		if err := q.SetPassword(r.Context(), db.SetPasswordParams{ID: user.ID, PasswordHash: hash}); err != nil {
			return err
		}
		return q.DeleteOtherSessions(r.Context(), db.DeleteOtherSessionsParams{UserID: user.ID, TokenHash: sessionHash(r)})
	})
}

// startTwoStep makes the secret of an authenticator app, for who asks to put
// in the app: it counts only once a code of it is given.
func (s *Server) startTwoStep(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Password string `json:"password"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	user, err := s.myself(r, in.Password)
	if err != nil {
		return nil, err
	}
	if user.TotpSecret != "" {
		return nil, fail(http.StatusConflict, "your two-step login is on already: turn it off first")
	}
	secret := newTotpSecret()
	if err := s.q.SetTotpPending(r.Context(), db.SetTotpPendingParams{ID: user.ID, TotpPending: secret}); err != nil {
		return nil, err
	}
	return map[string]string{"secret": secret, "uri": totpURI(secret, user.Email)}, nil
}

// confirmTwoStep turns the two-step login on, with a code of the app that
// got the secret: from then on a login asks for a code too.
func (s *Server) confirmTwoStep(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Code string `json:"code"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	user, err := s.q.UserByHandle(r.Context(), person(r).Handle)
	if err != nil {
		return nil, err
	}
	if user.TotpPending == "" {
		return nil, fail(http.StatusConflict, "start setting the two-step login up first")
	}
	now := time.Now()
	if !s.tries.take("user "+user.Email, triesPerUser, now) {
		return nil, fail(http.StatusTooManyRequests, "too many attempts, wait a little")
	}
	step, ok := totpCheck(user.TotpPending, in.Code, now)
	if !ok {
		return nil, fail(http.StatusBadRequest, "wrong code")
	}
	s.tries.forgive("user "+user.Email, now)
	return nil, found(s.q.TurnTotpOn(r.Context(), db.TurnTotpOnParams{ID: user.ID, TotpPending: user.TotpPending, TotpStep: step}))
}

// stopTwoStep turns the two-step login of who asks off.
func (s *Server) stopTwoStep(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Password string `json:"password"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	user, err := s.myself(r, in.Password)
	if err != nil {
		return nil, err
	}
	return nil, s.q.TurnTotpOff(r.Context(), user.ID)
}
