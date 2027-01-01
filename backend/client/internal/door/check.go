package door

import (
	"context"
	"errors"
	"html/template"
	"io"
	"net/http"
	"strings"

	"binascore.local/backend/client/internal/guard"
	"binascore.local/backend/client/internal/paper"
	"binascore.local/backend/platform/httpapi"
)

// The page where anybody who was given a statement finds out whether it is
// ours and whether somebody changed it. It needs no sign in and no script.

const largestFile = 8 << 20

var checkPage = template.Must(template.New("check").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>Check a statement · {{.Name}}</title>
<style>
body { font: 1rem/1.5 system-ui, sans-serif; margin: 0; color: #16202e; background: #f4f6fa }
main { max-width: 34rem; margin: 0 auto; padding: 2rem 1rem }
form, .answer { background: #fff; border: 1px solid #d4dbe6; border-radius: .75rem; padding: 1rem; margin-top: 1rem }
label { display: block; font-weight: 600; margin-top: .75rem }
input { font: inherit; width: 100%; box-sizing: border-box; padding: .6rem; border: 1px solid #6b7a90; border-radius: .5rem; margin-top: .25rem }
button { font: inherit; font-weight: 600; margin-top: 1rem; padding: .7rem 1.2rem; border: 0; border-radius: .5rem; background: {{.Color}}; color: #fff }
.answer { border-left: .4rem solid #b3261e }
.fine { border-left-color: #1b7f4b }
.half { border-left-color: #946200 }
</style>
</head>
<body>
<main>
<h1>Check a statement</h1>
<p>{{.Name}} gives every statement a number. Write the number, and choose the file that you were given.</p>
{{with .Answer}}<div class="answer {{.Look}}" role="status"><strong>{{.Title}}</strong><br>{{.Text}}</div>{{end}}
<form method="post" action="/app/check" enctype="multipart/form-data">
<label for="number">Number of the statement</label>
<input id="number" name="number" value="{{.Number}}" required maxlength="40" autocomplete="off" placeholder="MS…">
<label for="file">The file</label>
<input id="file" name="file" type="file" accept="application/pdf">
<button>Check</button>
</form>
<p>We only compare the file. We do not keep it, and we cannot open it without its password.</p>
</main>
</body>
</html>
`))

type checked struct {
	Name, Number string
	Color        template.CSS
	Answer       *answer
}

type answer struct{ Look, Title, Text string }

var (
	errForm = httpapi.Problem{Status: http.StatusBadRequest, Code: "not_readable", Message: "this form cannot be read, or its file is larger than 8 MB"}
)

// check answers the page. Each look with a number counts for its address, so
// nobody can try many.
func (d *Door) check(g *httpapi.Guard) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in, ok := d.institutions.ByHost(r.Host)
		if !ok {
			g.Refuse(w, r, errHost)
			return
		}
		ctx := context.WithValue(r.Context(), key{}, &visit{in: in, host: r.Host})
		start, err := d.start(ctx)
		if err != nil {
			g.Refuse(w, r, err)
			return
		}
		out := checked{Name: start.Name, Color: "#1f5fbf"}
		if r.Method == http.MethodPost {
			a := guard.Address(r)
			if err := guard.Enter(ctx, in.Pool, a); err != nil {
				g.Refuse(w, r, err)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, largestFile+1<<16)
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				g.Refuse(w, r, errForm)
				return
			}
			defer func() { _ = r.MultipartForm.RemoveAll() }()
			if out.Number = strings.TrimSpace(r.FormValue("number")); len(out.Number) > 40 {
				out.Number = out.Number[:40]
			}
			known, err := paper.Find(ctx, in.Pool, out.Number)
			if err != nil {
				g.Refuse(w, r, err)
				return
			}
			var content []byte
			file, _, err := r.FormFile("file")
			if err == nil {
				content, err = io.ReadAll(file)
				_ = file.Close()
			}
			if err != nil && !errors.Is(err, http.ErrMissingFile) {
				g.Refuse(w, r, errForm)
				return
			}
			switch {
			case known == nil:
				if err := guard.Refused(context.WithoutCancel(ctx), in.Pool, a); err != nil {
					d.log.Error("a refusal was not counted", "institution", in.Code, "error", err.Error())
				}
				out.Answer = &answer{"", "We do not know this number.", "Either the number is wrong, or the statement is not from us."}
			case len(content) == 0:
				out.Answer = &answer{"half", "We know this number.", "We made a statement with it on " + known.MadeAt.Format("2006-01-02") + ", from " + known.From.String() + " until " + known.Until.String() + ". Choose the file too, to see whether somebody changed it."}
			case known.Is(content):
				out.Answer = &answer{"fine", "This file is ours and nobody changed it.", "We made it on " + known.MadeAt.Format("2006-01-02") + ", from " + known.From.String() + " until " + known.Until.String() + "."}
			default:
				out.Answer = &answer{"", "This file is not the one that we made.", "We know the number, but the file was changed or is another one. Do not trust what it says."}
			}
		}
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		if err := checkPage.Execute(w, out); err != nil {
			d.log.Warn("the page for checks was not sent", "error", err.Error())
		}
	})
}
