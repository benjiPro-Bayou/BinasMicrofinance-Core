'use client';

import { useState } from 'react';
import { Button, PageHead } from '@binas/ui-web';
import { correcting } from '@binas/staff-web/correcting';
import { Can } from '@binas/staff-web/me';
import { useDrawers, useOffice } from '../../../shared/cash/data';
import { DrawerForm } from '../../../shared/cash/drawer-form';
import { Drawers } from '../../../shared/cash/drawer-table';
import { OfficeTools } from '../../../shared/cash/lists';

export function Tellers() {
  const { office, choose } = useOffice();
  const list = useDrawers(office?.id);
  const [fresh, setFresh] = useState(() => correcting()?.action === 'cash.drawer.save');
  return (
    <>
      <PageHead title="Tellers" crumb={office?.name}><Can make="cash.drawer.save"><Button look="main" onClick={() => setFresh(true)}>New drawer</Button></Can></PageHead>
      <OfficeTools office={office} choose={choose} />
      {fresh && office && list.data?.currencies && <DrawerForm key={office.id} office={office.id} currencies={list.data.currencies} cancel={() => setFresh(false)} done={() => { setFresh(false); list.again(); }} />}
      <Drawers from={list} linked />
    </>
  );
}
