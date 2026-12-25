'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { PageHead } from '@binas/ui-web';
import { OfficeLimitForm } from '@binas/staff-web/limits/forms';

const home = '/administration/office-limits';

export function NewLimit() {
  const router = useRouter();
  const back = () => router.push(home);
  return (
    <>
      <PageHead title="New limit" crumb={<Link href={home}>Office limits</Link>} />
      <OfficeLimitForm close={back} done={back} />
    </>
  );
}
