'use client';

import { useState } from 'react';
import { ButtonLink, CheckField, PageHead, SelectField, Tools } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { SheetList, sheetStates } from '@binas/staff-web/collections/sheet';
import { useRights } from '@binas/staff-web/me';

export const home = '/back-office/collection-sheets';
type State = Schemas['CollectionState'];

export function CollectionSheets() {
  const [state, setState] = useState<State | ''>('');
  const [mine, setMine] = useState(false);
  const { makes } = useRights();
  return (
    <>
      <PageHead title="Collection sheets" crumb="Groups">{makes('collections.sheet.save') && <ButtonLink look="main" href={`${home}/new`}>New sheet</ButtonLink>}</PageHead>
      <Tools>
        <SelectField hideLabel label="State" value={state} onChange={(e) => setState(e.target.value as State | '')} options={[{ value: '', name: 'All sheets' }, ...Object.entries(sheetStates).map(([value, [name]]) => ({ value, name }))]} />
        <CheckField label="Only mine" checked={mine} onChange={(e) => setMine(e.target.checked)} />
      </Tools>
      <SheetList home={home} state={state || undefined} mine={mine} />
      <p className="soft">A sheet is only a list. The money is booked when a teller has counted the cash.</p>
    </>
  );
}
