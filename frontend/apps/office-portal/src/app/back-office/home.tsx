'use client';

import { ButtonLink } from '@binas/ui-web';
import { useRights } from '@binas/staff-web/me';
import { Dashboard } from '@binas/staff-web/reports';
import { ClientFigures } from '../../shared/clients/figures';

export function Home() {
  const { makes, sees } = useRights();
  return (
    <Dashboard title="Back office" fits={(r) => r.area !== 'accounting'} actions={makes('clients.client.register') && <ButtonLink look="main" href="/back-office/clients/new">New client</ButtonLink>}>
      {sees('clients.client.view') && <ClientFigures />}
    </Dashboard>
  );
}
