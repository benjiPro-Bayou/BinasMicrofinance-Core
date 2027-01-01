import { join } from 'node:path';
import type { NextConfig } from 'next';

// Online banking stands beside the program for clients, never beside the
// portals of the staff: its pages are under /online and ask under /app.
const config: NextConfig = {
  basePath: '/online',
  output: 'standalone',
  outputFileTracingRoot: join(import.meta.dirname, '../..'),
  poweredByHeader: false,
  transpilePackages: ['@binas/client-parts', '@binas/format', '@binas/languages', '@binas/ui-web'],
  // For "npm run dev"; in Docker the entry does this.
  rewrites: async () => process.env.BINAS_CLIENT ? [{ source: '/app/:path*', destination: `${process.env.BINAS_CLIENT}/app/:path*`, basePath: false }] : [],
};
export default config;
