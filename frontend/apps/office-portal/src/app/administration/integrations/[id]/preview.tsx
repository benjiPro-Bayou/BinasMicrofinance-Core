'use client';

import { useState } from 'react';
import { Button, Fields, Note, SelectField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { problemOf } from '@binas/staff-web/problems';
import { services, type Service, type Settings } from '../words';

/** The message as the partner would get it, with invented names and hidden keys. Nothing is sent. */
export function Preview({ id, settings }: { id: string; settings: Settings }) {
  const [chosen, setChosen] = useState<Service['service']>();
  const [seen, setSeen] = useState<Schemas['PartnerPreview']>();
  const [problem, setProblem] = useState<string>();
  const service = settings.services.find((s) => s.service === chosen)?.service ?? settings.services[0]!.service;
  async function look() {
    let answer: { data?: Schemas['PartnerPreview']; error?: unknown };
    try { answer = await core.POST('/partners/{id}/message', { params: { path: { id } }, body: { service, settings } }); } catch { answer = { error: {} }; }
    setSeen(answer.data);
    setProblem(answer.data ? undefined : problemOf(answer.error).text);
  }
  return (
    <section aria-label="The finished message">
      <h3>The finished message</h3>
      <Fields><SelectField label="Show the message of" value={service} onChange={(e) => { setChosen(e.target.value as typeof service); setSeen(undefined); }} options={settings.services.map((s) => ({ value: s.service, name: services[s.service] }))} /></Fields>
      <div className="row"><Button onClick={look}>Show the message</Button></div>
      {problem && <Note tone="bad">{problem}</Note>}
      {seen && <><pre className="query" tabIndex={0}>{seen.head}{seen.body && `\n\n${seen.body}`}</pre><p className="soft">Names and numbers are invented, and passwords are hidden. Nothing was sent.</p></>}
    </section>
  );
}
