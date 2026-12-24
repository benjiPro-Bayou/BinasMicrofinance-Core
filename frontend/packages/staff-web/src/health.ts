import { environment } from './environment';

/** For the entry and the release: this server is ready. */

export function GET() {
  environment(); // a wrong setting must stop a release
  return Response.json({ ready: true, release: process.env.BINAS_RELEASE ?? 'development' });
}
