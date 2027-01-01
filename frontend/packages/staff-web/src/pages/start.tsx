'use client';

import { useRouter } from 'next/navigation';
import { useEffect } from 'react';
import { Card, ownWork, startOf } from '@binas/ui-web';
import { useRights } from '../me';
import { lastWork, usePortal } from '../portal';

/** The start of a portal: the kind of work this browser had open last, if this person has it. Or else the one that this person does, and not only looks at. */
export function Start() {
  const { id, menus } = usePortal();
  const router = useRouter();
  const { sees, makes } = useRights();
  const work = menus.find((w) => w.id === lastWork(id)) ?? ownWork(menus, makes, sees);
  const first = work && startOf(work);
  useEffect(() => { if (first) router.replace(first); }, [first, router]);
  return <Card><span className="loading-line" /><span className="loading-line" /></Card>;
}
