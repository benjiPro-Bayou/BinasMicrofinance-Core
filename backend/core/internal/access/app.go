package access

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // the standard of the authenticator apps (RFC 6238) asks for it
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const appPeriod = 30 // seconds

var base32Text = base32.StdEncoding.WithPadding(base32.NoPadding)

// newAppKey gives the key as the text that a person can type into the app.
func newAppKey() (string, error) {
	b := make([]byte, 20)
	_, err := rand.Read(b)
	return base32Text.EncodeToString(b), err
}

// appAddress is what the picture holds that the app scans.
func appAddress(institution, username, key string) string {
	label := url.PathEscape(institution + ":" + username)
	return "otpauth://totp/" + label + "?" + strings.ReplaceAll(url.Values{"secret": {key}, "issuer": {institution},
		"algorithm": {"SHA1"}, "digits": {"6"}, "period": {fmt.Sprint(appPeriod)}}.Encode(), "+", "%20")
}

func appCode(key string, step int64) (string, error) {
	b, err := base32Text.DecodeString(key)
	if err != nil {
		return "", err
	}
	h := hmac.New(sha1.New, b)
	_ = binary.Write(h, binary.BigEndian, step)
	sum := h.Sum(nil)
	at := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[at:])&0x7fffffff)%1_000_000), nil
}

// checkAppCode gives the step of a right code. Clocks may differ by one step.
// A step that was used before, or an older one, is refused.
func checkAppCode(key, code string, last int64, now time.Time) (int64, bool, error) {
	at := now.Unix() / appPeriod
	for step := at - 1; step <= at+1; step++ {
		want, err := appCode(key, step)
		if err != nil {
			return 0, false, err
		}
		if step > last && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return step, true, nil
		}
	}
	return 0, false, nil
}

// Recovery codes have ten signs without those that look alike.
const recoverySigns = "23456789abcdefghjkmnpqrstuvwxyz"

func newRecoveryCode() (string, error) {
	var out strings.Builder
	b := make([]byte, 1)
	for out.Len() < 11 {
		if out.Len() == 5 {
			out.WriteByte('-')
		}
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		if int(b[0]) < 256/len(recoverySigns)*len(recoverySigns) {
			out.WriteByte(recoverySigns[int(b[0])%len(recoverySigns)])
		}
	}
	return out.String(), nil
}

// typed brings a code that a person typed into one form.
func typed(code string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, code))
}
