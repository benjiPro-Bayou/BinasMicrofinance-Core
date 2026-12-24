import type { ReactNode } from 'react';
import { connection } from 'next/server';
import '@binas/ui-web/styles.css';
import { environment } from './environment';
import { Frame } from './frame';
import type { PortalId } from './menus';

/** The page around every page of a staff portal. */
export async function StaffLayout({ portal, children }: { portal: PortalId; children: ReactNode }) {
  await connection(); // every answer has its own number for scripts, so no page is made in advance
  return (
    <html lang="en">
      <body><Frame portal={portal} environment={environment()}>{children}</Frame></body>
    </html>
  );
}
