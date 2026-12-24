'use client';

import { useMemo, useState } from 'react';
import { Button, Card, Chip, Details, Note, SearchBox, Table, Tools } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../../core';
import { servicesOf, type Agreement, type Field, type Service } from '../../../../../shared/agreement';
import { useLoad } from '../../../../../shared/data';
import { Loaded } from '../../../../../shared/parts';

/** What the roles of a system allow today, from the same agreement that the core checks every request against. */
export function Services({ system: s }: { system: Schemas['OtherSystemFull'] }) {
  const got = useLoad(`services ${s.id} ${s.version}`, (signal) => core.GET('/systems/{id}/agreement', { params: { path: { id: s.id } }, signal }));
  return <Loaded from={got}>{(a) => <List system={s} agreement={a as Agreement} />}</Loaded>;
}

function List({ system: s, agreement }: { system: Schemas['OtherSystemFull']; agreement: Agreement }) {
  const all = useMemo(() => servicesOf(agreement), [agreement]);
  const [text, setText] = useState('');
  const [open, setOpen] = useState<Service>();
  const words = text.toLowerCase().split(/\s+/).filter(Boolean);
  const found = all.filter((x) => words.every((w) => `${x.name} ${x.method} ${x.path}`.toLowerCase().includes(w)));
  if (open) return <One of={open} base={agreement.servers[0]?.url ?? ''} close={() => setOpen(undefined)} />;
  return (
    <>
      <Note>These are the services that {s.name} can use today. When its roles change, this list changes. Give the file to those who write the other system: common tools read it.</Note>
      <div className="row"><a className="button" download={`${s.username}.json`} href={`/v1/systems/${s.id}/agreement`}>Download as OpenAPI file</a></div>
      <Tools><SearchBox label="Service or address" value={text} onChange={setText} /></Tools>
      <Table label="Services" rows={found} rowKey={(x) => x.id} empty={all.length ? 'No service fits this search.' : 'Give the system a role first.'} columns={[
        { name: 'Service', cell: (x) => <button type="button" className="text-button" onClick={() => setOpen(x)}>{x.name}</button> },
        { name: 'Request', cell: (x) => <code>{x.method} {x.path}</code> },
        { name: 'What it does', cell: (x) => <Does of={x} /> },
      ]} />
    </>
  );
}

const Does = ({ of: x }: { of: Service }) => (x.waits ? <Chip tone="wait">Waits for a person</Chip> : x.changes ? <Chip tone="bad">Changes at once</Chip> : <Chip tone="off">Reads</Chip>);

function One({ of: x, base, close }: { of: Service; base: string; close: () => void }) {
  const example = [
    `curl ${x.method === 'GET' ? '' : `-X ${x.method} `}'${base}${x.path}'`, "-H 'Authorization: Bearer binas_...'",
    ...(x.changes ? ["-H 'Request-Number: <new UUID of version 7>'"] : []), ...(x.sends.length ? ["-H 'Content-Type: application/json' -d @content.json"] : []),
  ].join(' \\\n  ');
  const table = (name: string, fields: Field[]) => fields.length > 0 && (
    <>
      <h2>{name}</h2>
      <Table label={name} rows={fields} rowKey={(f) => f.name} columns={[
        { name: 'Name', cell: (f) => <code>{f.name}</code> }, { name: 'Kind', cell: (f) => f.kind }, { name: 'Always', cell: (f) => (f.needed ? 'Yes' : 'No') }, { name: 'About', cell: (f) => f.note },
      ]} />
    </>
  );
  return (
    <>
      <div className="row"><Button onClick={close}>All services</Button></div>
      <Card title={x.name}>
        {x.note && <p>{x.note}</p>}
        <Details items={[['Request', `${x.method} ${x.path}`], ['What it does', x.waits ? 'The answer is 202, and it waits for a person' : x.changes ? 'Changes at once' : 'Reads'], ['Name in the file', x.id]]} />
        <pre className="query">{example}</pre>
      </Card>
      {table('In the request', x.address)}
      {table('Content to send', x.sends)}
      {table('Answer', x.gives)}
    </>
  );
}
