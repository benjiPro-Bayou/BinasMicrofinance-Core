/** Only a page of this portal: a false address must not lead somewhere else after the sign in. */
export const samePortal = (to: unknown) => (typeof to === 'string' && /^\/[a-z][a-z0-9/_-]*$/i.test(to) && !to.startsWith('/sign-in') ? to : '/');
