'use client';

import { useRouter } from 'next/navigation';
import { useEffect } from 'react';
import { Card, startOf } from '@binas/ui-web';
import { lastWork, usePortal } from '../portal';

/** The start of a portal: the kind of work this browser had open last, if this person has it, or else the first one. */
export function Start() {
  const { id, menus } = usePortal();
  const router = useRouter();
  const work = menus.find((w) => w.id === lastWork(id)) ?? menus[0];
  const first = work && startOf(work);
  useEffect(() => { if (first) router.replace(first); }, [first, router]);
  return <Card><span className="loading-line" /><span className="loading-line" /></Card>;
}
