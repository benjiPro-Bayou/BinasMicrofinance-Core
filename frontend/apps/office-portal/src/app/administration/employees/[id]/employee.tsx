'use client';

import { PageHead, Tabs } from '@binas/ui-web';
import { core } from '../../../../core';
import { useLoad } from '../../../../shared/data';
import { Loaded } from '../../../../shared/parts';
import { ExtraFields } from '../../../../shared/settings/extra';
import { StaffForm } from '../staff-form';

export function Employee({ id }: { id: string }) {
  const employee = useLoad(id, (signal) => core.GET('/employees/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={employee}>
      {(e) => (
        <>
          <PageHead title={`${e.first_name} ${e.last_name}`} crumb="Employees" />
          <Tabs label="Employee" items={[
            { name: 'General', content: <StaffForm key={e.version} id={id} employee={e} done={employee.again} /> },
            { name: 'Extra fields', content: <ExtraFields of="employees" id={id} /> },
          ]} />
        </>
      )}
    </Loaded>
  );
}
