import type { Metadata, Viewport } from 'next';
import type { ReactNode } from 'react';
import { StaffLayout } from '@binas/staff-web/layout';

export const metadata: Metadata = { title: { default: 'Branch portal', template: '%s, Branch portal' }, robots: 'noindex' };
export const viewport: Viewport = { width: 'device-width', initialScale: 1 };

export default function Layout({ children }: { children: ReactNode }) {
  return <StaffLayout portal="branch">{children}</StaffLayout>;
}
