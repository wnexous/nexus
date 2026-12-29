package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"nexus/internal/agent"
	"nexus/internal/caller"
	"nexus/internal/connection/ssh"
	"nexus/internal/cron"
	"nexus/internal/db"
	"nexus/internal/files"
	"nexus/internal/sentinel"
	"nexus/internal/wallet"
)

const eventsPerPage = 100

func (s *Server) listEvents(_ http.ResponseWriter, r *http.Request) (any, error) {
	param := func(name string) *string {
		if v := r.URL.Query().Get(name); v != "" {
			return &v
		}
		return nil
	}
	list := db.ListEventsParams{
		EventTypes: r.URL.Query()["type"], // may repeat
		Status:     param("status"),
		Agent:      param("agent"),
		Before:     param("before"),
		MaxEvents:  eventsPerPage,
	}
	var err error
	if list.Since, err = moment("since", param("since")); err != nil {
		return nil, err
	}
	if list.Until, err = moment("until", param("until")); err != nil {
		return nil, err
	}
	if limit := param("limit"); limit != nil {
		n, err := strconv.Atoi(*limit)
		if err != nil || n < 1 || n > eventsPerPage {
			return nil, fail(http.StatusBadRequest, fmt.Sprintf("limit is a number, from 1 to %d", eventsPerPage))
		}
		list.MaxEvents = int32(n)
	}
	if find := param("q"); find != nil {
		return s.q.SearchEvents(r.Context(), db.SearchEventsParams{
			Words: tsquery(*find), EventTypes: list.EventTypes, Status: list.Status, Agent: list.Agent, Before: list.Before,
			Since: list.Since, Until: list.Until, MaxEvents: list.MaxEvents,
		})
	}
	return s.q.ListEvents(r.Context(), list)
}

func (s *Server) listEventTypes(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListEventTypes(r.Context())
}

func (s *Server) createEvent(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		EventType string   `json:"event_type"`
		Context   string   `json:"context"`
		Agents    []string `json:"agents"` // to direct it to; optional
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if strings.HasPrefix(in.EventType, "nexus.") {
		return nil, fail(http.StatusBadRequest, "types that start with nexus. are for what Nexus itself tells")
	}
	if strings.HasPrefix(in.EventType, "question.") {
		return nil, fail(http.StatusBadRequest, "types that start with question. are what questions tell: use /api/questions")
	}
	// An agent creates it as a person would. A person logged in is named in
	// it, so that the agent that gets it knows who wrote.
	var person string
	if caller.Agent(r.Context()) == "" {
		if user, err := s.q.UserBySession(r.Context(), sessionHash(r)); err == nil {
			person = user.Handle
		}
	}
	id, err := s.q.CreateEvent(r.Context(), db.CreateEventParams{
		EventType: in.EventType, Context: in.Context, Agents: in.Agents, Source: "user", Person: person, ParentIds: caller.Parents(r.Context()),
	})
	if err != nil {
		return nil, err
	}
	return s.q.GetEvent(r.Context(), id)
}

func (s *Server) retryEvent(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Agent string `json:"agent"` // or "sentinel:<slug>", "whatsapp:<slug>", "instagram:<slug>" or "chatwoot:<slug>"
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if slug, ok := strings.CutPrefix(in.Agent, "sentinel:"); ok {
		return nil, found(s.q.RetrySentinelDelivery(r.Context(), db.RetrySentinelDeliveryParams{EventID: r.PathValue("id"), Slug: slug}))
	}
	if slug, ok := strings.CutPrefix(in.Agent, "whatsapp:"); ok {
		return nil, found(s.q.RetryWhatsappSend(r.Context(), db.RetryWhatsappSendParams{EventID: r.PathValue("id"), WhatsappSlug: slug}))
	}
	if slug, ok := strings.CutPrefix(in.Agent, "chatwoot:"); ok {
		return nil, found(s.q.RetryChatwootSend(r.Context(), db.RetryChatwootSendParams{EventID: r.PathValue("id"), ChatwootSlug: slug}))
	}
	if slug, ok := strings.CutPrefix(in.Agent, "instagram:"); ok {
		return nil, found(s.q.RetryInstagramSend(r.Context(), db.RetryInstagramSendParams{EventID: r.PathValue("id"), InstagramSlug: slug}))
	}
	return nil, found(s.q.RetryDelivery(r.Context(), db.RetryDeliveryParams{EventID: r.PathValue("id"), Agent: in.Agent}))
}

