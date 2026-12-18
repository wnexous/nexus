package ssh_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	xssh "golang.org/x/crypto/ssh"

	"nexus/internal/connection/ssh"
	"nexus/internal/connection/ssh/sshtest"
	"nexus/internal/db"
)

var ctx = context.Background()

func config(s *sshtest.Server, auth string) json.RawMessage {
	b, _ := json.Marshal(ssh.Config{Host: s.Host, Port: s.Port, User: "ana", Auth: auth})
	return b
}

func setup(t *testing.T, old *db.Connection, config json.RawMessage, secret string) db.Connection {
	t.Helper()
	saved, err := ssh.Kind{}.Setup(old, config, secret)
	if err != nil {
		t.Fatal(err)
	}
	return db.Connection{Slug: "box", Kind: "ssh", Config: saved.Config, Info: saved.Info, Secret: saved.Secret}
}

func info(t *testing.T, c db.Connection) ssh.Info {
	t.Helper()
	var i ssh.Info
	if err := json.Unmarshal(c.Info, &i); err != nil {
		t.Fatal(err)
	}
	return i
}

func run(t *testing.T, c *db.Connection, command string) ssh.Result {
	t.Helper()
	r, err := ssh.Run(ctx, *c, command)
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	if r.Info != nil {
		c.Info = r.Info
	}
	return r
}

func TestKey(t *testing.T) {
	s := sshtest.New(t, "")
	c := setup(t, nil, config(s, "key"), "")
	public := info(t, c).PublicKey
	if !strings.HasPrefix(public, "ssh-ed25519 ") || !strings.Contains(c.Secret, "PRIVATE KEY") {
		t.Fatalf("public key %q", public)
	}
	if _, err := ssh.Run(ctx, c, "hi"); err == nil || !strings.Contains(err.Error(), "unable to authenticate") {
		t.Errorf("before the server has the key: %v", err)
	}
	s.Allow(t, public)

	r := run(t, &c, "echo hi")
	if r.Stdout != "ran: echo hi" || r.Stderr != "" || r.ExitCode != 0 || r.Info == nil {
		t.Errorf("result = %+v", r)
	}
	if got, want := info(t, c).HostKey, strings.TrimSpace(string(xssh.MarshalAuthorizedKey(s.HostKey))); got != want {
		t.Errorf("host key = %q, want the server's %q", got, want)
	}
	if r := run(t, &c, "fail"); r.ExitCode != 3 || r.Stderr != "oops" || r.Info != nil {
		t.Errorf("fail = %+v", r)
	}
	if r := run(t, &c, "big"); len(r.Stdout) > ssh.MaxOutput+50 || !strings.HasSuffix(r.Stdout, "[10000 more bytes cut]") {
		t.Errorf("big output: %d bytes, ending %q", len(r.Stdout), r.Stdout[len(r.Stdout)-30:])
	}

	// Saving it again keeps the key, unless asked for another.
	again := setup(t, &c, config(s, "key"), "")
	if again.Secret != c.Secret || info(t, again) != info(t, c) {
		t.Error("saving it again changed it")
	}
}

func TestPassword(t *testing.T) {
	s := sshtest.New(t, "secret")
	c := setup(t, nil, config(s, "password"), "wrong")
	if info(t, c).PublicKey != "" {
		t.Error("a password connection has a public key")
	}
	if _, err := ssh.Run(ctx, c, "hi"); err == nil {
		t.Error("logged in with a wrong password")
	}
	c = setup(t, &c, config(s, "password"), "secret")
	run(t, &c, "hi")
	if c = setup(t, &c, config(s, "password"), ""); c.Secret != "secret" {
		t.Errorf("an empty password changed it to %q", c.Secret)
	}
	if c = setup(t, &c, config(s, "key"), ""); !strings.Contains(c.Secret, "PRIVATE KEY") || info(t, c).PublicKey == "" {
		t.Error("changing to a key didn't make one")
	}
}

