// Package logging writes logs as JSON and keeps secrets and personal data out.
package logging

import (
	"io"
	"log/slog"
	"strings"
)

var hidden = []string{"password", "secret", "token", "pin", "otp", "code_value", "authorization", "cookie",
	"phone", "account_number", "id_number", "email", "url"}

// New makes a logger. A field whose name says that it holds a secret or
// personal data is written as "hidden", whoever logs it.
func New(w io.Writer, program, release string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{ReplaceAttr: hide})).
		With("program", program, "release", release)
}

func hide(_ []string, a slog.Attr) slog.Attr {
	key := strings.ToLower(a.Key)
	for _, h := range hidden {
		if key == h || strings.HasSuffix(key, "_"+h) || strings.HasPrefix(key, h+"_") {
			return slog.String(a.Key, "hidden")
		}
	}
	return a
}