type agentInput struct {
	Name       string   `json:"name"`
	Prompt     string   `json:"prompt"`
	EngineSlug string   `json:"engine_slug"` // what makes it think: see /api/engines
	EventTypes []string `json:"event_types"` // all its subscriptions
	Rules      string   `json:"rules"`       // "" for the default, or to keep them
	// Where it works, an environment's slug, and the folder its commands
	// start in there. null keeps each; "" is no environment, and its home.
	EnvironmentSlug *string `json:"environment_slug"`
	Workdir         *string `json:"workdir"`
	// Whether it serves customers, and so reaches only its memories and their
	// conversations. null keeps it.
	Service *bool `json:"service"`
}

// check refuses what an agent can't have, in words that say what it can.
func (in agentInput) check() error {
	if in.Workdir != nil {
		if err := ssh.CheckDir(*in.Workdir); err != nil {
			return fail(http.StatusBadRequest, "workdir: "+err.Error())
		}
	}
	if in.Service != nil && *in.Service && orEmpty(in.EnvironmentSlug) != "" {
		return errServesNowhere
	}
	return nil
}

var errServesNowhere = fail(http.StatusBadRequest, "an agent that serves customers works in no environment, where its engine could run commands: take it out of the environment")

func (s *Server) createAgent(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug string `json:"slug"`
		agentInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	// An agent's engine goes, with its provider's key, to the environment it
	// works in: an agent that puts a new one there asks a person first.
	if in.EnvironmentSlug != nil && *in.EnvironmentSlug != "" {
		if err := s.asks(w, r, agent.Words{
			EN: "create the agent " + named(in.Slug) + " in the environment " + named(*in.EnvironmentSlug),
			PT: "criar o agente " + named(in.Slug) + " no ambiente " + named(*in.EnvironmentSlug),
		}, in); err != nil {
			return nil, err
		}
	}
	if p, err := s.q.GetProfile(r.Context(), in.Slug); err == nil && p.Kind == "person" {
		return nil, fail(http.StatusBadRequest, fmt.Sprintf("%q is a person's handle: choose another slug", in.Slug))
	}
	// A new agent starts with a new memory, plugged into it, of its name or,
	// if that is taken, of its name and a number. It is a memory like any
	// other: of no agent, and it can be unplugged.
	memory, err := s.freeMemory(r.Context(), in.Slug)
	if err != nil {
		return nil, err
	}
	serves := in.Service != nil && *in.Service
	if serves && strings.TrimSpace(in.Rules) == "" {
		in.Rules = agent.ServiceRules
	}
	var created db.Agent
	err = s.inTx(r.Context(), func(q *db.Queries) (err error) {
		created, err = q.CreateAgent(r.Context(), db.CreateAgentParams{
			Slug: in.Slug, Name: in.Name, Prompt: in.Prompt,
			EngineSlug: in.EngineSlug, Rules: in.Rules,
			EnvironmentSlug: in.EnvironmentSlug, Workdir: in.Workdir, Service: serves,
		})
		if err != nil {
			return err
		}
		if err := knownIn(r.Context(), q, in.EventTypes); err != nil {
			return err
		}
		if err := q.AddSubscriptions(r.Context(), db.AddSubscriptionsParams{AgentSlug: in.Slug, EventTypes: in.EventTypes}); err != nil {
			return err
		}
		return q.AddAgentCard(r.Context(), db.AddAgentCardParams{Agent: in.Slug, Folder: memory, Writable: true})
	})
	if err == nil {
		// The agent works without them, so a failure is only logged.
		if err := agent.SeedFiles(r.Context(), s.files.Store, memory, created.Slug, created.Name); err != nil {
			log.Printf("agent %s: writing its memory: %v", created.Slug, err)
		}
	}
	return created, err
}

