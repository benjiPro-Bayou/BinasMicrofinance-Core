'use client';

import type { ReactNode } from 'react';
import { Card, Chip, Details, Note } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { signersOf, signings, statuses, sum } from '@binas/staff-web/accounts/words';
import { FileList, Picture } from '@binas/staff-web/clients/files';
import { Says } from '@binas/staff-web/limits/answer';
import { fullDay } from '@binas/staff-web/parts';
import type { Served, usePossible } from './data';

type Paper = Schemas['ClientPaper'];

/** The account and the person at the counter: the photo and the signature to compare, and the ID papers. */
export function WhoIsThis({ of }: { of: Served }) {
  const { account: a, elsewhere, papers, child } = of;
  const [state, tone] = statuses[a.status];
  const names = new Map([a.client, ...of.people.map((p) => p.client)].map((c) => [c.id, c.name]));
  const signs = signersOf(of);
  return (
    <Card title={a.client.name} right={<Chip tone={tone}>{state}</Chip>}>
      {elsewhere && <Note tone="wait">This is a client of {a.office.name}. Here the client can take out only a limited amount in a day.</Note>}
      {a.blocked && <Note tone="bad">Something blocks this account. The back office knows why.</Note>}
      <Details items={[
        ['Account', <span key="n" className="num">{a.number}</span>], ['Product', a.product.name], ['Balance', <span key="b" className="num">{sum(a.currency, a.balance)}</span>],
        ['Free to use', <span key="f" className="num">{sum(a.currency, a.available)}</span>], ['Phone', of.mobile || 'None'],
        ...(child ? [['For the child', child.name] as [string, string]] : []),
        ...(signs.length > 1 ? [['Who signs', `${signings[of.signing]}${of.all_above ? `, all above ${amount(of.all_above)}` : ''}`] as [string, string]] : []),
      ]} />
      {papers.map((p) => <Papers key={p.client} account={a.id} name={papers.length > 1 ? names.get(p.client) : undefined} items={p.items} />)}
    </Card>
  );
}

function Papers({ account, name, items }: { account: string; name?: string; items: Paper[] }) {
  const from = { counter: account };
  const show = (kind: Paper['kind'], title: string) => {
    const file = items.find((p) => p.kind === kind)?.files[0];
    return <figure>{file && file.type !== 'application/pdf' ? <Picture from={from} file={file} alt={`${title}${name ? ` of ${name}` : ''}`} /> : <span className="picture empty">None yet</span>}<figcaption>{title}</figcaption></figure>;
  };
  const ids = items.filter((p) => p.kind === 'identity');
  return (
    <div className="stack">
      {name && <h3>{name}</h3>}
      <div className="row pictures">
        {show('photo', 'Photo')}
        {show('signature', 'Signature')}
        <div className="stack">
          {ids.length === 0 && <Note tone="wait">There is no ID paper of this client yet.</Note>}
          {ids.map((p) => (
            <div key={p.id}>
              <strong>{p.type}{p.number && <>, <span className="num">{p.number}</span></>}</strong>
              {p.valid_until && <p className="soft">Valid until {fullDay(p.valid_until)}</p>}
              <FileList from={from} files={p.files} />
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}

/** What can go out here now. */
export function Room({ of: { data, asked }, cash, currency }: { of: ReturnType<typeof usePossible>; cash?: boolean; currency: string }) {
  if (!data) return null;
  const facts: [string, ReactNode][] = [
    ...(cash ? [['Left today without a second person', sum(currency, data.alone_left)] as [string, string]] : []),
    ...(data.elsewhere_left !== undefined ? [['Left today for clients of other branches', sum(currency, data.elsewhere_left)] as [string, string]] : []),
    ...(data.drawer !== undefined ? [['In your drawer', sum(currency, data.drawer)] as [string, string]] : []),
  ];
  return (
    <Card title="Possible now">
      <Says of={data.limits} asked={asked} />
      {facts.length > 0 && <Details items={facts} />}
    </Card>
  );
}
