'use client';

import { Button, Note, PageHead } from '@binas/ui-web';

export default function Failed({ reset }: { error: Error; reset: () => void }) {
  return (
    <>
      <PageHead title="Something went wrong" />
      <Note tone="bad">This page could not be shown. What you saved before is safe.</Note>
      <div className="row"><Button look="main" onClick={reset}>Try again</Button></div>
    </>
  );
}
