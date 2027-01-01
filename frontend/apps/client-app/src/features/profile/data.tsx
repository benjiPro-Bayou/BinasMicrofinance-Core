import React, { useState } from 'react';
import { t } from '@binas/languages';
import { Button, Facts, Field, FormCard, Group, H, Note, P, Row, Screen, Select, Switch, buzz } from '@binas/ui-mobile';
import { newId } from '../../data/id';
import { useMine } from '../../data/mine';
import type { Input, MyData as Data, Permission } from '../../data/server';
import { mine } from '../../data/session';
import { showBanner } from '../../data/store';
import { useGo } from '../../navigation/go';
import { Go, failed, loaded } from '../loaded';
import { dayText, useWork, why } from '../say';
import { fields, until } from '../words';

/** An ID comes with its own name from the country, other papers only with their kind. */
const paperName = (kind: string) => ({ identity: () => t('ID'), photo: () => t('Photo'), signature: () => t('Signature'), address: () => t('Proof of the address'), income: () => t('Proof of income'), other: () => t('Another paper') } as Record<string, () => string>)[kind]?.() ?? kind;
const uses = (): Record<Permission['what'], [string, string]> => ({
  offers: [t('Offers'), t('We may send you messages with offers.')],
  bureau: [t('Credit bureau'), t('We may ask about your loans elsewhere when you want a loan.')],
  partners: [t('Partners'), t('Partners may use your data for their own offers.')],
});

/** What is known about the client, and for what it may be used. */
export function MyData() {
  const go = useGo();
  const data = useMine<Data>('/my-data');
  const [now, setNow] = useState<Partial<Record<Permission['what'], boolean>>>({});
  const give = (what: Permission['what'], given: boolean) => {
    setNow((x) => ({ ...x, [what]: given }));
    mine('PUT', '/my-data/permissions', { what, given }).then(() => data.again()).catch((e) => { setNow((x) => ({ ...x, [what]: !given })); showBanner(t('This was not saved.'), why(e), 'alert-triangle'); });
  };
  return (
    <Screen title={t('My data')} onBack={go.back}>
      {loaded(data, (d) => (
        <>
          <Facts rows={([
            [t('Name'), d.name], [t('Name in your language'), d.local_name], [t('Client number'), d.number], [t('Born on'), d.born_on && dayText(d.born_on)], [t('Mobile number'), d.mobile], [t('Email'), d.email ?? t('None')], [t('Address'), d.address ?? t('None')], [t('Work'), d.work], [t('Branch'), d.branch], [t('Looked after by'), d.officer],
          ] as [string, string | undefined][]).filter((x): x is [string, string] => !!x[1])} />
          {d.papers.length ? <><H>{t('Papers')}</H><Group>{d.papers.map((p, n) => <Row key={n} icon="file-text" title={paperName(p.kind)} sub={[p.number, p.valid_until ? until(p.valid_until) : ''].filter(Boolean).join(', ')} />)}</Group></> : null}
          <Button kind="plain" icon="pencil" label={t('Something is wrong')} onPress={() => go.to('DataWrong')} />
          <H>{t('What you allow')}</H>
          <Group>{d.permissions.map((p) => { const [title, sub] = uses()[p.what]; return <Row key={p.what} title={title} sub={sub} right={<Switch label={title} value={now[p.what] ?? p.given} onChange={(on) => give(p.what, on)} />} />; })}</Group>
          <P>{t('You can take a yes back at any time. It counts at once. For your accounts themselves and for the law we keep what we must.')}</P>
        </>
      ))}
    </Screen>
  );
}

export function DataWrong() {
  const go = useGo();
  const [id] = useState(newId);
  const [what, setWhat] = useState(fields()[0]!.id);
  const [note, setNote] = useState('');
  const w = useWork();
  const phone = what === 'mobile';
  return (
    <Screen title={t('Something is wrong')} onBack={go.back}>
      <FormCard>
        <Select need label={t('What is wrong')} value={what} options={fields()} onChange={setWhat} />
        {phone ? null : <Field need label={t('How is it right?')} value={note} onChange={setNote} lines={3} max={500} />}
      </FormCard>
      {phone
        ? <><Note kind="warn">{t('A new mobile number is changed only at a branch, with your ID. So nobody else can take your account.')}</Note><Button icon="map-pin" label={t('See the branches')} onPress={() => go.to('Branches')} /></>
        : <><P>{t('A person at your branch looks at it. Bring the paper when your name or your ID changed.')}</P>{failed(w.error)}<Go label={t('Send')} busy={w.busy} off={!note.trim()} onPress={() => w.run(async () => { await mine('POST', '/requests', { id, what: 'data', details: { field: what, note: note.trim() } } satisfies Input['request']); buzz('success'); go.swap('RequestPage', { id }); })} /></>}
    </Screen>
  );
}
