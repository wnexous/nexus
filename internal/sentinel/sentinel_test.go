package sentinel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

var ctx = context.Background()

// deno is the Deno of the tests, which may reach this machine. Without Deno,
// the tests that need it are skipped.
func deno(t *testing.T) Deno {
	t.Helper()
	d := Local()
	d.DenyNet = nil
	if out, err := exec.Command(d.Path, "--version").CombinedOutput(); err != nil {
		t.Skipf("no Deno (set NEXUS_DENO): %v %s", err, out)
	}
	return d
}

func TestExec(t *testing.T) {
	d := deno(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "5 left, key "+r.Header.Get("Authorization"))
	}))
	defer site.Close()
	t.Setenv("NEXUS_SECRET_THING", "in nexus's environment")

	code := `export default async function ({ event, last, secrets }) {
  console.log("checking", event.type);
  const text = await (await fetch("` + site.URL + `", { headers: { Authorization: secrets.KEY } })).text();
  let env = "read";
  try { Deno.env.get("NEXUS_SECRET_THING") } catch { env = "denied" }
  let disk = "read";
  try { Deno.readTextFileSync("/etc/hostname") } catch { disk = "denied" }
  return [text, env, disk, last];
}`
	last := "before"
	output, printed, err := d.Exec(ctx, code, Input{
		Event:   EventInput{ID: "e1", Type: "tick"},
		Last:    &last,
		Secrets: map[string]string{"KEY": "k1"},
	})
	if err != nil {
		t.Fatal(err, printed)
	}
	if output != `["5 left, key k1","denied","denied","before"]` {
		t.Errorf("output = %s", output)
	}
	if printed != "checking tick\n" {
		t.Errorf("log = %q", printed)
	}

	for _, tt := range []struct{ code, err, log string }{
		{`export default () => { console.log("before"); throw new Error("down") }`, "Error: down", "before\n"},
		{`export default () => { syntax error`, "exit status 1: error: SyntaxError: Expected", ""},
		{`export const run = () => "x"`, "the script must have a function as its default export", ""},
		{`export default async () => { await new Promise(() => {}) }`, "Top-level await promise never resolved", ""},
	} {
		_, printed, err := d.Exec(ctx, tt.code, Input{})
		if err == nil || !strings.Contains(err.Error(), tt.err) || printed != tt.log {
			t.Errorf("%s:\nerror %v, log %q\nwant %q, log %q", tt.code, err, printed, tt.err, tt.log)
		}
	}

	for code, want := range map[string]string{
		`export default () => {}`:             "",
		`export default () => null`:           "",
		`export default () => "text"`:         "text",
		`export default () => 3`:              "3",
		`export default async () => ({a: 1})`: `{"a":1}`,
		`export default ({ last }) => last`:   "",
	} {
		if output, _, err := d.Exec(ctx, code, Input{}); output != want || err != nil {
			t.Errorf("%s: output %q, %v; want %q", code, output, err, want)
		}
	}

	// Sentinels in production only reach the internet.
	d.DenyNet = private
	_, _, err = d.Exec(ctx, `export default async () => { await fetch("`+site.URL+`") }`, Input{})
	if err == nil || !strings.Contains(err.Error(), "Requires net access") {
		t.Errorf("reached this machine: %v", err)
	}
	_, _, err = d.Exec(ctx, `export default async () => { await fetch("http://[::ffff:127.0.0.1]:`+site.URL[strings.LastIndex(site.URL, ":")+1:]+`") }`, Input{})
	if err == nil {
		t.Errorf("reached this machine by IPv6")
	}
}

