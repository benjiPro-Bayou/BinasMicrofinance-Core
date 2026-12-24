'use client';

import { PageHead } from '@binas/ui-web';
import { core } from '../../../../core';
import { useLoad } from '../../../../shared/data';
import { Loaded } from '../../../../shared/parts';
import { StaffForm } from '../staff-form';

export function Employee({ id }: { id: string }) {
  const employee = useLoad(id, (signal) => core.GET('/employees/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={employee}>
      {(e) => (
        <>
          <PageHead title={`${e.first_name} ${e.last_name}`} crumb="Employees" />
          <StaffForm key={e.version} id={id} employee={e} done={employee.again} />
        </>
      )}
    </Loaded>
  );
}
