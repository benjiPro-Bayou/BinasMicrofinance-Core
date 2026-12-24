import { coreClient } from '@binas/api-client';

/** The core answers under the same address as the portal, so the sign in cookie goes with every request and no other site can use it. */
export const core = coreClient({});
