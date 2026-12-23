// Command nexus is the server, and the command to add users.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"nexus"
	"nexus/internal/account"
	"nexus/internal/agent"
	"nexus/internal/api"
	"nexus/internal/browser"
	"nexus/internal/browser/host"
	"nexus/internal/chatwoot"
	"nexus/internal/cron"
	"nexus/internal/db"
	"nexus/internal/embed"
	"nexus/internal/files"
	"nexus/internal/index"
	"nexus/internal/instagram"
	"nexus/internal/legal"
	"nexus/internal/phone"
	"nexus/internal/provider"
	"nexus/internal/push"
	"nexus/internal/sentinel"
	"nexus/internal/update"
	"nexus/internal/webhook"
	"nexus/internal/whatsapp"
	"nexus/web"
)

const usage = `usage:
  nexus                          run the server
  nexus user add <email> <name>  add a user, or change its name and password:
                                 an existing one is turned on, logged out and
                                 left without its two-step login, which is the
                                 way back in for who lost everything else
  nexus browser-host             run the browsers, in a container of their own
  nexus sentinel-host            run the sentinels' scripts, in a container of
                                 their own

environment:
  DATABASE_URL  Postgres to use (required)
  NEXUS_ADDR    address to listen on (default 127.0.0.1:8080)
  S3_ENDPOINT   storage for the agents' files (optional), with S3_BUCKET,
                S3_ACCESS_KEY and S3_SECRET_KEY
  TZ            time zone of the crons, like America/Sao_Paulo
  NEXUS_BROWSER_URL    where the browsers' host is (optional), like
                       http://navegador:9333, with NEXUS_BROWSER_TOKEN
  NEXUS_ENGINE_URL     where the motor of the Claude Agent SDK is (optional),
                       like http://motor:9444, with NEXUS_ENGINE_TOKEN: see
                       deploy/motor
  NEXUS_SENTINEL_URL   where the sentinels' host is, like
                       http://sentinels:9555, with NEXUS_SENTINEL_TOKEN.
                       Without it sentinels run here, where a script could
                       read this server's environment
  NEXUS_UPDATE_CHECK   off: never ask GitHub whether a newer Nexus was
                       released (it asks every 6 hours)
  NEXUS_UPDATE_REPO    the repository whose releases it asks about, like
                       owner/name (default wnexous/nexus)
  NEXUS_CLIENT_IP_HEADER  the headers in which the proxy in front tells the
                       address of who calls (optional), by which wrong logins
                       are counted: like CF-Connecting-IP,X-Forwarded-For.
                       Name only what that proxy sets: anyone can send the rest

environment of sentinel-host:
  NEXUS_SENTINEL_TOKEN what Nexus must send, 16 characters or more (required)
  NEXUS_SENTINEL_ADDR  address to listen on (default :9555)
  NEXUS_DENO, NEXUS_DENO_DIR  as for the server

environment of browser-host:
  NEXUS_BROWSER_TOKEN  what Nexus must send, 16 characters or more (required)
  NEXUS_BROWSER_ADDR   address to listen on (default :9333)
  NEXUS_BROWSER_DATA   folder of the browsers' data (default /data)
  NEXUS_CHROME         the Chrome to run (default google-chrome)`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch args := os.Args[1:]; {
	case len(args) == 0:
		err = serve(ctx)
	case len(args) == 4 && args[0] == "user" && args[1] == "add":
		err = addUser(ctx, args[2], args[3])
	case len(args) == 1 && args[0] == "sentinel-host":
		err = sentinel.ServeHost(ctx, cmp.Or(os.Getenv("NEXUS_SENTINEL_ADDR"), ":9555"), os.Getenv("NEXUS_SENTINEL_TOKEN"))
	case len(args) == 1 && args[0] == "browser-host":
		err = host.Run(ctx, host.Config{
			Addr:   cmp.Or(os.Getenv("NEXUS_BROWSER_ADDR"), ":9333"),
			Token:  os.Getenv("NEXUS_BROWSER_TOKEN"),
			Data:   cmp.Or(os.Getenv("NEXUS_BROWSER_DATA"), "/data"),
			Chrome: cmp.Or(os.Getenv("NEXUS_CHROME"), "google-chrome"),
		})
	default:
		err = errors.New(usage)
	}
	if err != nil {
		stop()
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func serve(ctx context.Context) error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is not set")
	}
	addr := os.Getenv("NEXUS_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	var store files.Store
	if endpoint := os.Getenv("S3_ENDPOINT"); endpoint != "" {
		store, err = files.NewS3(ctx, endpoint, os.Getenv("S3_BUCKET"), os.Getenv("S3_ACCESS_KEY"), os.Getenv("S3_SECRET_KEY"))
		if err != nil {
			return err
		}
	}
	// What the files say is indexed beside them. With EMBEDDINGS_URL, by
	// meaning too: a model on an OpenAI-compatible /v1/embeddings route.
	var embedder embed.Embedder
	if url := os.Getenv("EMBEDDINGS_URL"); url != "" {
		embedder = &embed.Client{URL: url, Name: cmp.Or(os.Getenv("EMBEDDINGS_MODEL"), "embeddinggemma"), Key: os.Getenv("EMBEDDINGS_KEY"),
			QueryPrefix: os.Getenv("EMBEDDINGS_QUERY_PREFIX"), PassagePrefix: os.Getenv("EMBEDDINGS_PASSAGE_PREFIX")}
	}
	search := index.New(pool, store, embedder)
	if store != nil {
		store = search.Watch() // what Nexus writes is indexed at once
		// The files of the old layout go to memory/ and files/, before anyone
		// works with them.
		if err := agent.Relayout(ctx, pool, store); err != nil {
			return err
		}
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	// If one part stops, they all do.
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	hub := api.NewHub(pool)
	// The browsers are in a container of their own, if there is one.
	browsers := browser.New(pool, os.Getenv("NEXUS_BROWSER_URL"), os.Getenv("NEXUS_BROWSER_TOKEN"))
	// The Claude Agent SDK runs in a container of its own too, if there is one.
	motor := agent.MotorAt(os.Getenv("NEXUS_ENGINE_URL"), os.Getenv("NEXUS_ENGINE_TOKEN"))
	// The phones run on the environments, which Nexus reaches by SSH.
	phones := phone.New(pool)
	runner := &agent.Runner{Pool: pool, Connect: provider.Dial, Files: store, Index: search, Browsers: browsers, Phones: phones, Motor: motor}
	mux := http.NewServeMux()
	// The sentinels' scripts run in a sandbox of their own, if there is one:
	// here, a script could read this server's environment.
	var deno sentinel.Executor = sentinel.Local()
	if url := os.Getenv("NEXUS_SENTINEL_URL"); url != "" {
		deno = sentinel.Remote{URL: url, Token: os.Getenv("NEXUS_SENTINEL_TOKEN")}
	} else {
		log.Print("sentinels run in this server's container, where a script could read its environment: set NEXUS_SENTINEL_URL (see docker-compose.yml)")
	}
	sentinels := &sentinel.Runner{Pool: pool, Deno: deno}
	// Whether a newer Nexus was released, asked of GitHub now and then.
	updates := &update.Checker{Current: nexus.Version(), Repo: os.Getenv("NEXUS_UPDATE_REPO"), Off: os.Getenv("NEXUS_UPDATE_CHECK") == "off"}
	// The tokens of the Google and Microsoft accounts, for the API and for their emails.
	keeper := &account.Keeper{}
	more := []any{search, browsers, phones, updates, keeper}
	if motor != nil {
		more = append(more, motor) // not a nil in an interface
	}
	if headers := strings.FieldsFunc(os.Getenv("NEXUS_CLIENT_IP_HEADER"), func(r rune) bool { return r == ',' || r == ' ' }); len(headers) > 0 {
		more = append(more, api.ClientAddress(headers))
	}
	if public := os.Getenv("NEXUS_PUBLIC_URL"); public != "" {
		more = append(more, api.PublicURL(public)) // for the links of public files
	}
	// The privacy policy and how to have one's data deleted, public: only
	// when they can say who runs the instance.
	pages := legal.Pages{Operator: os.Getenv("NEXUS_OPERATOR_NAME"), Email: os.Getenv("NEXUS_OPERATOR_EMAIL")}
	if pages.On() {
		more = append(more, pages)
		mux.Handle("GET "+legal.PrivacyPath, pages)
		mux.Handle("GET "+legal.DeletionPath, pages)
	}
	handler := api.New(pool, hub, store, deno, more...)
	runner.API = handler
	mux.Handle("/api/", handler)
	mux.Handle("/ws", handler)
	mux.Handle("/ws/", handler)
	mux.Handle("/p/", handler)
	mux.Handle("/hooks/", handler) // services outside that call Nexus, like Meta's webhooks
	mux.Handle("/", web.Handler())
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx }, // ends the live connections
	}
	parts := []func() error{
		func() error { return updates.Run(ctx) },
		func() error { return runner.Run(ctx) },
		func() error { return hub.Run(ctx) },
		func() error { return search.Run(ctx) },
		func() error { return cron.Run(ctx, pool) },
		func() error { return sentinels.Run(ctx) },
		func() error { return (&webhook.Runner{Pool: pool}).Run(ctx) },
		func() error { return push.New(pool).Run(ctx) },
		func() error { return (&whatsapp.Runner{Pool: pool, Files: store}).Run(ctx) },
		func() error { return (&instagram.Runner{Pool: pool}).Run(ctx) },
		func() error { return (&chatwoot.Runner{Pool: pool, Files: store}).Run(ctx) },
		func() error { return (&account.Runner{Pool: pool, Keeper: keeper}).Run(ctx) },
		func() error { return phones.Run(ctx) },
		func() error {
			if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			return nil
		},
		func() error {
			<-ctx.Done()
			wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			return server.Shutdown(wait)
		},
	}
	if browsers != nil {
		browsers.Notify = func(ctx context.Context, slug, kind, en, pt string) {
			q := db.New(pool)
			agent.Notice(ctx, q, slug, kind, agent.Words{EN: en, PT: pt}.In(agent.Language(ctx, q)))
		}
		parts = append(parts, func() error { return browsers.Run(ctx) })
	}
	errs := make(chan error)
	for _, part := range parts {
		go func() { errs <- part() }()
	}
	log.Printf("nexus is listening on http://%s", listener.Addr())
	var first error
	for range parts {
		if err := <-errs; err != nil && first == nil {
			first = err
		}
		stop()
	}
	return first
}

func addUser(ctx context.Context, email, name string) error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is not set")
	}
	password, err := readPassword()
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := api.SaveUser(ctx, pool, email, name, password); err != nil {
		return err
	}
	fmt.Println("saved", email)
	return nil
}

// readPassword asks for it without showing it, or reads it from a pipe.
func readPassword() (string, error) {
	stdin := int(os.Stdin.Fd())
	if !term.IsTerminal(stdin) {
		b, err := io.ReadAll(os.Stdin)
		return strings.TrimRight(string(b), "\r\n"), err
	}
	fmt.Fprint(os.Stderr, "Password: ")
	b, err := term.ReadPassword(stdin)
	fmt.Fprintln(os.Stderr)
	return string(b), err
}