func TestRunner(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	r := &Runner{Pool: pool, Deno: deno(t)}
	if err := q.SaveSecret(ctx, db.SaveSecretParams{Key: "KEY", Value: "k1"}); err != nil {
		t.Fatal(err)
	}
	create := func(slug, fires string, types ...string) {
		t.Helper()
		err := q.CreateSentinel(ctx, db.CreateSentinelParams{
			Slug: slug, Name: slug, Fires: fires, Secrets: []string{"KEY", "GONE"},
			Code: `export default ({ event, secrets }) => {
  console.log(Object.keys(secrets).join(","));
  if (event.context === "fail") throw new Error("down");
  return event.context;
}`,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := q.AddSentinelSubscriptions(ctx, db.AddSentinelSubscriptionsParams{Slug: slug, EventTypes: types}); err != nil {
			t.Fatal(err)
		}
	}
	create("change", "change", "tick", "*")
	create("output", "output", "tick")
	emit := func(text string) string {
		t.Helper()
		id, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "tick", Context: text, Source: "user"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	runAll := func(slug string) {
		t.Helper()
		for {
			ran, err := r.RunNext(ctx, slug)
			if err != nil {
				t.Fatal(err)
			}
			if !ran {
				return
			}
		}
	}
	created := func(slug string) (out []string) {
		t.Helper()
		events, err := q.ListEvents(ctx, db.ListEventsParams{EventTypes: []string{"sentinel." + slug}, MaxEvents: 10})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			out = append(out, fmt.Sprintf("%s %s %v", e.Source, e.Context, e.ParentIds))
		}
		slices.Reverse(out)
		return out
	}

	ids := []string{emit("5"), emit("5"), emit(""), emit("4"), emit("4")}
	runAll("change")
	runAll("output")
	// The first output is only recorded, and nothing isn't a change.
	if got, want := created("change"), []string{"sentinel:change 4 [" + ids[3] + "]"}; !slices.Equal(got, want) {
		t.Errorf("change: %q\nwant %q", got, want)
	}
	want := []string{"sentinel:output 5 [" + ids[0] + "]", "sentinel:output 5 [" + ids[1] + "]",
		"sentinel:output 4 [" + ids[3] + "]", "sentinel:output 4 [" + ids[4] + "]"}
	if got := created("output"); !slices.Equal(got, want) {
		t.Errorf("output: %q\nwant %q", got, want)
	}
	s, err := q.GetSentinel(ctx, "change")
	if err != nil || s.LastOutput == nil || *s.LastOutput != "4" || s.LastLog != "KEY\n" || s.LastError != nil || s.LastRunAt == nil {
		t.Errorf("sentinel = %+v, %v", s, err)
	}
	e, err := q.GetEvent(ctx, ids[0])
	if err != nil || e.Status != "done" ||
		string(e.Deliveries) != `{"sentinel:change": {"status": "done", "directed": false}, "sentinel:output": {"status": "done", "directed": false}}` {
		t.Errorf("event = %+v, deliveries %s, %v", e, e.Deliveries, err)
	}
	// Its own events, though it subscribes to *, don't come back to it;
	// those of others do.
	var got []string
	err = pool.QueryRow(ctx, `SELECT array_agg(e.event_type ORDER BY e.seq) FROM sentinel_deliveries d
		JOIN events e ON e.id = d.event_id WHERE d.sentinel_slug = 'change' AND e.event_type <> 'tick'`).Scan(&got)
	if want := slices.Repeat([]string{"sentinel.output"}, 4); err != nil || !slices.Equal(got, want) {
		t.Errorf("change got %q, %v", got, err)
	}

	// A failure is tried again, and after 3 the event waits.
	if _, err := pool.Exec(ctx, "DELETE FROM sentinels WHERE slug = 'output'"); err != nil {
		t.Fatal(err)
	}
	failed := emit("fail")
	runAll("change")
	s, _ = q.GetSentinel(ctx, "change")
	e, _ = q.GetEvent(ctx, failed)
	if s.LastError == nil || !strings.Contains(*s.LastError, "Error: down") || *s.LastOutput != "4" || e.Status != "new" ||
		!strings.Contains(string(e.Deliveries), `"attempts": 1`) {
		t.Errorf("after a failure: %+v, event %s", s, e.Deliveries)
	}
	if _, err := pool.Exec(ctx, "UPDATE sentinel_deliveries SET retry_at = now(), attempts = 2 WHERE event_id = $1", failed); err != nil {
		t.Fatal(err)
	}
	runAll("change")
	if e, _ = q.GetEvent(ctx, failed); e.Status != "pending" {
		t.Errorf("after 3 failures: %s", e.Deliveries)
	}
	if n, err := q.RetrySentinelDelivery(ctx, db.RetrySentinelDeliveryParams{EventID: failed, Slug: "change"}); n != 1 || err != nil {
		t.Errorf("retry: %d, %v", n, err)
	}

	// Off, it doesn't run, nor get new events; deleted, its events are done.
	if _, err := pool.Exec(ctx, "UPDATE sentinels SET enabled = false"); err != nil {
		t.Fatal(err)
	}
	if ran, err := r.RunNext(ctx, "change"); ran || err != nil {
		t.Errorf("ran while off: %v", err)
	}
	if e, _ := q.GetEvent(ctx, emit("3")); e.Status != "done" {
		t.Errorf("delivered while off: %+v", e)
	}
	if n, err := q.DeleteSentinel(ctx, "change"); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if e, _ = q.GetEvent(ctx, failed); e.Status != "done" || string(e.Deliveries) != "{}" {
		t.Errorf("after deleting its sentinel: %+v", e)
	}
}

func TestFires(t *testing.T) {
	text := func(s string) *string { return &s }
	for _, tt := range []struct {
		fires  string
		last   *string
		output string
		want   bool
	}{
		{"change", nil, "a", false},
		{"change", text("a"), "a", false},
		{"change", text("a"), "b", true},
		{"change", text(""), "b", true},
		{"change", text("a"), "", false},
		{"output", nil, "a", true},
		{"output", text("a"), "a", true},
		{"output", text("a"), "", false},
	} {
		if got := Fires(db.Sentinel{Fires: tt.fires, LastOutput: tt.last}, tt.output); got != tt.want {
			t.Errorf("Fires(%s, %v, %q) = %v", tt.fires, tt.last, tt.output, got)
		}
	}
}

func TestLocal(t *testing.T) {
	t.Setenv("NEXUS_DENO", "")
	t.Setenv("NEXUS_DENO_DIR", "")
	if d := Local(); d.Path != "deno" || d.Cache != filepath.Join(os.TempDir(), "nexus-deno") || len(d.DenyNet) == 0 {
		t.Errorf("Local() = %+v", d)
	}
}

func TestRun(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	r := &Runner{Pool: pool, Deno: deno(t)}
	err := q.CreateSentinel(ctx, db.CreateSentinelParams{Slug: "echo", Name: "Echo", Fires: "output", EventType: "echo.saw", Code: `export default ({ event }) => "saw " + event.context`})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.AddSentinelSubscriptions(ctx, db.AddSentinelSubscriptionsParams{Slug: "echo", EventTypes: []string{"tick"}}); err != nil {
		t.Fatal(err)
	}
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error)
	go func() { done <- r.Run(runCtx) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	time.Sleep(200 * time.Millisecond) // listening
	for _, text := range []string{"a", "b"} {
		if _, err := q.CreateEvent(ctx, db.CreateEventParams{EventType: "tick", Context: text, Source: "user"}); err != nil {
			t.Fatal(err)
		}
	}
	for range 100 {
		events, err := q.ListEvents(ctx, db.ListEventsParams{EventTypes: []string{"echo.saw"}, MaxEvents: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(events) == 2 {
			if events[1].Context != "saw a" || events[0].Context != "saw b" {
				t.Errorf("events = %+v", events)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the sentinel didn't run")
}

func TestMask(t *testing.T) {
	secrets := map[string]string{"TOKEN": "abc123456", "LONG": "abc123456789", "PIN": "1234"}
	got := mask("a abc123456789 b abc123456 c 1234", secrets)
	if got != "a [secret LONG] b [secret TOKEN] c 1234" {
		t.Errorf("mask = %q", got)
	}
}
