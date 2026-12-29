// Package api is what the web app talks to: JSON under /api and live events
// on /ws. Everything but the login needs a logged in user.
package api

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"

	"nexus"
	"nexus/internal/account"
	"nexus/internal/agent"
	"nexus/internal/browser"
	"nexus/internal/chatwoot"
	"nexus/internal/db"
	"nexus/internal/files"
	"nexus/internal/index"
	"nexus/internal/instagram"
	"nexus/internal/legal"
	"nexus/internal/phone"
	"nexus/internal/push"
	"nexus/internal/sentinel"
	"nexus/internal/update"
	"nexus/internal/wallet"
)

const maxBody = 1 << 20

type Server struct {
	pool     *pgxpool.Pool
	q        *db.Queries
	hub      *Hub
	files    files.Files       // as a person
	deno     sentinel.Executor // to test scripts
	logins   *rate.Limiter     // of everyone together, so that checking passwords doesn't take the whole machine
	tries    *tries            // the wrong logins of each address and of each user
	address  ClientAddress     // the headers that tell who calls
	index    *index.Index      // of what the files say; nil if it isn't set up
	browsers *browser.Manager  // the browsers; nil if there are none
	phones   *phone.Manager    // the phones
	canvas   *canvasRoom       // who has the canvas open
	meters   meters            // what the environments use
	motor    agent.Motor       // where the Claude Agent SDK runs; nil if there is none
	update   *update.Checker   // whether a newer Nexus was released; nil in tests
	mux      *http.ServeMux    // the routes, to run what a person approved
	push     *push.Pusher      // notifications on people's devices
	plans    plans             // how much of the people's plans is used
	// publicURL is where people outside open Nexus, for public links.
	publicURL PublicURL
	legal     legal.Pages     // the privacy policy and how to delete one's data, if they are served
	accounts  *account.Keeper // the tokens of the Google and Microsoft accounts
	oauth     oauthLogins     // their logins on their way
}

// New returns the handler of /api, /ws and /p, the public files. store may
// be nil. What else is set up comes after: the index of the files
// (*index.Index), the browsers (*browser.Manager), the motor of the Claude
// Agent SDK (agent.Motor), the headers in which a proxy tells who calls
// (ClientAddress), the address people outside open (PublicURL) and the legal
// pages (legal.Pages), which are served elsewhere.
func New(pool *pgxpool.Pool, hub *Hub, store files.Store, deno sentinel.Executor, more ...any) http.Handler {
	s := &Server{
		pool: pool, q: db.New(pool), hub: hub, files: files.Files{Store: store}, deno: deno,
		logins: rate.NewLimiter(rate.Every(time.Second/2), 30), tries: newTries(), canvas: newCanvasRoom(), push: push.New(pool), plans: plans{of: map[string]plan{}},
	}
	for _, part := range more {
		switch part := part.(type) {
		case *index.Index:
			s.index = part
		case *browser.Manager:
			s.browsers = part
		case *phone.Manager:
			s.phones = part
		case agent.Motor:
			s.motor = part
		case *update.Checker:
			s.update = part
		case ClientAddress:
			s.address = part
		case PublicURL:
			s.publicURL = part
		case legal.Pages:
			s.legal = part
		case *account.Keeper:
			s.accounts = part
		}
	}
	if s.accounts == nil {
		s.accounts = &account.Keeper{}
	}
	if s.phones == nil {
		s.phones = phone.New(pool)
	}
	mux := http.NewServeMux()
	s.mux = mux
	mux.HandleFunc("POST /api/login", handle(s.login))
	for status, verb := range map[string]string{"approved": "approve", "denied": "deny"} {
		mux.Handle("POST /api/approvals/{id}/"+verb, s.loggedIn(inBrowser, false, handle(s.decideApproval(status))))
	}
	// What a person whose password someone else chose may do before choosing one.
	free := map[string]bool{"POST /api/logout": true, "GET /api/me": true, "PUT /api/me/password": true}
	for _, r := range s.routes() {
		mux.Handle(r.pattern, s.loggedIn(r.who, free[r.pattern], handle(r.handler)))
	}
	// A public file, to anyone with its link.
	mux.HandleFunc("GET /p/{token}/{name}", s.publicFile)
	// Meta's webhooks for a Meta app: public, and signed with the app's secret.
	mux.Handle("GET /hooks/instagram/{slug}", instagram.Webhook{Pool: s.pool})
	mux.Handle("POST /hooks/instagram/{slug}", instagram.Webhook{Pool: s.pool})
	mux.Handle("POST /hooks/chatwoot/{slug}", chatwoot.Webhook{Pool: s.pool})
	// Where a Google or Microsoft login comes back: public, with a state only Nexus knows.
	mux.HandleFunc("GET "+callbackPath, s.accountCallback)
	mux.Handle("GET /ws", s.loggedIn(all, false, s.live))
	mux.Handle("GET /ws/browsers/{slug}", s.loggedIn(people, false, s.liveBrowser))
	mux.Handle("GET /ws/phones/{slug}", s.loggedIn(people, false, s.livePhone))
	mux.Handle("GET /ws/canvas", s.loggedIn(people, false, s.liveCanvas))
	mux.HandleFunc("/api/", handle(func(http.ResponseWriter, *http.Request) (any, error) {
		return nil, fail(http.StatusNotFound, "not found")
	}))

	// A body has up to maxBody, but a file that is sent as it is: media.
	limited := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(maxBody)
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/uploads/") {
			limit = files.MaxMedia + 1 // one more, to tell a file that is too big from one that fits
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		mux.ServeHTTP(w, r)
	})
	// Besides the SameSite cookie: refuses changes asked by other sites.
	protected := http.NewCrossOriginProtection().Handler(limited)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		protected.ServeHTTP(w, r)
	})
}