func TestHostKeyChanged(t *testing.T) {
	s := sshtest.New(t, "pw")
	other := sshtest.New(t, "pw")
	c := setup(t, nil, config(s, "password"), "pw")
	run(t, &c, "hi")

	// Another server where the first was, as if someone were in between.
	moved := c
	moved.Config = config(other, "password")
	if _, err := ssh.Run(ctx, moved, "hi"); err == nil || !strings.Contains(err.Error(), "key changed") {
		t.Errorf("another server's key: %v", err)
	}
	if len(other.Commands()) != 0 {
		t.Error("ran a command on the other server")
	}

	// Saving it with another address, or asking, trusts the next key.
	moved = setup(t, &c, config(other, "password"), "pw")
	if info(t, moved).HostKey != "" {
		t.Error("kept the host key of another address")
	}
	forget := json.RawMessage(strings.Replace(string(config(s, "password")), "}", `,"forget_host_key":true}`, 1))
	c = setup(t, &c, forget, "")
	if info(t, c).HostKey != "" || strings.Contains(string(c.Config), "forget") {
		t.Errorf("after forgetting: info %s, config %s", c.Info, c.Config)
	}
}

func TestTimeout(t *testing.T) {
	s := sshtest.New(t, "pw")
	c := setup(t, nil, config(s, "password"), "pw")
	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	r, err := ssh.Run(short, c, "sleep")
	if err != nil || !r.TimedOut || r.ExitCode != -1 {
		t.Errorf("sleep = %+v, %v; want it timed out", r, err)
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := ssh.Run(stopped, c, "hi"); err == nil {
		t.Error("ran with a canceled context")
	}
}

func TestInvalid(t *testing.T) {
	for _, tc := range []struct{ config, secret string }{
		{`{"host":"","user":"a","auth":"key"}`, ""},
		{`{"host":"a b","user":"a","auth":"key"}`, ""},
		{`{"host":"h","port":70000,"user":"a","auth":"key"}`, ""},
		{`{"host":"h","user":"","auth":"key"}`, ""},
		{`{"host":"h","user":"a","auth":"magic"}`, ""},
		{`{"host":"h","user":"a","auth":"password"}`, ""},
		{`{"host":"h","user":"a","auth":"key"}`, "not a key"},
		{`{"host":"h","user":"a","auth":"key"}`, "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFaX me@box\n"},
		{`{"host":"h","user":"a","auth":"key","extra":1}`, ""},
	} {
		if _, err := (ssh.Kind{}).Setup(nil, json.RawMessage(tc.config), tc.secret); err == nil {
			t.Errorf("Setup(%s, %q) took it", tc.config, tc.secret)
		}
	}
	c := setup(t, nil, json.RawMessage(`{"host":"h","user":"a","auth":"password"}`), "pw")
	if !strings.Contains(string(c.Config), `"port":22`) {
		t.Errorf("config = %s, want port 22 by default", c.Config)
	}
}

// A saved password doesn't follow the connection to another address: it
// would go to whoever answers there. A key may, as only its signature goes.
func TestMovedHost(t *testing.T) {
	a, b := sshtest.New(t, "pw"), sshtest.New(t, "pw")
	c := setup(t, nil, config(a, "password"), "pw")
	if _, err := (ssh.Kind{}).Setup(&c, config(b, "password"), ""); err == nil || !strings.Contains(err.Error(), "give the password again") {
		t.Errorf("moved without the password: %v", err)
	}
	if moved := setup(t, &c, config(b, "password"), "pw"); moved.Secret != "pw" {
		t.Errorf("moved with the password: %q", moved.Secret)
	}
	if same := setup(t, &c, config(a, "password"), ""); same.Secret != "pw" {
		t.Errorf("same address keeps the password: %q", same.Secret)
	}
	k := setup(t, nil, config(a, "key"), "")
	if moved := setup(t, &k, config(b, "key"), ""); moved.Secret != k.Secret {
		t.Error("a key did not follow the connection")
	}
}
