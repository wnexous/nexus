package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// The codes of an authenticator app, as RFC 6238 has them and every such app
// makes them: six digits that change each 30 seconds, from a secret that the
// app and Nexus share.

const totpPeriod = 30 // seconds

var totpText = base32.StdEncoding.WithPadding(base32.NoPadding)

// newTotpSecret makes a secret, as the apps take it.
func newTotpSecret() string {
	b := make([]byte, 20)
	rand.Read(b)
	return totpText.EncodeToString(b)
}

// totpURI is what the app reads, from a QR code, to keep the secret.
func totpURI(secret, email string) string {
	return "otpauth://totp/" + url.PathEscape("Nexus:"+email) + "?secret=" + secret + "&issuer=Nexus"
}

// totpAt is the code of a step, which is a period of time counted from 1970.
func totpAt(key []byte, step int64) string {
	var message [8]byte
	binary.BigEndian.PutUint64(message[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(message[:])
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[at:at+4])&0x7fffffff)%1_000_000)
}

// totpCheck tells whether a code is the one of now, of the step before or of
// the next one, for clocks that are a little off, and of which step it is.
func totpCheck(secret, code string, now time.Time) (int64, bool) {
	key, err := totpText.DecodeString(secret)
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if err != nil || len(key) == 0 || len(code) != 6 {
		return 0, false
	}
	step := now.Unix() / totpPeriod
	for _, s := range []int64{step, step - 1, step + 1} {
		if subtle.ConstantTimeCompare([]byte(totpAt(key, s)), []byte(code)) == 1 {
			return s, true
		}
	}
	return 0, false
}