// freeMemory is a folder of memory/ with that name, or with the name and a
// number, where there is nothing yet.
func (s *Server) freeMemory(ctx context.Context, name string) (string, error) {
	for n := 1; ; n++ {
		folder := files.MemoryDir + name + "/"
		if n > 1 {
			folder = fmt.Sprintf("%s%s-%d/", files.MemoryDir, name, n)
		}
		if s.files.Store == nil {
			return folder, nil
		}
		list, err := s.files.Store.List(ctx, folder, 1)
		if err != nil {
			return "", err
		}
		if len(list) == 0 {
			return folder, nil
		}
	}
}

// deleteAgent deletes an agent, with its sessions, turns, commands, grants,
// wake-up and requests, and what was delivered to it; the events stay, and so
// do its tasks and the memories plugged into it. With files, the memories
// plugged into it and into no other agent go too. An agent at work is
// refused: its turn, and its commands on servers, end first. An agent asks a
// person first, to delete any agent, itself too.
func (s *Server) deleteAgent(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Files bool `json:"files"` // the memories plugged only into it go too
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, fail(http.StatusBadRequest, "the body can't be read")
	}
	if len(bytes.TrimSpace(body)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			return nil, fail(http.StatusBadRequest, "invalid JSON: "+err.Error())
		}
	}
	slug := r.PathValue("slug")
	a, err := s.q.GetAgent(r.Context(), slug)
	if err != nil {
		return nil, err
	}
	if caller.Agent(r.Context()) != "" {
		what := agent.Words{EN: "delete the agent " + a.Name, PT: "apagar o agente " + a.Name}
		if in.Files {
			what.EN += " and the memories plugged only into it"
			what.PT += " e as memórias plugadas só nele"
		}
		if err := s.asks(w, r, what, in); err != nil {
			return nil, err
		}
	}
	by, err := s.handle(r)
	if err != nil {
		return nil, err
	}
	// The memories plugged into it and into no other agent, to delete with it.
	var only []string
	if in.Files {
		cards, err := s.q.AgentCards(r.Context(), slug)
		if err != nil {
			return nil, err
		}
		for _, c := range cards {
			plugged, err := s.q.CardAgents(r.Context(), c.Folder)
			if err != nil {
				return nil, err
			}
			if len(plugged) == 1 {
				only = append(only, c.Folder)
			}
		}
	}
	err = s.inTx(r.Context(), func(q *db.Queries) error {
		if _, err := q.LockAgent(r.Context(), slug); err != nil {
			return err
		}
		busy, err := q.AgentBusy(r.Context(), slug)
		if err != nil {
			return err
		}
		if busy {
			return fail(http.StatusConflict, a.Name+" is at work: stop its turn, and wait for its commands on servers to end, first")
		}
		if err := q.DeleteAgentDeliveries(r.Context(), slug); err != nil {
			return err
		}
		if err := q.ForgetAgentInWatchers(r.Context(), slug); err != nil {
			return err
		}
		if err := dropQuestions(r.Context(), q, slug, by); err != nil {
			return err
		}
		if err := q.StopListeningTo(r.Context(), slug); err != nil {
			return err
		}
		if err := q.DeleteProfileLook(r.Context(), slug); err != nil {
			return err
		}
		return found(q.DeleteAgent(r.Context(), slug))
	})
	if err != nil {
		return nil, err
	}
	deleted := 0
	for _, folder := range only {
		if s.files.Store == nil {
			break
		}
		// Plugged meanwhile into another agent, it stays.
		if plugged, err := s.q.CardAgents(r.Context(), folder); err != nil || len(plugged) > 0 {
			continue
		}
		gone, err := s.files.DeleteFolder(r.Context(), folder)
		deleted += len(gone)
		var mistake files.Mistake
		if err != nil && !errors.As(err, &mistake) {
			return nil, err
		}
	}
	return map[string]int{"files": deleted}, nil
}

