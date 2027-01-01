'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button, Note } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { problemOf, type Problem } from '@binas/staff-web/problems';

/** Takes the file of today from the server of a partner. It goes the way of an uploaded file. */
export function FetchFile({ partner, kind, name }: { partner: string; kind: Schemas['PartnerFileKind']; name: string }) {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<Problem>();
  const fetch = async () => {
    setBusy(true);
    setProblem(undefined);
    try {
      const { data, error } = await core.POST('/partners/{id}/files/{kind}', { params: { path: { id: partner, kind } } });
      if (data) return router.push(`/administration/all-organization/bulk-import/files/${data.id}`);
      setProblem(problemOf(error));
    } catch { setProblem(problemOf({})); }
    setBusy(false);
  };
  return (
    <>
      <Button disabled={busy} aria-label={`Fetch the file of today: ${name}`} onClick={() => void fetch()}>{busy ? 'Fetching' : 'Fetch the file of today'}</Button>
      {problem && <Note tone="bad">{problem.text}</Note>}
    </>
  );
}
