import createClient, { type ClientOptions } from "openapi-fetch";
import type { components, paths } from "./core.gen";

export { newRequestNumber } from "./request-number";
export type Schemas = components["schemas"];

/** Talks to the core program with the types of contracts/api/core.yaml. */
export function coreClient(options: ClientOptions) {
  return createClient<paths>({ baseUrl: "/v1", credentials: "same-origin", ...options });
}
