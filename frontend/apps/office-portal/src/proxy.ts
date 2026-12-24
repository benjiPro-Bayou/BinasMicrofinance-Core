import { NextResponse, type NextRequest } from 'next/server';

/** Only our own scripts run. A script that somebody slips into a page has no number of this answer and is refused by the browser. */
export function proxy(request: NextRequest) {
  const number = btoa(crypto.randomUUID());
  const dev = process.env.NODE_ENV === 'development';
  const policy = [
    "default-src 'self'",
    `script-src 'self' 'nonce-${number}' 'strict-dynamic'${dev ? " 'unsafe-eval'" : ''}`,
    `style-src 'self' ${dev ? "'unsafe-inline'" : `'nonce-${number}'`}`,
    "style-src-attr 'unsafe-inline'",
    "img-src 'self' data: blob:",
    "object-src 'none'",
    "base-uri 'none'",
    "form-action 'self'",
    "frame-ancestors 'none'",
  ].join('; ');
  const headers = new Headers(request.headers);
  headers.set('Content-Security-Policy', policy);
  const answer = NextResponse.next({ request: { headers } });
  answer.headers.set('Content-Security-Policy', policy);
  answer.headers.set('X-Content-Type-Options', 'nosniff');
  answer.headers.set('Referrer-Policy', 'same-origin');
  answer.headers.set('Permissions-Policy', 'camera=(), microphone=(), geolocation=()');
  // A page can show personal data, so no shared computer keeps a copy.
  answer.headers.set('Cache-Control', 'no-store');
  return answer;
}

export const config = { matcher: '/((?!_next/static|health).*)' };
