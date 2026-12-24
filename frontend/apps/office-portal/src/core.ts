import { coreClient } from '@binas/api-client';

/** The core answers under the same address as the portal, so the sign in cookie goes with every request and no other site can use it. */
export const core = coreClient({});

/** Happens when the core says that nobody is signed in any more. */
export const signedOut = 'binas-signed-out';
/** Happens when there is a new notification. */
export const newNotice = 'binas-new-notice';

core.use({
  onResponse({ response }) {
    if (response.status === 401) dispatchEvent(new Event(signedOut));
  },
});
