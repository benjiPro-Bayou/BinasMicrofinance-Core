'use client';

import { useRouter } from 'next/navigation';
import { useEffect } from 'react';
import { Card } from '@binas/ui-web';
import { lastWork, usePortal } from '../portal';

/** The start of a portal: the kind of work this browser had open last, if this person has it, or else the first one. */
export function Start() {
  const { id, menus } = usePortal();
  const router = useRouter();
  const first = (menus.find((w) => w.id === lastWork(id)) ?? menus[0])?.sections[0]?.pages[0]?.path;
  useEffect(() => { if (first) router.replace(first); }, [first, router]);
  return <Card><span className="loading-line" /><span className="loading-line" /></Card>;
}
