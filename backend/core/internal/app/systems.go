package app

import (
	"context"
	"maps"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.yaml.in/yaml/v4"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
)

func (a *App) ListSystems(ctx context.Context, _ coreapi.ListSystemsRequestObject) (coreapi.ListSystemsResponseObject, error) {
	list, err := access.Systems(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListSystems200JSONResponse(list), nil
}

func (a *App) GetOtherSystem(ctx context.Context, r coreapi.GetOtherSystemRequestObject) (coreapi.GetOtherSystemResponseObject, error) {
	s, err := access.System(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetOtherSystem200JSONResponse(s), nil
}

func (a *App) SaveOtherSystem(ctx context.Context, r coreapi.SaveOtherSystemRequestObject) (coreapi.SaveOtherSystemResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.access.SaveSystem(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveOtherSystem200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AddSystemKey(ctx context.Context, r coreapi.AddSystemKeyRequestObject) (coreapi.AddSystemKeyResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return access.AddKey(ctx, tx, c, r.Id, r.Key, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddSystemKey200JSONResponse(d), nil
}

func (a *App) StopSystemKey(ctx context.Context, r coreapi.StopSystemKeyRequestObject) (coreapi.StopSystemKeyResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return access.StopKey(ctx, tx, c, r.Id, r.Key)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.StopSystemKey200JSONResponse(d), nil
}

func (a *App) GetSystemAgreement(ctx context.Context, r coreapi.GetSystemAgreementRequestObject) (coreapi.GetSystemAgreementResponseObject, error) {
	may, err := a.access.SystemActions(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	document, err := agreementFor(may, "https://"+visitOf(ctx).host+"/v1")
	if err != nil {
		return nil, err
	}
	return coreapi.GetSystemAgreement200JSONResponse(document), nil
}

const aboutSystems = `The services that this system may use.

* Send the key in every request: ` + "`Authorization: Bearer binas_...`" + `. Without a right key the answer is 401.
* A request that changes something needs the header ` + "`Request-Number`" + `, a UUID of version 7 made before the first try. After a lost answer send the same request with the same number: nothing happens twice.
* What you ask to change waits for a person. The answer is then 202 with the number of the request, and ` + "`GET /requests/{id}`" + ` says what became of it.
* A problem comes as ` + "`application/problem+json`" + ` with a ` + "`code`" + ` that stays the same in later releases. After 429 or 503 wait and send again.
* An amount is text together with its currency, never a JSON number. Dates are YYYY-MM-DD, times are in UTC.
* New fields can come into an answer. Ignore those that you do not know.
`

// agreementFor is the agreement of the core with only what one system may
// use. It comes from the same file that the program checks every request
// against, so the two never differ.
func agreementFor(may func(action.Name) bool, address string) (map[string]any, error) {
	var whole struct {
		OpenAPI string         `yaml:"openapi"`
		Info    map[string]any `yaml:"info"`
		Paths   map[string]map[string]map[string]any
		Parts   map[string]map[string]any `yaml:"components"`
	}
	if err := yaml.Unmarshal(coreapi.Spec, &whole); err != nil {
		return nil, err
	}
	paths := map[string]any{}
	for path, methods := range whole.Paths {
		mine := map[string]any{}
		for method, o := range methods {
			name, _ := o["x-action"].(string)
			_, open := o["security"]
			if open || !may(action.Name(name)) {
				continue
			}
			delete(o, "x-reads")
			mine[method] = o
		}
		if len(mine) > 0 {
			paths[path] = mine
		}
	}
	info := maps.Clone(whole.Info)
	info["description"] = aboutSystems
	return map[string]any{
		"openapi": whole.OpenAPI, "info": info, "servers": []any{map[string]any{"url": address}},
		"security": []any{map[string]any{"key": []any{}}}, "paths": paths, "components": partsOf(paths, whole.Parts),
	}, nil
}

// partsOf gives the shared parts that something points to, with the parts
// that these point to themselves.
func partsOf(from any, all map[string]map[string]any) map[string]any {
	out := map[string]any{"securitySchemes": map[string]any{"key": all["securitySchemes"]["key"]}}
	var follow func(any)
	follow = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				follow(x)
			}
		case map[string]any:
			for name, x := range v {
				text, is := x.(string)
				if name != "$ref" || !is {
					follow(x)
					continue
				}
				kind, part, _ := strings.Cut(strings.TrimPrefix(text, "#/components/"), "/")
				list, known := out[kind].(map[string]any)
				if !known {
					list = map[string]any{}
					out[kind] = list
				}
				if _, done := list[part]; !done {
					list[part] = all[kind][part]
					follow(all[kind][part])
				}
			}
		}
	}
	follow(from)
	return out
}
