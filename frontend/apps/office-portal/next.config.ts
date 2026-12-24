import { join } from 'node:path';
import type { NextConfig } from 'next';

// The staff portals share one address, so staff sign in once: this one is
// under /office, the branch portal under /branch and the core under /v1.
const config: NextConfig = {
  basePath: '/office',
  output: 'standalone',
  outputFileTracingRoot: join(import.meta.dirname, '../..'),
  poweredByHeader: false,
  transpilePackages: ['@binas/api-client', '@binas/format', '@binas/staff-web', '@binas/ui-web'],
  // For "npm run dev" and the browser tests; in Docker the entry does this.
  rewrites: async () => process.env.BINAS_CORE ? [{ source: '/v1/:path*', destination: `${process.env.BINAS_CORE}/v1/:path*`, basePath: false }] : [],
};
export default config;
