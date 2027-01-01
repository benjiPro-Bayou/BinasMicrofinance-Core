'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Chip, Confirm, Figures, Note, PageHead, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullTime, Went } from '@binas/staff-web/parts';
import { places, stateOf } from './steps';

type Step = Schemas['SetupStep'];
const right = 'setup.step.save';

export function SetupWizard() {
  const setup = useLoad('setup', (signal) => core.GET('/setup', { signal }));
  const { makes, sees } = useRights();
  const saving = useSaving(right);
  const [asked, setAsked] = useState<Step>();
  const steps = setup.data?.steps;
  const next = steps?.find((s) => s.step === setup.data?.next);
  // Steps that wait for a later stage hold nobody up.
  const open = steps?.filter((s) => s.state !== 'done' && s.state !== 'later').length;

  function answer(s: Step) {
    const body = { version: s.version, confirmed: !s.confirmed_at };
    void saving.save([s.step, body], (header) => core.PUT('/setup/{step}', { params: { path: { step: s.step }, header }, body })).then(() => { setAsked(undefined); setup.again(); });
  }
  return (
    <>
      <PageHead title="Setup wizard" crumb="System" />
      <p>Work through the steps in order. You can stop and return at any time: what is there and what is missing is read again each time.</p>
      <Figures items={[
        { name: 'Done', value: steps ? `${setup.data!.done} of ${steps.length}` : '…', note: open === 0 ? 'Nothing is left to do now' : undefined },
        next ? { name: 'Next step', value: next.text, note: next.area, href: `#${next.step}` } : { name: 'Next step', value: steps ? 'None' : '…', note: steps && open ? 'The rest waits for approval' : undefined },
      ]} />
      <Went saving={saving} />
      <Table label="Steps" rows={steps} rowKey={(s) => s.step} problem={setup.problem?.text} columns={[
        { name: 'Step', cell: (s) => (
          <div id={s.step}>
            <strong>{steps!.indexOf(s) + 1}. {s.text}</strong>
            <br /><span className="soft">{s.found}</span>
            {s.missing.length > 0 && <ul className="missing">{s.missing.map((text) => <li key={text}>{text}</li>)}</ul>}
            {s.later && <><br /><span className="soft">Comes with {s.later}, in a later stage.</span></>}
            {s.state === 'done' && s.look && s.confirmed_at && <><br /><span className="soft">{s.confirmed_by} said on {fullTime(s.confirmed_at)} that this is right.</span></>}
          </div>
        ) },
        { name: 'Area', cell: (s) => s.area },
        { name: 'Status', cell: (s) => <Chip tone={stateOf(s)[1]}>{stateOf(s)[0]}</Chip> },
        { name: '', cell: (s) => {
          const place = places[s.step];
          return (
            <div className="row">
              {place && sees(place[1]) && <Link href={place[0]} aria-label={`Open: ${s.text}`}>Open</Link>}
              {s.waits && <Link href={`/administration/to-check/${s.waits.request_id}`} aria-label={`Request ${s.waits.number}: ${s.text}`}>Request {s.waits.number}</Link>}
              {makes(right) && !s.waits && s.look && (s.state === 'to_confirm' || s.state === 'done') && (
                <button type="button" className="text-button" aria-label={`${s.state === 'done' ? 'Take back' : 'Confirm'}: ${s.text}`} onClick={() => setAsked(s)}>{s.state === 'done' ? 'Take back' : 'Confirm'}</button>
              )}
            </div>
          );
        } },
      ]} />
      <Note>A new institution begins with sample values. “Confirm” says that two people looked at them and found them right. The other steps are completed by themselves as soon as nothing is missing.</Note>
      <Confirm open={asked !== undefined} title={asked?.confirmed_at ? 'Take this answer back?' : 'Is this right?'} action="Send for approval" busy={saving.busy} onClose={() => setAsked(undefined)} onConfirm={() => answer(asked!)}>
        <p><strong>{asked?.text}</strong></p>
        <p>{asked?.confirmed_at ? 'It is shown as open until somebody confirms it again. Nothing else changes.' : asked?.question}</p>
        {!asked?.confirmed_at && <p className="soft">{asked?.found}</p>}
      </Confirm>
    </>
  );
}