type route struct {
	pattern string
	handler handler
	who     level
}

// level is who may ask for a route.
type level int

const (
	all       level = iota // people, on the web or with an API token, and agents
	people                 // not agents
	inBrowser              // a person logged in on the web: no agent and no API token, which are nobody in particular
)

// routes are what a logged in person, and an agent, may do. Agents do all
// that people do: a new route needs only to be in API.md for
// them to know it.
func (s *Server) routes() []route {
	return []route{
		{"POST /api/logout", s.logout, people},
		{"GET /api/me", s.me, people},
		{"PUT /api/me/password", s.changePassword, inBrowser},
		{"GET /api/me/push", s.pushKey, inBrowser},
		{"PUT /api/me/push", s.savePushDevice, inBrowser},
		{"DELETE /api/me/push", s.forgetPushDevice, inBrowser},
		{"POST /api/me/push/test", s.testPushDevice, inBrowser},
		{"POST /api/me/two-step", s.startTwoStep, inBrowser},
		{"PUT /api/me/two-step", s.confirmTwoStep, inBrowser},
		{"POST /api/me/two-step/off", s.stopTwoStep, inBrowser},
		{"GET /api/users", s.listUsers, inBrowser},
		{"POST /api/users", s.createUser, inBrowser},
		{"PUT /api/users/{handle}", s.updateUser, inBrowser},
		{"POST /api/users/{handle}/password", s.resetPassword, inBrowser},
		{"DELETE /api/users/{handle}/two-step", s.resetTwoStep, inBrowser},
		{"DELETE /api/users/{handle}/sessions", s.logOutUser, inBrowser},
		{"GET /api/logins", s.listLogins, inBrowser},
		{"GET /api/docs", s.docs, all},

		{"GET /api/events", s.listEvents, all},
		{"POST /api/events", s.createEvent, all},
		{"POST /api/events/{id}/retry", s.retryEvent, all},
		{"POST /api/events/{id}/media", s.fetchEventMedia, all},
		{"POST /api/transcribe", s.transcribe, all},
		{"GET /api/event-types", s.listEventTypes, all},

		{"GET /api/agents", s.listAgents, all},
		{"POST /api/agents", s.createAgent, all},
		{"GET /api/agents/{slug}", s.getAgent, all},
		{"PUT /api/agents/{slug}", s.updateAgent, all},
		{"PUT /api/agents/{slug}/event-types", s.setEventTypes, all},
		{"DELETE /api/agents/{slug}", s.deleteAgent, all},
		{"GET /api/memories", s.memories, all},
		{"GET /api/agents/{slug}/memory", s.memory, all},
		{"PUT /api/agents/{slug}/cards", s.plugCards, all},
		{"POST /api/agents/{slug}/new-session", s.newSession, all},
		{"GET /api/agents/{slug}/turns", s.listTurns, all},
		{"POST /api/agents/{slug}/turn/stop", s.stopTurn, all},
		{"POST /api/agents/{slug}/turn/continue", s.continueTurn, all},
		{"GET /api/turns/{id}/messages", s.turnMessages, all},
		{"DELETE /api/agents/{slug}/wake", s.cancelWake, all},

		{"GET /api/profiles", s.listProfiles, all},
		{"PUT /api/profiles/{handle}", s.saveProfile, all},

		{"GET /api/tasks", s.listTasks, all},
		{"POST /api/tasks", s.createTask, all},
		{"GET /api/tasks/{id}", s.getTask, all},
		{"PUT /api/tasks/{id}", s.updateTask, all},
		{"DELETE /api/tasks/{id}", s.deleteTask, all},
		{"POST /api/tasks/{id}/notes", s.addTaskNote, all},

		{"GET /api/questions", s.listQuestions, all},
		{"POST /api/questions", s.createQuestion, all},
		{"GET /api/questions/{id}", s.getQuestion, all},
		{"POST /api/questions/{id}/messages", s.sayInQuestion, all},
		{"POST /api/questions/{id}/close", s.closeQuestion, all},

		{"GET /api/approvals", s.listApprovals, all},
		{"GET /api/approvals/{id}", s.getApproval, all},

		{"GET /api/provider-kinds", s.listProviderKinds, all},
		{"GET /api/providers", s.listProviders, all},
		{"POST /api/providers", s.createProvider, all},
		{"PUT /api/providers/{slug}", s.updateProvider, all},
		{"DELETE /api/providers/{slug}", s.deleteProvider, all},
		{"GET /api/providers/{slug}/models", s.listModels, all},
		{"POST /api/providers/{slug}/login", s.startSignIn, all},
		{"POST /api/providers/{slug}/login/code", s.pasteCode, all},
		{"GET /api/providers/{slug}/login", s.signInState, all},
		{"DELETE /api/providers/{slug}/login", s.signOut, all},

		{"GET /api/engine-kinds", s.listEngineKinds, all},
		{"GET /api/engines", s.listEngines, all},
		{"POST /api/engines", s.createEngine, all},
		{"PUT /api/engines/{slug}", s.updateEngine, all},
		{"DELETE /api/engines/{slug}", s.deleteEngine, all},

		{"GET /api/crons", s.listCrons, all},
		{"POST /api/crons", s.createCron, all},
		{"PUT /api/crons/{slug}", s.updateCron, all},
		{"DELETE /api/crons/{slug}", s.deleteCron, all},
		{"POST /api/crons/{slug}/run", s.runCron, all},

		{"GET /api/sentinels", s.listSentinels, all},
		{"POST /api/sentinels", s.createSentinel, all},
		{"POST /api/sentinels/test", s.testSentinel, all},
		{"PUT /api/sentinels/{slug}", s.updateSentinel, all},
		{"DELETE /api/sentinels/{slug}", s.deleteSentinel, all},
		{"DELETE /api/sentinels/{slug}/state", s.resetSentinel, all},

		{"GET /api/environments", s.listConnections, all},
		{"POST /api/environments", s.createConnection, all},
		{"PUT /api/environments/{slug}", s.updateConnection, all},
		{"DELETE /api/environments/{slug}", s.deleteConnection, all},
		{"POST /api/environments/{slug}/test", s.testConnection, all},
		{"GET /api/environments/{slug}/usage", s.environmentUsage, all},
		{"POST /api/environments/{slug}/engines/{kind}", s.installEngine, all},

		{"GET /api/usage", s.spent, all},

		{"GET /api/search", s.search, all},
		{"GET /api/files", s.listFiles, all},
		{"GET /api/public", s.listPublic, all},
		{"POST /api/public", s.makePublic, all},
		{"DELETE /api/public/{token}", s.stopSharing, all},
		{"GET /api/files/{path...}", s.readFile, all},
		{"PUT /api/files/{path...}", s.writeFile, all},
		{"DELETE /api/files/{path...}", s.deleteFile, all},
		{"POST /api/file-moves", s.moveFile, all},
		{"POST /api/file-copies", s.copyFile, all},
		{"DELETE /api/folders/{path...}", s.deleteFolder, all},
		{"PUT /api/uploads/{path...}", s.uploadFile, all},
		{"POST /api/uploads/{path...}", s.beginUpload, all},
		{"DELETE /api/uploads/{path...}", s.abandonUpload, all},

		{"GET /api/canvas", s.getCanvas, all},
		{"POST /api/canvas/items", s.createCanvasItem, all},
		{"PUT /api/canvas/items", s.updateCanvasItems, all},
		{"PUT /api/canvas/items/{id}", s.updateCanvasItem, all},
		{"DELETE /api/canvas/items/{id}", s.deleteCanvasItem, all},
		{"PUT /api/canvas/agents", s.setCanvasAgents, all},
		{"GET /api/phones", s.listPhones, all},
		{"POST /api/phones", s.createPhone, all},
		{"PUT /api/phones/{slug}", s.updatePhone, all},
		{"DELETE /api/phones/{slug}", s.deletePhone, all},
		{"POST /api/phones/{slug}/start", s.startPhone, all},
		{"POST /api/phones/{slug}/stop", s.stopPhone, all},
		{"POST /api/phones/{slug}/act", s.actPhone, all},
		{"POST /api/phones/{slug}/take", s.takePhone, all},
		{"POST /api/phones/{slug}/give", s.givePhone, all},
		{"GET /api/phones/{slug}/screenshot", s.phoneScreenshot, all},
		{"GET /api/browsers", s.listBrowsers, all},
		{"POST /api/browsers", s.createBrowser, all},
		{"PUT /api/browsers/{slug}", s.updateBrowser, all},
		{"DELETE /api/browsers/{slug}", s.deleteBrowser, all},
		{"DELETE /api/browsers/{slug}/data", s.forgetBrowser, all},
		{"POST /api/browsers/{slug}/start", s.startBrowser, all},
		{"POST /api/browsers/{slug}/stop", s.stopBrowser, all},
		{"POST /api/browsers/{slug}/act", s.actBrowser, all},
		{"POST /api/browsers/{slug}/go", s.goBrowser, all},
		{"GET /api/browsers/{slug}/screenshot", s.browserScreenshot, all},
		{"GET /api/browsers/{slug}/downloads/{n}", s.browserDownload, all},
		{"POST /api/browsers/{slug}/downloads/{n}", s.saveBrowserDownload, all},
		{"POST /api/browsers/{slug}/take", s.takeBrowser, all},
		{"POST /api/browsers/{slug}/give", s.giveBrowser, all},
		{"GET /api/browsers/{slug}/actions", s.browserActions, all},
		{"POST /api/browsers/{slug}/watchers", s.createWatcher, all},
		{"PUT /api/browsers/{slug}/watchers/{watcher}", s.updateWatcher, all},
		{"DELETE /api/browsers/{slug}/watchers/{watcher}", s.deleteWatcher, all},
		{"GET /api/browser-memory", s.browserMemory, all},
		{"GET /api/browser-requests", s.listBrowserRequests, all},
		{"POST /api/browser-requests/{id}/done", s.answerBrowserRequest(true), all},
		{"POST /api/browser-requests/{id}/decline", s.answerBrowserRequest(false), all},

		{"GET /api/skills", s.listSkills, all},
		{"POST /api/skills", s.createSkill, all},
		{"POST /api/skills/import", s.importSkill, all},
		{"DELETE /api/skills/{name}", s.deleteSkill, all},

		{"GET /api/tokens", s.listTokens, all},
		{"POST /api/tokens", s.createToken, all},
		{"DELETE /api/tokens/{id}", s.deleteToken, all},

		{"GET /api/webhooks", s.listWebhooks, all},
		{"POST /api/webhooks", s.createWebhook, all},
		{"PUT /api/webhooks/{slug}", s.updateWebhook, all},
		{"DELETE /api/webhooks/{slug}", s.deleteWebhook, all},
		{"POST /api/webhooks/{slug}/test", s.testWebhook, all},

		{"GET /api/integrations", s.listIntegrations, all},
		{"POST /api/integrations", s.createIntegration, all},
		{"PUT /api/integrations/{slug}", s.updateIntegration, all},
		{"DELETE /api/integrations/{slug}", s.deleteIntegration, all},
		{"GET /api/integrations/{slug}/instances", s.listInstances, all},
		{"GET /api/whatsapps", s.listWhatsapps, all},
		{"POST /api/whatsapps", s.createWhatsapp, all},
		{"PUT /api/whatsapps/{slug}", s.updateWhatsapp, all},
		{"DELETE /api/whatsapps/{slug}", s.deleteWhatsapp, all},
		{"GET /api/whatsapps/{slug}/status", s.whatsappStatus, all},
		{"GET /api/whatsapps/{slug}/groups", s.whatsappGroups, all},
		{"POST /api/whatsapps/{slug}/call", s.whatsappCall, all},
		{"GET /api/instagrams", s.listInstagrams, all},
		{"POST /api/instagrams", s.createInstagram, all},
		{"PUT /api/instagrams/{slug}", s.updateInstagram, all},
		{"DELETE /api/instagrams/{slug}", s.deleteInstagram, all},
		{"POST /api/instagrams/{slug}/subscribe", s.subscribeInstagram, all},
		{"GET /api/integrations/{slug}/inboxes", s.chatwootInboxes, all},
		{"GET /api/chatwoots", s.listChatwoots, all},
		{"POST /api/chatwoots", s.createChatwoot, all},
		{"PUT /api/chatwoots/{slug}", s.updateChatwoot, all},
		{"DELETE /api/chatwoots/{slug}", s.deleteChatwoot, all},
		{"POST /api/chatwoots/{slug}/call", s.callChatwoot, all},
		{"GET /api/accounts", s.listAccounts, all},
		{"POST /api/accounts/connect", s.connectAccount, all},
		{"PUT /api/accounts/{slug}", s.updateAccount, all},
		{"DELETE /api/accounts/{slug}", s.deleteAccount, all},
		{"POST /api/accounts/{slug}/call", s.callAccount, all},
		{"GET /api/map/places", s.listPlaces, all},
		{"PUT /api/map/places", s.savePlaces, all},
		{"DELETE /api/map/places", s.forgetPlaces, all},

		{"GET /api/settings", s.listSettings, all},
		{"GET /api/version", s.version, all},
		{"PUT /api/settings", s.saveSettings, all},
		{"GET /api/wallets", s.listWallets, all},
		{"POST /api/wallets", s.createWallet, all},
		{"PUT /api/wallets/{slug}", s.updateWallet, all},
		{"DELETE /api/wallets/{slug}", s.deleteWallet, all},
		{"PUT /api/wallets/{slug}/secrets/{key}", s.saveSecret, all},
		{"DELETE /api/wallets/{slug}/secrets/{key}", s.deleteSecret, all},
	}
}

