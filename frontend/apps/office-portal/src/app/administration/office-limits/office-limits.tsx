'use client';

import { useState } from 'react';
import { Button, ButtonLink, Figures, Note, PageHead, Tabs } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useLoad } from '@binas/staff-web/data';
import { TryLimits } from '@binas/staff-web/limits/answer';
import { ExceptionForm, National, SpecialForm, useClientLevels } from '@binas/staff-web/limits/forms';
import { Exceptions, OfficeLimits, SpecialLimits, StoppedPayments } from '@binas/staff-web/limits/lists';
import { Can, useRights } from '@binas/staff-web/me';

const at = '/administration/office-limits';

export function OfficeLimitsPage() {
  const { sees } = useRights();
  const numbers = useLoad('limit numbers', (signal) => core.GET('/office-limits/numbers', { signal }));
  const n = numbers.data;
  const tabs = [
    { name: 'Limits', content: <OfficeLimits open={(l) => `${at}/${l.id}`} /> },
    ...(sees('limits.national.view') ? [{ name: 'National Bank', content: <National /> }] : []),
    ...(sees('limits.special.view') ? [{ name: 'Special limits', content: <Special /> }] : []),
    ...(sees('limits.exception.view') ? [{ name: 'Exceptions', content: <Except /> }] : []),
    { name: 'Try an amount', content: <Try /> },
    { name: 'Stopped', content: <StoppedPayments /> },
  ];
  const [tab, setTab] = useState(() => (corrected('limits.national.save') ? Math.max(0, tabs.findIndex((t) => t.name === 'National Bank')) : 0));
  return (
    <>
      <PageHead title="Office limits"><Can make="limits.limit.save"><ButtonLink look="main" href={`${at}/new`}>New limit</ButtonLink></Can></PageHead>
      <Figures items={[
        { name: 'Active limits', value: n ? String(n.limits) : '', note: n && `In ${n.offices} offices` }, { name: 'Special limits', value: n ? String(n.special) : '', note: 'With a permit of the National Bank' },
        { name: 'Client blocks', value: n ? String(n.blocks) : '', note: 'Active now', href: '/administration/client-blocks' }, { name: 'Stopped today', value: n ? String(n.stopped_today) : '', note: 'By a limit or a block' },
      ]} />
      <Tabs label="Office limits" items={tabs} open={tab} onOpen={setTab} />
    </>
  );
}

function Special() {
  const [ask, setAsk] = useState(false);
  if (ask) return <SpecialForm close={() => setAsk(false)} done={() => setAsk(false)} />;
  return (
    <>
      <Can make="limits.special.save"><div className="row"><Button look="main" onClick={() => setAsk(true)}>Ask for a special limit</Button></div></Can>
      <SpecialLimits />
    </>
  );
}

function Except() {
  const [ask, setAsk] = useState(false);
  if (ask) return <ExceptionForm close={() => setAsk(false)} done={() => setAsk(false)} />;
  return (
    <>
      <Can make="limits.exception.save"><div className="row"><Button look="main" onClick={() => setAsk(true)}>Ask for an exception</Button></div></Can>
      <Exceptions />
    </>
  );
}

function Try() {
  const levels = useClientLevels();
  return (
    <>
      <Note>For a client who is made up. The limits that count at this moment answer, and nothing is paid.</Note>
      <TryLimits levels={levels} />
    </>
  );
}
