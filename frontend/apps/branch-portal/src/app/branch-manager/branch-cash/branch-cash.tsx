'use client';

import { ButtonLink, PageHead } from '@binas/ui-web';
import { useRights } from '@binas/staff-web/me';
import { Loaded } from '@binas/staff-web/parts';
import { useDrawers, useOffice } from '../../../shared/cash/data';
import { Drawers } from '../../../shared/cash/drawer-table';
import { OfficeTools } from '../../../shared/cash/lists';
import { useVault, VaultNow } from '../../../shared/cash/vault-now';

/** The cash of a branch on one page. The supervisor moves it. */
export function BranchCash() {
  const { office, choose } = useOffice();
  const vault = useVault(office?.id);
  const drawers = useDrawers(office?.id);
  const { sees } = useRights();
  return (
    <>
      <PageHead title="Branch cash" crumb={office?.name}><ButtonLink href="/supervisor/cash-book">Cash book</ButtonLink></PageHead>
      <OfficeTools office={office} choose={choose} />
      <Loaded from={vault}>{(v) => <VaultNow vault={v} />}</Loaded>
      {sees('cash.drawer.view') && <><h2>Tellers</h2><Drawers from={drawers} linked /></>}
    </>
  );
}
