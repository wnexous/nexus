package sentinel

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeExec answers what a script would, without Deno.
type fakeExec struct{ got string }

func (f *fakeExec) Exec(_ context.Context, code string, in Input) (string, string, error) {
	f.got = code + "|" + in.Event.Type + "|" + in.Secrets["KEY"]
	if strings.Contains(code, "fail") {
		return "", "printed", errors.New("it failed")
	}
	return "out", "printed", nil
}

// A sentinels' host runs what it is given for whoever has its token, and
// says back the output, the log and the error.
func TestRemote(t *testing.T) {
	if _, err := Host("short", &fakeExec{}); err == nil {
		t.Error("a host took a short token")
	}
	exec := &fakeExec{}
	h, err := Host("a-token-of-16-chars", exec)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	in := Input{Event: EventInput{Type: "cron.hourly"}, Secrets: map[string]string{"KEY": "v"}}

	r := Remote{URL: srv.URL + "/", Token: "a-token-of-16-chars"}
	out, log, err := r.Exec(context.Background(), "code", in)
	if out != "out" || log != "printed" || err != nil || exec.got != "code|cron.hourly|v" {
		t.Errorf("got %q, %q, %v; the host ran %q", out, log, err, exec.got)
	}
	out, log, err = r.Exec(context.Background(), "fail", in)
	if out != "" || log != "printed" || err == nil || err.Error() != "it failed" {
		t.Errorf("a failing script: %q, %q, %v", out, log, err)
	}
	exec.got = ""
	if _, _, err := (Remote{URL: srv.URL, Token: "a-token-of-16-xxxx"}).Exec(context.Background(), "code", in); err == nil || exec.got != "" {
		t.Errorf("a wrong token: %v, ran %q", err, exec.got)
	}
	if _, _, err := (Remote{URL: "http://127.0.0.1:1", Token: "x"}).Exec(context.Background(), "code", in); err == nil || !strings.Contains(err.Error(), "can't be reached") {
		t.Errorf("a host that isn't there: %v", err)
	}
}
