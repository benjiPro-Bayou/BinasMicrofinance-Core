package door

import (
	"context"

	"binascore.local/backend/gen/clientapi"
)

func (d *Door) ListMiniApps(ctx context.Context, r clientapi.ListMiniAppsRequestObject) (clientapi.ListMiniAppsResponseObject, error) {
	out, err := page[clientapi.MiniApps](ctx, d, "/mini-apps", map[string]any{"language": r.Params.Language})
	return clientapi.ListMiniApps200JSONResponse(out), err
}

func (d *Door) OpenMiniApp(ctx context.Context, r clientapi.OpenMiniAppRequestObject) (clientapi.OpenMiniAppResponseObject, error) {
	out, err := page[clientapi.MiniAppOpened](ctx, d, "/mini-apps/open", map[string]any{"id": r.Id, "language": r.Body.Language, "shares": r.Body.Shares})
	return clientapi.OpenMiniApp200JSONResponse(out), err
}

func (d *Door) ShareWithMiniApp(ctx context.Context, r clientapi.ShareWithMiniAppRequestObject) (clientapi.ShareWithMiniAppResponseObject, error) {
	out, err := page[clientapi.Done](ctx, d, "/mini-apps/shares", map[string]any{"id": r.Id, "shares": r.Body.Shares})
	return clientapi.ShareWithMiniApp200JSONResponse(out), err
}
