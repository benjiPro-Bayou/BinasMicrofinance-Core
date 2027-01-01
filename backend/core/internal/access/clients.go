package access

import "time"

// The authenticator app of a client works as that of the staff. Where its key
// lies is the business of the module for the phones of clients.

// NewAppKey makes the key that a person can also type into the app.
func NewAppKey() (string, error) { return newAppKey() }

// AppAddress is what the picture holds that the app scans.
func AppAddress(institution, username, key string) string {
	return appAddress(institution, username, key)
}

// CheckAppCode gives the step of a right code that is newer than the last one.
func CheckAppCode(key, code string, last int64) (int64, bool, error) {
	return checkAppCode(key, code, last, time.Now())
}

// RecoveryCodes is how many codes somebody gets for the day when the phone is
// lost.
const RecoveryCodes = recoveryCodes

func NewRecoveryCode() (string, error) { return newRecoveryCode() }

// Typed brings a code that a person typed into one form.
func Typed(code string) string { return typed(code) }