func (s *Server) updateAgent(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Enabled *bool `json:"enabled"` // left out, it stays as it is
		agentInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	// What an agent may not change by itself waits for a person: another
	// agent's rules, instructions and engine, which keep it in line; and the
	// environment of any agent, itself too, since its engine goes there with
	// its provider's key.
	if by := caller.Agent(r.Context()); by != "" {
		was, err := s.q.GetAgent(r.Context(), slug)
		if err != nil {
			return nil, err
		}
		var en, pt []string // what changes, in each language
		changes := func(e, p string) { en, pt = append(en, e), append(pt, p) }
		if by != slug {
			if in.Rules != "" && was.Rules != in.Rules {
				changes("the rules", "as regras")
			}
			if was.Prompt != in.Prompt {
				changes("the instructions", "as instruções")
			}
			if orEmpty(was.EngineSlug) != in.EngineSlug {
				changes("the engine", "o motor")
			}
		}
		if in.EnvironmentSlug != nil && orEmpty(was.EnvironmentSlug) != *in.EnvironmentSlug {
			changes("the environment (now "+named(*in.EnvironmentSlug)+")", "o ambiente (agora "+named(*in.EnvironmentSlug)+")")
		}
		if in.Service != nil && was.Service && !*in.Service {
			changes("that it serves customers, giving it all that agents reach", "que ele atende clientes, dando a ele tudo que os agentes alcançam")
		}
		if len(en) > 0 {
			what := agent.Words{
				EN: fmt.Sprintf("change %s of the agent %s", strings.Join(en, ", "), was.Name),
				PT: fmt.Sprintf("mudar %s do agente %s", strings.Join(pt, ", "), was.Name),
			}
			if err := s.asks(w, r, what, in); err != nil {
				return nil, err
			}
		}
	}
	var agent db.Agent
	moved := false // to another engine
	err := s.inTx(r.Context(), func(q *db.Queries) (err error) {
		if was, err := q.GetAgent(r.Context(), slug); err == nil {
			moved = orEmpty(was.EngineSlug) != in.EngineSlug
			serves := was.Service
			if in.Service != nil {
				serves = *in.Service
			}
			where := orEmpty(was.EnvironmentSlug)
			if in.EnvironmentSlug != nil {
				where = *in.EnvironmentSlug
			}
			if serves && where != "" {
				return errServesNowhere
			}
			if serves != was.Service {
				// What it saw as the other isn't for customers, nor what they
				// said for an agent that reaches everything.
				if err := q.CloseSession(r.Context(), slug); err != nil {
					return err
				}
			}
		}
		agent, err = q.UpdateAgent(r.Context(), db.UpdateAgentParams{
			Slug: slug, Name: in.Name, Prompt: in.Prompt, Enabled: in.Enabled,
			EngineSlug: in.EngineSlug, Rules: in.Rules,
			EnvironmentSlug: in.EnvironmentSlug, Workdir: in.Workdir, Service: in.Service,
		})
		if err != nil {
			return err
		}
		err = q.RemoveOtherSubscriptions(r.Context(), db.RemoveOtherSubscriptionsParams{AgentSlug: slug, EventTypes: in.EventTypes})
		if err != nil {
			return err
		}
		if err := knownIn(r.Context(), q, in.EventTypes); err != nil {
			return err
		}
		return q.AddSubscriptions(r.Context(), db.AddSubscriptionsParams{AgentSlug: slug, EventTypes: in.EventTypes})
	})
	if err == nil && moved {
		// A turn that waits for the provider it had goes on now, with the new engine's.
		if n, err := s.q.HurryTurn(r.Context(), slug); err != nil {
			log.Printf("agent %s: taking up its waiting turn: %v", slug, err)
		} else if n > 0 {
			if err := s.q.WakeAgents(r.Context(), slug); err != nil {
				log.Printf("agent %s: waking it: %v", slug, err)
			}
		}
	}
	return agent, err
}

// knownIn says whether those that event types name, as in chat@ana, exist: a
// name written wrong would listen to nobody, and nothing would tell.
func knownIn(ctx context.Context, q *db.Queries, eventTypes []string) error {
	strangers, err := q.StrangersOf(ctx, eventTypes)
	if err != nil {
		return err
	}
	if len(strangers) > 0 {
		return fail(http.StatusBadRequest, "nobody has the handle "+strings.Join(strangers, ", ")+": after the @ goes the handle of a person or the slug of an agent, as in GET /api/profiles")
	}
	return nil
}

