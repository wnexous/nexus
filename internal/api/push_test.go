package api

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"testing"

	"nexus/internal/db"
)

// A device gets notifications while it is logged in, and only its person
// turns them off or tries them.
func TestPushDevices(t *testing.T) {
	c, pool := setup(t)
	q := db.New(pool)
	c.login()
	var key struct{ Key string }
	c.do("GET", "/api/me/push", nil, 200, &key)
	first := key.Key
	c.do("GET", "/api/me/push", nil, 200, &key)
	if b, err := base64.RawURLEncoding.DecodeString(key.Key); err != nil || len(b) != 65 || key.Key != first {
		t.Fatalf("the key: %q, then %q", first, key.Key)
	}
	mine, _ := ecdh.P256().GenerateKey(rand.Reader)
	keys := object{"p256dh": base64.RawURLEncoding.EncodeToString(mine.PublicKey().Bytes()), "auth": base64.RawURLEncoding.EncodeToString(make([]byte, 16))}
	// As JSON.stringify gives a PushSubscription, in every browser.
	here := object{"endpoint": "https://127.0.0.1:9/push/x", "expirationTime": nil, "keys": keys}
	for _, bad := range []object{
		{"endpoint": "http://push.example/x", "keys": keys}, {"endpoint": "", "keys": keys},
		{"endpoint": "https://push.example/x", "keys": object{"p256dh": "AAAA", "auth": keys["auth"]}},
		{"endpoint": "https://push.example/x", "keys": object{"p256dh": keys["p256dh"], "auth": "AA"}},
	} {
		c.do("PUT", "/api/me/push", bad, 400, nil)
	}
	c.do("POST", "/api/me/push/test", object{"endpoint": here["endpoint"]}, 404, nil)
	c.do("PUT", "/api/me/push", here, 204, nil)
	c.do("PUT", "/api/me/push", here, 204, nil) // again, as each time Nexus opens
	devices := func(want int, people ...string) {
		t.Helper()
		if got, err := q.PushDevices(ctx, people); err != nil || len(got) != want {
			t.Errorf("devices of %v: %+v, %v, want %d", people, got, err, want)
		}
	}
	devices(1)
	devices(1, "joao")
	devices(0, "maria")
	c.do("POST", "/api/me/push/test", object{"endpoint": here["endpoint"]}, 502, nil) // the local network isn't called
	c.do("DELETE", "/api/me/push", object{"endpoint": here["endpoint"]}, 204, nil)
	devices(0)
	c.do("PUT", "/api/me/push", here, 204, nil)
	c.do("POST", "/api/logout", nil, 204, nil)
	devices(0) // it ended with the login
}
