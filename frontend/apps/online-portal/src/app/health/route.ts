/** For the entry and the release: this server is ready. */
export const dynamic = 'force-dynamic';

export const GET = () => Response.json({ ready: true, release: process.env.BINAS_RELEASE ?? 'development' });