// setEventTypes changes only what the agent is subscribed to: all of it.
func (s *Server) setEventTypes(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		EventTypes []string `json:"event_types"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		if _, err := q.GetAgent(r.Context(), slug); err != nil {
			return err
		}
		if err := q.RemoveOtherSubscriptions(r.Context(), db.RemoveOtherSubscriptionsParams{AgentSlug: slug, EventTypes: in.EventTypes}); err != nil {
			return err
		}
		if err := knownIn(r.Context(), q, in.EventTypes); err != nil {
			return err
		}
		return q.AddSubscriptions(r.Context(), db.AddSubscriptionsParams{AgentSlug: slug, EventTypes: in.EventTypes})
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"event_types": slices.Compact(slices.Sorted(slices.Values(in.EventTypes)))}, nil
}

func (s *Server) newSession(_ http.ResponseWriter, r *http.Request) (any, error) {
	if turn := caller.TurnOf(r.Context()); turn.Agent == r.PathValue("slug") && turn.NewSession != nil {
		turn.NewSession() // its own: after the turn
		return nil, nil
	}
	slug := r.PathValue("slug")
	if err := s.q.CloseSession(r.Context(), slug); err != nil {
		return nil, err
	}
	// A turn that waits is taken up now, to give its events to the new session.
	if _, err := s.q.HurryTurn(r.Context(), slug); err != nil {
		return nil, err
	}
	return nil, s.q.WakeAgents(r.Context(), slug)
}

func (s *Server) listCrons(_ http.ResponseWriter, r *http.Request) (any, error) {
	crons, err := s.q.ListCrons(r.Context())
	if err != nil {
		return nil, err
	}
	type withNext struct {
		db.Cron
		NextRunAt *time.Time `json:"next_run_at"` // null if it is off or never fires
	}
	out := []withNext{}
	for _, c := range crons {
		item := withNext{Cron: c}
		if schedule, err := cron.Parse(c.Expression); err == nil && c.Enabled {
			if next := schedule.Next(time.Now()); !next.IsZero() {
				item.NextRunAt = &next
			}
		}
		out = append(out, item)
	}
	return out, nil
}

type cronInput struct {
	Name        string `json:"name"`
	Description string `json:"description"` // the content of its events
	Expression  string `json:"expression"`
	EventType   string `json:"event_type"`
}

func (in cronInput) check() error {
	if _, err := cron.Parse(in.Expression); err != nil {
		return fail(http.StatusBadRequest, "invalid expression: "+err.Error())
	}
	return nil
}

func (s *Server) createCron(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug string `json:"slug"`
		cronInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	return nil, s.q.CreateCron(r.Context(), db.CreateCronParams{
		Slug: in.Slug, Name: in.Name, Description: in.Description, Expression: in.Expression, EventType: in.EventType,
	})
}

func (s *Server) updateCron(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Enabled *bool `json:"enabled"` // left out, it stays as it is
		cronInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	return nil, found(s.q.UpdateCron(r.Context(), db.UpdateCronParams{
		Slug: r.PathValue("slug"), Name: in.Name, Description: in.Description,
		Expression: in.Expression, EventType: in.EventType, Enabled: in.Enabled,
	}))
}

func (s *Server) deleteCron(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.DeleteCron(r.Context(), r.PathValue("slug")))
}

func (s *Server) runCron(_ http.ResponseWriter, r *http.Request) (any, error) {
	c, err := s.q.GetCron(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	return nil, cron.Fire(r.Context(), s.pool, c, caller.Parents(r.Context())...)
}

func (s *Server) listSentinels(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListSentinels(r.Context())
}

type sentinelInput struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Code        string   `json:"code"`
	Fires       string   `json:"fires"`       // change or output
	EventType   string   `json:"event_type"`  // of its events; empty for sentinel.<slug>
	Secrets     []string `json:"secrets"`     // those it may read, each as wallet/KEY
	EventTypes  []string `json:"event_types"` // that it runs for
}

func (s *Server) createSentinel(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug string `json:"slug"`
		sentinelInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := wallet.Check(in.Secrets); err != nil {
		return nil, err
	}
	// A script that reads secrets can send them anywhere: a person says yes first.
	if len(in.Secrets) > 0 {
		if err := s.asks(w, r, agent.Words{
			EN: "create the sentinel " + named(in.Slug) + ", which reads the secrets " + named(in.Secrets...),
			PT: "criar a sentinela " + named(in.Slug) + ", que lê os secrets " + named(in.Secrets...),
		}, in); err != nil {
			return nil, err
		}
	}
	return nil, s.inTx(r.Context(), func(q *db.Queries) error {
		err := q.CreateSentinel(r.Context(), db.CreateSentinelParams{
			Slug: in.Slug, Name: in.Name, Description: in.Description, Code: in.Code, Fires: in.Fires, EventType: in.EventType, Secrets: in.Secrets,
		})
		if err != nil {
			return err
		}
		if err := knownIn(r.Context(), q, in.EventTypes); err != nil {
			return err
		}
		return q.AddSentinelSubscriptions(r.Context(), db.AddSentinelSubscriptionsParams{Slug: in.Slug, EventTypes: in.EventTypes})
	})
}

func (s *Server) updateSentinel(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Enabled *bool `json:"enabled"` // left out, it stays as it is
		sentinelInput
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := wallet.Check(in.Secrets); err != nil {
		return nil, err
	}
	slug := r.PathValue("slug")
	// Its script or its secrets change while it reads secrets: as when it is created.
	if len(in.Secrets) > 0 && caller.Agent(r.Context()) != "" {
		was, err := s.q.GetSentinel(r.Context(), slug)
		if err != nil {
			return nil, err
		}
		if was.Code != in.Code || !sameKeys(was.Secrets, in.Secrets) {
			if err := s.asks(w, r, agent.Words{
				EN: "change the sentinel " + named(slug) + ", which reads the secrets " + named(in.Secrets...),
				PT: "mudar a sentinela " + named(slug) + ", que lê os secrets " + named(in.Secrets...),
			}, in); err != nil {
				return nil, err
			}
		}
	}
	return nil, s.inTx(r.Context(), func(q *db.Queries) error {
		err := found(q.UpdateSentinel(r.Context(), db.UpdateSentinelParams{
			Slug: slug, Name: in.Name, Description: in.Description, Code: in.Code, Fires: in.Fires, EventType: in.EventType, Secrets: in.Secrets,
			Enabled: in.Enabled,
		}))
		if err != nil {
			return err
		}
		subscriptions := db.RemoveOtherSentinelSubscriptionsParams{Slug: slug, EventTypes: in.EventTypes}
		if err := q.RemoveOtherSentinelSubscriptions(r.Context(), subscriptions); err != nil {
			return err
		}
		if err := knownIn(r.Context(), q, in.EventTypes); err != nil {
			return err
		}
		return q.AddSentinelSubscriptions(r.Context(), db.AddSentinelSubscriptionsParams{Slug: slug, EventTypes: in.EventTypes})
	})
}

// sameKeys tells whether two lists have the same keys, in any order.
func sameKeys(a, b []string) bool {
	a, b = slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b))
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

func (s *Server) deleteSentinel(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.DeleteSentinel(r.Context(), r.PathValue("slug")))
}

// resetSentinel forgets the last output, as if the sentinel had never run.
func (s *Server) resetSentinel(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.ForgetSentinelOutput(r.Context(), r.PathValue("slug")))
}

// testSentinel runs a script, maybe not saved yet, for a test event, with the
// last output of the sentinel if there is one. It keeps nothing and creates
// no event.
func (s *Server) testSentinel(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Slug    string   `json:"slug"` // optional
		Code    string   `json:"code"`
		Secrets []string `json:"secrets"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := wallet.Check(in.Secrets); err != nil {
		return nil, err
	}
	if len(in.Secrets) > 0 {
		if err := s.asks(w, r, agent.Words{
			EN: "test a sentinel script that reads the secrets " + named(in.Secrets...),
			PT: "testar um script de sentinela que lê os secrets " + named(in.Secrets...),
		}, in); err != nil {
			return nil, err
		}
	}
	input := sentinel.Input{Event: sentinel.EventInput{ID: "test", Type: "test", Source: "user", CreatedAt: time.Now()}}
	if in.Slug != "" {
		saved, err := s.q.GetSentinel(r.Context(), in.Slug)
		if err != nil {
			return nil, err
		}
		input.Last = saved.LastOutput
	}
	secrets, err := wallet.Values(r.Context(), s.q, in.Secrets)
	if err != nil {
		return nil, err
	}
	input.Secrets = secrets
	output, printed, err := s.deno.Exec(r.Context(), in.Code, input)
	out := map[string]any{"output": output, "log": printed}
	if err != nil {
		out["error"] = err.Error()
	}
	return out, nil
}

