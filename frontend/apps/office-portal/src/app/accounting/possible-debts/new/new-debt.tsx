'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { PageHead } from '@binas/ui-web';
import { DebtForm } from '../debt-form';
import { home } from '../possible-debts';

export function NewDebt() {
  const router = useRouter();
  return (
    <>
      <PageHead title="New possible debt" crumb={<Link href={home}>Possible debts</Link>} />
      <DebtForm done={() => router.push(home)} />
    </>
  );
}
