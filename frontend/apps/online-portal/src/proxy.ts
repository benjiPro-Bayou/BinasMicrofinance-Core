import type { NextRequest } from 'next/server';
import { guard } from '@binas/ui-web/guard';

// A mini app is a page of another company in a frame. It cannot look at ours.
const frames = `https:${process.env.BINAS_ENVIRONMENT === 'test' ? ' http:' : ''}`;
export const proxy = (request: NextRequest) => guard(request, frames);

// The first page has no path of its own, so the pattern alone leaves it out.
export const config = { matcher: ['/', '/((?!_next/static|health).*)'] };