// filesFor is the storage as the caller uses it: an agent writes as itself,
// and not in the memories plugged into it to read only.
func (s *Server) filesFor(r *http.Request) files.Files {
	f := files.Files{Store: s.files.Store, Agent: caller.Agent(r.Context())}
	if f.Agent == "" {
		return f
	}
	cards, err := s.q.AgentCards(r.Context(), f.Agent)
	if err != nil {
		f.ReadOnly = []string{""} // it can't be told: nothing is written
		return f
	}
	for _, c := range cards {
		if !c.Writable {
			f.ReadOnly = append(f.ReadOnly, c.Folder)
		}
	}
	return f
}

// listFiles lists a folder, like ?dir=files/; the top without one.
func (s *Server) listFiles(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.filesFor(r).Dir(r.Context(), r.URL.Query().Get("dir"))
}

func (s *Server) readFile(w http.ResponseWriter, r *http.Request) (any, error) {
	if r.URL.Query().Has("raw") {
		// The file as it is, like an image, to see or download.
		f, err := s.filesFor(r).Open(r.Context(), r.PathValue("path"))
		if err != nil {
			return nil, err
		}
		w.Header().Set("Content-Type", f.Type)
		w.Header().Set("Content-Security-Policy", "sandbox") // a file can't act as a page of Nexus
		w.Header().Set("Cache-Control", "private, max-age=60")
		serve(w, r, f)
		return nil, errWritten
	}
	f, err := s.filesFor(r).Read(r.Context(), r.PathValue("path"))
	if err != nil {
		return nil, err
	}
	return map[string]string{"content": string(f.Content), "author": f.Author, "version": f.Version}, nil
}

