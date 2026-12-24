import type { Metadata, Viewport } from 'next';
import type { ReactNode } from 'react';
import { StaffLayout } from '@binas/staff-web/layout';

export const metadata: Metadata = { title: { default: 'Office portal', template: '%s, Office portal' }, robots: 'noindex' };
export const viewport: Viewport = { width: 'device-width', initialScale: 1 };

export default function Layout({ children }: { children: ReactNode }) {
  return <StaffLayout portal="office">{children}</StaffLayout>;
}
