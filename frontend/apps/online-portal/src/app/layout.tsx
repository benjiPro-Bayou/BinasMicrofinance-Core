import type { Metadata, Viewport } from 'next';
import type { ReactNode } from 'react';
import { connection } from 'next/server';
import '@binas/ui-web/styles.css';
import './online.css';

export const metadata: Metadata = { title: 'Online banking', robots: 'noindex' };
export const viewport: Viewport = { width: 'device-width', initialScale: 1 };

export default async function Layout({ children }: { children: ReactNode }) {
  await connection(); // every answer has its own number for scripts, so no page is made in advance
  return <html lang="en" suppressHydrationWarning><body>{children}</body></html>;
}