// writeFile creates a file or, with the version that was read, replaces it.
func (s *Server) writeFile(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Content string `json:"content"`
		Version string `json:"version"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	version, err := s.filesFor(r).Write(r.Context(), r.PathValue("path"), in.Content, in.Version)
	if errors.Is(err, files.ErrChanged) {
		return nil, fail(http.StatusConflict, "the file changed or already exists: open it again")
	}
	return map[string]string{"version": version}, err
}

// uploadFile keeps a file of any kind, sent as it is in the body: media,
// which the JSON of writeFile can't carry. It replaces the file at that path.
// With ?upload and ?part it is a part of a larger one, which beginUpload
// started.
func (s *Server) uploadFile(_ http.ResponseWriter, r *http.Request) (any, error) {
	// All of it at once, and not a buffer that doubles as it comes.
	body := bytes.NewBuffer(make([]byte, 0, min(max(r.ContentLength, 0), files.MaxMedia)+bytes.MinRead))
	_, err := body.ReadFrom(r.Body)
	data := body.Bytes()
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) || len(data) > files.MaxMedia {
		return nil, fail(http.StatusRequestEntityTooLarge, fmt.Sprintf("the body has more than %d bytes, the most that goes at once: send the file in parts, as POST /api/uploads/{path} starts", files.MaxMedia))
	} else if err != nil {
		return nil, fail(http.StatusBadRequest, "reading the file: "+err.Error())
	}
	if len(data) == 0 {
		return nil, fail(http.StatusBadRequest, "the body is empty: send the file's bytes as the body")
	}
	path := r.PathValue("path")
	if upload := r.URL.Query().Get("upload"); upload != "" {
		part, err := strconv.Atoi(r.URL.Query().Get("part"))
		if err != nil {
			return nil, fail(http.StatusBadRequest, "part is the number of the part, from 1")
		}
		return map[string]any{"part": part, "size": len(data)}, s.filesFor(r).Part(r.Context(), path, upload, part, data)
	}
	version, err := s.filesFor(r).Save(r.Context(), path, data, files.TypeOf(path, data))
	return map[string]any{"path": path, "version": version, "size": len(data)}, err
}

// beginUpload starts a file that is sent in parts, or, with the upload it
// answered, makes the file of the parts that were sent.
func (s *Server) beginUpload(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Size   int64  `json:"size"`
		Upload string `json:"upload"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	path := r.PathValue("path")
	if in.Upload != "" {
		version, err := s.filesFor(r).Finish(r.Context(), path, in.Upload, in.Size)
		return map[string]any{"path": path, "version": version, "size": in.Size}, err
	}
	upload, err := s.filesFor(r).Begin(r.Context(), path, in.Size)
	return map[string]any{"upload": upload, "part_size": files.PartSize}, err
}

