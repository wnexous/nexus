package browser

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"nexus/internal/db"
	"nexus/internal/db/dbtest"
)

// TestPasskeys asks a page of a browser for a passkey: it fails at once,
// where Chrome alone would wait for an authenticator until the site gives
// up, and no passkey is made in it. It needs a browsers' host that
// reaches the internet: passkeys need a secure origin.
func TestPasskeys(t *testing.T) {
	where := os.Getenv("NEXUS_TEST_BROWSER_URL")
	if where == "" {
		t.Skip("NEXUS_TEST_BROWSER_URL is not set")
	}
	pool := dbtest.New(t)
	q := db.New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := q.CreateBrowser(ctx, db.CreateBrowserParams{Slug: "chaves", Name: "Chaves", IdleMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	m := New(pool, where, os.Getenv("NEXUS_TEST_BROWSER_TOKEN"))
	m.Forget(ctx, "chaves", User)
	defer m.Forget(context.Background(), "chaves", User)
	if _, err := m.Act(ctx, User, "chaves", Action{Kind: "open", URL: "https://example.com/"}); err != nil {
		t.Fatal(err)
	}
	b := m.Get("chaves")
	eval := func(expression string) string {
		t.Helper()
		var out struct {
			Result struct {
				Value any `json:"value"`
			} `json:"result"`
		}
		if err := b.call(ctx, b.tab(0).session, "Runtime.evaluate", map[string]any{"expression": expression, "returnByValue": true, "awaitPromise": true, "userGesture": true}, &out); err != nil {
			t.Fatal(err)
		}
		v, _ := json.Marshal(out.Result.Value)
		return string(v)
	}
	// A sign-in with any passkey of the site, as on a login page.
	got := eval(`(async () => {
		const start = Date.now()
		try {
			await navigator.credentials.get({publicKey: {challenge: new Uint8Array(32), rpId: 'example.com', userVerification: 'preferred', timeout: 60000}})
			return 'signed in'
		} catch (e) {
			return e.name + ' after ' + (Date.now() - start) + ' ms'
		}
	})()`)
	if !strings.HasPrefix(got, `"NotAllowedError after `) {
		t.Fatalf("the passkey request: %s", got)
	}
	words := strings.Fields(strings.Trim(got, `"`))
	if ms, err := strconv.Atoi(words[len(words)-2]); err != nil || ms > 5000 {
		t.Fatalf("the passkey request took long: %s", got)
	}
	// Nor is a passkey made in it, when a site offers one.
	got = eval(`(async () => {
		try {
			await navigator.credentials.create({publicKey: {challenge: new Uint8Array(32), rp: {name: 'Exemplo', id: 'example.com'},
				user: {id: new Uint8Array(8), name: 'ana', displayName: 'Ana'}, pubKeyCredParams: [{type: 'public-key', alg: -7}],
				authenticatorSelection: {userVerification: 'discouraged', residentKey: 'discouraged'}, timeout: 60000}})
			return 'made'
		} catch (e) {
			return e.name
		}
	})()`)
	if got != `"NotAllowedError"` {
		t.Fatalf("making a passkey: %s", got)
	}
}
