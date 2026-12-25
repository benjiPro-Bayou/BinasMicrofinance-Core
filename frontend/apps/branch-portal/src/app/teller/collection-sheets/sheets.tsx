'use client';

import { useState } from 'react';
import { PageHead, Tabs } from '@binas/ui-web';
import { SheetList } from '@binas/staff-web/collections/sheet';

const home = '/teller/collection-sheets';

/** Cash that loan officers collected outside the office. */
export function Sheets() {
  const [open, setOpen] = useState(0);
  return (
    <>
      <PageHead title="Collection sheets" />
      <p>Count the cash with the loan officer who brings it. All payments of a sheet are booked together.</p>
      <Tabs label="Collection sheets" open={open} onOpen={setOpen} items={[{ name: 'To count', content: <SheetList home={home} state="open" /> }, { name: 'Received', content: <SheetList home={home} state="received" /> }]} />
    </>
  );
}