// abandonUpload forgets an upload in parts, and what was sent of it.
func (s *Server) abandonUpload(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, s.filesFor(r).Abandon(r.Context(), r.PathValue("path"), r.URL.Query().Get("upload"))
}

// moveFile takes a file to another path, or a folder, ending in /, with all
// it has. What moves stops being public: its link was of where it was, and
// it may go into memory.
func (s *Server) moveFile(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	to := strings.TrimPrefix(in.To, "/")
	if strings.HasSuffix(in.From, "/") {
		from := strings.TrimPrefix(in.From, "/")
		// A whole memory: where it is plugged, it follows.
		whole := memoryFolder.MatchString(from)
		moved, err := s.filesFor(r).MoveFolder(r.Context(), in.From, in.To)
		if err := s.unpublish(r.Context(), moved); err != nil {
			return nil, err
		}
		if whole && err == nil {
			if memoryFolder.MatchString(to) {
				err = s.q.RenameCardFolder(r.Context(), db.RenameCardFolderParams{FromFolder: from, ToFolder: to})
			} else {
				err = s.q.UnplugFolder(r.Context(), from)
			}
		}
		return map[string]any{"path": to, "files": len(moved)}, err
	}
	version, err := s.filesFor(r).Move(r.Context(), in.From, in.To)
	if err == nil {
		err = s.unpublish(r.Context(), []string{strings.TrimPrefix(in.From, "/")})
	}
	return map[string]any{"path": to, "version": version}, err
}

// copyFile copies a file to another path, or a folder, ending in /, with all
// it has. A copy isn't public.
func (s *Server) copyFile(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	to := strings.TrimPrefix(in.To, "/")
	if strings.HasSuffix(in.From, "/") {
		copied, err := s.filesFor(r).CopyFolder(r.Context(), in.From, in.To)
		return map[string]any{"path": to, "files": len(copied)}, err
	}
	version, err := s.filesFor(r).Copy(r.Context(), in.From, in.To)
	return map[string]any{"path": to, "version": version}, err
}

// deleteFolder deletes a folder, with every file in it. A whole memory that
// goes is unplugged from every agent.
func (s *Server) deleteFolder(_ http.ResponseWriter, r *http.Request) (any, error) {
	dir := strings.TrimSuffix(strings.TrimPrefix(r.PathValue("path"), "/"), "/") + "/"
	deleted, err := s.filesFor(r).DeleteFolder(r.Context(), dir)
	if err := s.unpublish(r.Context(), deleted); err != nil {
		return nil, err
	}
	if err == nil && memoryFolder.MatchString(dir) {
		err = s.q.UnplugFolder(r.Context(), dir)
	}
	return map[string]int{"files": len(deleted)}, err
}

// unpublish takes the links of files that are gone from where they were.
func (s *Server) unpublish(ctx context.Context, paths []string) error {
	for _, p := range paths {
		if err := s.q.UnpublishPath(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) deleteFile(_ http.ResponseWriter, r *http.Request) (any, error) {
	if err := s.filesFor(r).Delete(r.Context(), r.PathValue("path")); err != nil {
		return nil, err
	}
	// A file that is gone stops being public: a new one there isn't.
	return nil, s.unpublish(r.Context(), []string{strings.TrimPrefix(r.PathValue("path"), "/")})
}

// listSettings answers the settings, as an object.
func (s *Server) listSettings(_ http.ResponseWriter, r *http.Request) (any, error) {
	rows, err := s.q.ListSettings(r.Context())
	out := map[string]string{}
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	return out, err
}

// saveSettings changes those given, all or none.
func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) (any, error) {
	var in map[string]string
	if err := read(r, &in); err != nil {
		return nil, err
	}
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		for key, value := range in {
			if n, err := q.SetSetting(r.Context(), db.SetSettingParams{Key: key, Value: value}); err != nil {
				return err
			} else if n == 0 {
				return fail(http.StatusBadRequest, fmt.Sprintf("there is no setting %q", key))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.listSettings(w, r)
}
