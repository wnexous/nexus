package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"nexus/internal/caller"
	"nexus/internal/db"
)

const (
	cookieName  = "nexus_session"
	sessionTime = 30 * 24 * time.Hour
	minPassword = 12
	maxPassword = 72 // bytes: what bcrypt takes
)

// What the web app tells apart, to ask for more.
const (
	codeNeeded     = "the code of your authenticator app is needed"
	passwordNeeded = "choose a new password first"
	onlyInBrowser  = "only a person, logged in on the web, does this"
)

// hashPassword checks a new password and returns what is kept of it.
func hashPassword(password string) (string, error) {
	if len(password) < minPassword {
		return "", fail(http.StatusBadRequest, fmt.Sprintf("the password needs at least %d characters", minPassword))
	}
	if len(password) > maxPassword {
		return "", fail(http.StatusBadRequest, fmt.Sprintf("the password takes up to %d bytes", maxPassword))
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

// SaveUser creates a user. If the email already has one, it changes its name
// and password, logs it out everywhere, turns it on and turns its two-step
// login off: it is the way back in for who lost everything else.
func SaveUser(ctx context.Context, pool *pgxpool.Pool, email, name, password string) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		id, err := q.SaveUser(ctx, db.SaveUserParams{Email: email, Name: name, PasswordHash: hash})
		if err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, id)
	})
}

// noUser is compared when the email has no user, so that it takes as long as
// a wrong password and doesn't tell which emails exist.
var noUser, _ = bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.DefaultCost)

// meView is what a person sees of its own login.
type meView struct {
	Email      string `json:"email"`
	Name       string `json:"name"`
	Handle     string `json:"handle"`
	MustChange bool   `json:"must_change"` // the password, before anything else
	TwoStep    bool   `json:"two_step"`    // whether it logs in with a code too
}

// login checks a password, and the code of an authenticator app if the user
// set one up. Wrong attempts are counted, by address and by user: see tries.
func (s *Server) login(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if len(email) > 254 {
		email = email[:254]
	}
	now, from := time.Now(), s.from(r)
	wait := fail(http.StatusTooManyRequests, "too many attempts, wait a little")
	if !s.tries.take("from "+from, triesPerAddress, now) {
		return nil, wait
	}
	if !s.logins.Allow() {
		return nil, wait
	}
	user, err := s.q.UserByEmail(r.Context(), email)
	hash, known := []byte(user.PasswordHash), false
	if errors.Is(err, pgx.ErrNoRows) {
		hash = noUser
	} else if err != nil {
		return nil, err
	} else if known, err = s.q.KnownAddress(r.Context(), db.KnownAddressParams{UserID: &user.ID, Ip: from}); err != nil {
		return nil, err
	}
	if !known && !s.tries.take("user "+email, triesPerUser, now) {
		return nil, wait
	}
	note := func(ok bool, why string) error {
		var id *int64
		if user.ID != 0 {
			id = &user.ID
		}
		return s.q.AddLogin(r.Context(), db.AddLoginParams{
			Email: plain(email, 254), UserID: id, Ok: ok, Why: why, Ip: from, Agent: plain(r.UserAgent(), 300),
		})
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(in.Password)) != nil || user.ID == 0 {
		if err := note(false, "password"); err != nil {
			return nil, err
		}
		return nil, fail(http.StatusUnauthorized, "wrong email or password")
	}
	if !user.Enabled {
		if err := note(false, "off"); err != nil {
			return nil, err
		}
		return nil, fail(http.StatusForbidden, "this user is turned off")
	}
	right := func() {
		s.tries.forgive("from "+from, now)
		s.tries.forgive("user "+email, now)
	}
	if user.TotpSecret != "" {
		if strings.TrimSpace(in.Code) == "" {
			right() // so far
			return nil, fail(http.StatusUnauthorized, codeNeeded)
		}
		step, ok := totpCheck(user.TotpSecret, in.Code, now)
		if ok { // and never taken before
			taken, err := s.q.TakeTotpStep(r.Context(), db.TakeTotpStepParams{ID: user.ID, TotpStep: step})
			if err != nil {
				return nil, err
			}
			ok = taken == 1
		}
		if !ok {
			if err := note(false, "code"); err != nil {
				return nil, err
			}
			return nil, fail(http.StatusUnauthorized, "wrong code")
		}
	}
	right()
	if err := note(true, ""); err != nil {
		return nil, err
	}
	if err := s.q.DeleteExpiredSessions(r.Context()); err != nil {
		return nil, err
	}
	if err := s.q.DeleteOldLogins(r.Context()); err != nil {
		return nil, err
	}
	token := rand.Text()
	err = s.q.CreateUserSession(r.Context(), db.CreateUserSessionParams{
		TokenHash: hashToken(token), UserID: user.ID, ExpiresAt: time.Now().Add(sessionTime),
	})
	if err != nil {
		return nil, err
	}
	setCookie(w, r, token, int(sessionTime.Seconds()))
	return meView{user.Email, user.Name, user.Handle, user.MustChange, user.TotpSecret != ""}, nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := s.q.DeleteUserSession(r.Context(), sessionHash(r)); err != nil {
		return nil, err
	}
	setCookie(w, r, "", -1)
	return nil, nil
}

func (s *Server) me(_ http.ResponseWriter, r *http.Request) (any, error) {
	user, err := s.q.UserBySession(r.Context(), sessionHash(r))
	if err != nil {
		return nil, err
	}
	return meView{user.Email, user.Name, user.Handle, user.MustChange, user.TwoStep}, nil
}

// plain is a text that came from outside as the database takes it, cut.
func plain(text string, max int) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "")
	if len(text) > max {
		text = strings.ToValidUTF8(text[:max], "")
	}
	return text
}

type personKey struct{}

// person is who is logged in on the web and asks: what loggedIn found.
func person(r *http.Request) db.UserBySessionRow {
	user, _ := r.Context().Value(personKey{}).(db.UserBySessionRow)
	return user
}

// loggedIn lets through, as far as who says, a logged in person, one with an
// API token, and an agent: only Nexus can make a request of an agent. A
// person whose password someone else chose does only what is free until it
// chooses one.
func (s *Server) loggedIn(who level, free bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		refuse := func(err error) {
			handle(func(http.ResponseWriter, *http.Request) (any, error) { return nil, err })(w, r)
		}
		if caller.Agent(r.Context()) != "" {
			switch who {
			case all:
				next(w, r)
			case people:
				refuse(fail(http.StatusForbidden, "this is only for people"))
			default:
				refuse(fail(http.StatusForbidden, onlyInBrowser))
			}
			return
		}
		if ok, err := s.bearer(r); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			refuse(err)
			return
		} else if ok {
			if who == inBrowser {
				refuse(fail(http.StatusForbidden, onlyInBrowser))
				return
			}
			next(w, r)
			return
		}
		user, err := s.q.UserBySession(r.Context(), sessionHash(r))
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			refuse(fail(http.StatusUnauthorized, "log in first"))
		case err != nil:
			refuse(err)
		case user.MustChange && !free:
			refuse(fail(http.StatusForbidden, passwordNeeded))
		default:
			next(w, r.WithContext(context.WithValue(r.Context(), personKey{}, user)))
		}
	}
}

// setCookie sets the session cookie, only for HTTPS if the page uses it. The
// browser's Origin tells that, even when a proxy in between uses HTTP.
func setCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   strings.HasPrefix(r.Header.Get("Origin"), "https://"),
	})
}

// sessionHash is the hash of the request's session token. Without a cookie
// it is a hash that no session has.
func sessionHash(r *http.Request) []byte {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil
	}
	return hashToken(c.Value)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
