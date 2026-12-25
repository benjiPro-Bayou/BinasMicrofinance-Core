export { guard as proxy } from '@binas/staff-web/guard';

// The first page has no path of its own, so the pattern alone leaves it out.
export const config = { matcher: ['/', '/((?!_next/static|health).*)'] };