//go:embed API.md
var apiDocs string

// docs describes the routes, for agents above all.
func (s *Server) docs(w http.ResponseWriter, _ *http.Request) (any, error) {
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, apiDocs)
	return nil, errWritten
}

// handler returns what to answer as JSON; nil is an empty answer.
type handler func(w http.ResponseWriter, r *http.Request) (any, error)

// failure is an error the user can see.
type failure struct {
	status  int
	message string
}

func (f failure) Error() string { return f.message }

func fail(status int, message string) error { return failure{status, message} }

// errWritten says that a handler wrote its answer itself.
var errWritten = errors.New("written")

func handle(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := h(w, r)
		if errors.Is(err, errWritten) {
			return
		}
		status := http.StatusOK
		if err != nil {
			f := explain(err)
			if f.status == http.StatusInternalServerError && r.Context().Err() == nil {
				log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
			}
			status, out = f.status, map[string]string{"error": f.message}
		} else if out == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(out)
	}
}

// explain turns an error into what the user sees. The database checks most
// of the input, so its errors are explained here.
func explain(err error) failure {
	var f failure
	var pg *pgconn.PgError
	var mistake files.Mistake
	var browsing browser.Mistake
	var phoning phone.Mistake
	var keeping wallet.Mistake
	switch {
	case errors.As(err, &keeping):
		return failure{http.StatusBadRequest, keeping.Error()}
	case errors.As(err, &browsing):
		return failure{http.StatusConflict, browsing.Error()}
	case errors.As(err, &phoning):
		return failure{http.StatusConflict, phoning.Error()}
	case errors.As(err, &f):
		return f
	case errors.Is(err, files.ErrNoUpload):
		return failure{http.StatusNotFound, files.ErrNoUpload.Error()}
	case errors.Is(err, files.ErrNotFound):
		return failure{http.StatusNotFound, "not found"}
	case errors.As(err, &mistake):
		return failure{http.StatusBadRequest, mistake.Error()}
	case errors.Is(err, pgx.ErrNoRows):
		return failure{http.StatusNotFound, "not found"}
	case errors.As(err, &pg):
		switch pg.Code {
		case "23505": // unique_violation
			return failure{http.StatusConflict, "already exists"}
		case "23001": // restrict_violation
			return failure{http.StatusConflict, "it is still in use (" + pg.ConstraintName + ")"}
		case "23503": // foreign_key_violation
			return failure{http.StatusBadRequest, "refers to something that doesn't exist (" + pg.ConstraintName + ")"}
		case "23514": // check_violation
			return failure{http.StatusBadRequest, "invalid value (" + pg.ConstraintName + ")"}
		case "22021": // character_not_in_repertoire, like NUL
			return failure{http.StatusBadRequest, "invalid text"}
		}
	}
	return failure{http.StatusInternalServerError, "internal error"}
}

func read(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fail(http.StatusBadRequest, "invalid JSON: "+err.Error())
	}
	return nil
}

// found turns "changed no rows" into a 404.
func found(rows int64, err error) error {
	if err == nil && rows == 0 {
		return pgx.ErrNoRows
	}
	return err
}

func (s *Server) inTx(ctx context.Context, f func(q *db.Queries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return f(db.New(tx)) })
}

// isTrue and isFalse are of what a request may leave out: it is neither then.
func isTrue(b *bool) bool  { return b != nil && *b }
func isFalse(b *bool) bool { return b != nil && !*b }

// orEmpty is a text that may be null, with "" for null.
func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// version is this build's version, and whether a newer one was released.
func (s *Server) version(_ http.ResponseWriter, _ *http.Request) (any, error) {
	if s.update == nil {
		return update.State{Version: nexus.Version()}, nil
	}
	return s.update.State(), nil
}
