import React, { useEffect, useState } from 'react';
import { View } from 'react-native';
import { typedMoney } from '@binas/format';
import { t } from '@binas/languages';
import { Button, Buttons, Card, Facts, Field, FormCard, Group, H, Note, P, PhotoBox, Row, Screen, Search, Select, StepPills } from '@binas/ui-mobile';
import type { Plain } from '../data/merge';
import { add } from '../data/queue';
import { MY_CLIENTS, paths, today, useRead, type Kept } from '../data/reads';
import { asks } from '../data/session';
import type { S } from '../data/server';
import { useStore } from '../data/store';
import * as vault from '../data/vault';
import { useGo, useParams } from '../navigation/go';
import { Connection, EntryRow, Go, Parts, failed, loaded, useForm, useMine } from './parts';
import { takePhoto } from './photo';
import { SignBox } from './sign';
import { amountText, dayText, isZero, momentText, newId, plainAmount, useWork } from './say';

export const isDay = (s: string) => /^\d{4}-\d\d-\d\d$/.test(s) && !Number.isNaN(Date.parse(s));
export const DayField = ({ label, value, onChange, need, tried }: { label: string; value: string; onChange: (v: string) => void; need?: boolean; tried?: boolean }) => (
  <Field need={need} label={label} value={value} onChange={(v) => { const d = v.replace(/\D/g, '').slice(0, 8); onChange([d.slice(0, 4), d.slice(4, 6), d.slice(6)].filter(Boolean).join('-')); }} keys="number-pad" placeholder="2000-12-31" hint={isDay(value) ? dayText(value) : t('Year, month and day')} error={tried && (need || value) && !isDay(value) ? t('This is not a day.') : undefined} />
);
export const clientState = (s: S['ClientStatus']) => ({ pending: ['wait', t('Waits for the office')], active: ['good', t('Active')], closed: ['info', t('Closed')], rejected: ['bad', t('Refused')], withdrawn: ['info', t('Withdrawn')], merged: ['info', t('Joined with another')], deceased: ['info', t('Died')] } as const)[s] as ['good', string];

export function Clients() {
  const go = useGo();
  const [find, setFind] = useState('');
  const [mine, setMine] = useState<Kept<S['Client'][]> | null>(null);
  const [all, setAll] = useState<S['Client'][]>();
  const loading = useStore((s) => s.loading);
  const fresh = useMine((e) => e.kind === 'client');
  useEffect(() => { vault.take<Kept<S['Client'][]>>(MY_CLIENTS).then(setMine).catch(() => {}); }, [loading === null]);
  const word = find.trim().toLowerCase();
  const own = (mine?.data ?? []).filter((c) => !word || `${c.name} ${c.local_name ?? ''} ${c.number} ${c.mobile ?? ''}`.toLowerCase().includes(word));
  const w = useWork();
  const everybody = () => w.run(async () => setAll((await asks<S['ClientList']>({ method: 'GET', path: `/clients?search=${encodeURIComponent(find.trim())}&limit=30` })).body.items));
  return (
    <Screen title={t('Clients')} tabs actions={[{ icon: 'plus', label: t('New client'), onPress: () => go.to('ClientNew') }]}>
      <Connection />
      <Search value={find} onChange={(v) => { setFind(v); setAll(undefined); }} placeholder={t('Name, number or phone')} />
      <Group><Row icon="users" title={t('Groups and centers')} onPress={() => go.to('Groups')} /><Row icon="plus" title={t('New client')} onPress={() => go.to('ClientNew')} /></Group>
      {fresh.length ? <><H>{t('On this phone')}</H><Group>{fresh.map((e) => <EntryRow key={e.id} e={e} onPress={() => go.to('EntryPage', { id: e.id })} />)}</Group></> : null}
      <H>{t('My clients')}</H>
      {own.length ? <Group>{own.slice(0, 60).map((c) => <Row key={c.id} letters={c.name.slice(0, 2).toUpperCase()} title={c.name} sub={c.number} chip={c.status === 'active' ? undefined : clientState(c.status)} onPress={() => go.to('Client', { id: c.id, name: c.name })} />)}</Group> : <P center>{mine ? t('Nobody was found.') : t('Your clients are not on the phone yet. They come with the next connection.')}</P>}
      {own.length > 60 ? <P center>{t('{n} more. Write a part of the name.', { n: own.length - 60 })}</P> : null}
      {word.length > 2 ? <Button kind="plain" icon="search" label={t('Look at the office too')} onPress={() => void everybody()} /> : null}
      {failed(w.error)}
      {all ? all.length ? <Group>{all.map((c) => <Row key={c.id} letters={c.name.slice(0, 2).toUpperCase()} title={c.name} sub={`${c.number} · ${c.office.name}`} onPress={() => go.to('Client', { id: c.id, name: c.name })} />)}</Group> : <P center>{t('Nobody was found.')}</P> : null}
    </Screen>
  );
}
export function Client() {
  const go = useGo();
  const p = useParams('Client');
  const full = useRead<S['ClientFull']>(paths.client(p.id));
  const loans = useRead<S['LoanList']>(paths.loansOf(p.id));
  const accounts = useRead<S['AccountList']>(paths.accountsOf(p.id));
  const notes = useRead<S['ClientNoteList']>(paths.notes(p.id));
  const mine = useMine((e) => e.client === p.id);
  const open = (loans.data?.items ?? []).filter((l) => l.status === 'active');
  return (
    <Screen title={p.name} onBack={go.back}>
      {loaded(full, (d) => (
        <>
          <Card><Facts bare rows={[[t('Number'), d.client.number], [t('Phone'), d.client.mobile ?? t('None')], ...(d.client.born_on ? [[t('Born on'), dayText(d.client.born_on)] as [string, string]] : []), [t('State'), clientState(d.client.status)[1]], [t('Branch'), d.client.office.name], ...(d.groups?.length ? [[t('Group'), d.groups.filter((g) => !g.until).map((g) => g.name).join(', ')] as [string, string]] : [])]} /></Card>
          {d.missing.length ? <Note kind="warn">{t('Still missing: {what}', { what: d.missing.map((m) => m.text).join(', ') })}</Note> : null}
        </>
      ))}
      <Buttons>
        <Button icon="hand-coins" label={t('Take money')} onPress={() => go.to('Take', { client: p.id, name: p.name })} />
      </Buttons>
      {mine.length ? <><H>{t('On this phone')}</H><Group>{mine.map((e) => <EntryRow key={e.id} e={e} onPress={() => go.to('EntryPage', { id: e.id })} />)}</Group></> : null}
      <H>{t('Loans')}</H>
      {loaded(loans, () => (open.length ? <Group>{open.map((l) => <Row key={l.id} icon="hand-coins" title={`${l.product.name} ${l.number}`} sub={l.next_on ? t('Next: {amount} on {day}', { amount: amountText(l.next_amount ?? '0'), day: dayText(l.next_on) }) : undefined} amount={`${l.currency} ${amountText(l.balance)}`} chip={isZero(l.late) ? undefined : ['bad', t('{n} days late', { n: l.late_days })]} onPress={() => go.to('Loan', { id: l.id, number: l.number })} />)}</Group> : <P center>{t('No open loan.')}</P>))}
      <H>{t('Accounts')}</H>
      {loaded(accounts, (d) => (d.items.length ? <Group>{d.items.map((a) => <Row key={a.id} icon="piggy-bank" title={`${a.product.name} ${a.number}`} amount={`${a.currency} ${amountText(a.balance)}`} chip={a.status === 'active' ? undefined : ['info', a.status.replace('_', ' ')]} />)}</Group> : <P center>{t('No account.')}</P>))}
      <Group>
        <Row icon="file-text" title={t('Ask for a loan')} onPress={() => go.to('LoanNew', { client: p.id, name: p.name })} />
        <Row icon="piggy-bank" title={t('Open a savings account')} onPress={() => go.to('SavingsNew', { client: p.id, name: p.name })} />
        <Row icon="arrow-up-from-line" title={t('Withdrawal')} onPress={() => go.to('Withdraw', { client: p.id, name: p.name })} />
        <Row icon="map-pin" title={t('Plan a visit')} onPress={() => go.to('VisitNew', { client: p.id, name: p.name })} />
        <Row icon="pencil" title={t('Change phone, address or work')} onPress={() => go.to('ClientEdit', { id: p.id })} />
        <Row icon="image" title={t('Add a paper or a photo')} onPress={() => go.to('PaperNew', { id: p.id, name: p.name })} />
        <Row icon="message-square" title={t('Write a note')} onPress={() => go.to('NoteNew', { id: p.id, name: p.name })} />
      </Group>
      {notes.data?.items.length ? <><H>{t('Notes')}</H><Group>{notes.data.items.slice(0, 10).map((n) => <Row key={n.id} icon="message-square" title={n.text} under={momentText(n.at)} />)}</Group></> : null}
    </Screen>
  );
}
type Lists = Record<string, string[]>;
const listOf = (f: S['ClientForm'] | undefined, name: string) => ((f?.lists as Lists | undefined)?.[name] ?? []).map((x) => ({ id: x, label: x }));
/** A list of the institution, or a free word where it has none. */
const Choice = ({ label, form, list, value, onChange, need, error }: { label: string; form?: S['ClientForm']; list: string; value: string; onChange: (v: string) => void; need?: boolean; error?: string }) => {
  const options = listOf(form, list);
  return options.length ? <View><Select need={need} label={label} value={value} options={options} onChange={onChange} />{error && !value ? <P c="#B3261E" size={13}>{error}</P> : null}</View> : <Field need={need} label={label} value={value} onChange={onChange} error={error} max={60} />;
};
type Shot = { key: string; name: string; content: string };
/** A new client with photo, ID and signature. The office looks at it before the client is there. */
export function ClientNew() {
  const go = useGo();
  const me = useStore((s) => s.me);
  const staff = useStore((s) => s.own?.employee_id);
  const form = useRead<S['ClientForm']>(paths.clientForm());
  const surveys = useRead<S['SurveyList']>(paths.surveys);
  const [step, setStep] = useState(0);
  const f = useForm({ first: '', middle: '', last: '', local: '', born: '', gender: '', marital: '', mobile: '', language: '', city: '', street: '', source: '', income: '', spouse: '', relation: '', id_type: '', id_number: '', id_until: '' });
  const [settlement, setSettlement] = useState<'town' | 'countryside'>('town');
  const [shots, setShots] = useState<Record<string, Shot>>({});
  const [answers, setAnswers] = useState<number[]>([]);
  const w = useWork();
  const g = form.data;
  const v = f.f;
  const shoot = (what: string, face: boolean) => w.run(async () => {
    const got = await takePhoto(what, face);
    if (got === 'denied') { w.setError(t('Allow the camera in the settings of the phone.')); return; }
    if (got === 'large') { w.setError(t('A picture is not clear or too large. Take it again.')); return; }
    if (got !== 'no') setShots((s) => ({ ...s, [what]: { key: newId(), ...got } }));
  });
  const sign = (png: string) => setShots((s) => { const { signature: _, ...rest } = s; return png ? { ...rest, signature: { key: newId(), name: 'signature.png', content: png } } : rest; });
  const ok = [() => !!v.first.trim() && !!v.last.trim() && isDay(v.born) && !!v.gender && v.mobile.replace(/\D/g, '').length >= 9, () => !v.spouse.trim() || !!v.relation, () => !!v.id_type && !!v.id_number.trim() && !!shots.photo && !!shots.id && !!shots.signature];
  const next = () => { f.setTried(true); if (!ok[step]!()) return; f.setTried(false); if (step < 2) { setStep(step + 1); return; } void save(); };
  const survey = surveys.data?.items[0];
  const save = () => w.run(async () => {
    const id = newId();
    const paper = (kind: S['ClientPaperKind'], shot: Shot, more: Partial<S['ClientPaperInput']> = {}): S['ClientNewPaper'] => ({ id: newId(), paper: { version: 0, kind, files: [`file:${shot.key}`], status: 'active', ...more } });
    const client: S['ClientInput'] = {
      version: 0, office_id: me!.office.id, staff_id: staff || undefined, mobile: v.mobile.trim(), language: v.language || undefined,
      person: { first_name: v.first.trim(), middle_name: v.middle.trim() || undefined, last_name: v.last.trim(), local_name: v.local.trim() || undefined, born_on: v.born, gender: v.gender, marital_status: v.marital || undefined },
      work: v.source || v.income ? { income_source: v.source || undefined, monthly_income: plainAmount(v.income) || undefined } : undefined,
      addresses: [{ type: 'home', current: true, settlement, city: v.city.trim() || undefined, street: v.street.trim() || undefined }],
      family: v.spouse.trim() ? [{ name: v.spouse.trim(), relationship: v.relation, dependent: false }] : [],
    };
    const papers = [paper('photo', shots.photo!), paper('identity', shots.id!, { type: v.id_type, number: v.id_number.trim(), country: g?.country, valid_until: isDay(v.id_until) ? v.id_until : undefined }), paper('signature', shots.signature!)];
    const name = [v.first, v.middle, v.last].map((x) => x.trim()).filter(Boolean).join(' ');
    await add({ id, kind: 'client', client: id, title: name, sub: t('New client'), method: 'POST', path: `/clients/${id}/registration`, body: { client, papers } satisfies S['ClientRegistration'] as Plain, files: Object.values(shots) });
    if (survey && answers.filter((a) => a !== undefined).length === survey.questions.length) await add({ kind: 'note', client: id, needs: id, title: name, sub: survey.name, method: 'PUT', path: `/clients/${id}/surveys/${newId()}`, body: { survey_id: survey.id, survey_version: survey.version, taken_on: today(), answers } satisfies S['ClientSurveyInput'] });
    go.swap('EntryPage', { id });
  });
  return (
    <Screen title={t('New client')} onBack={step ? () => setStep(step - 1) : go.back}>
      <StepPills names={[t('Person'), t('Life'), t('Papers')]} at={step} />
      {step === 0 ? (
        <FormCard>
          <Field need label={t('First name')} value={v.first} onChange={f.up('first')} caps="words" error={f.need('first')} max={60} />
          <Field label={t('Middle name')} value={v.middle} onChange={f.up('middle')} caps="words" max={60} />
          <Field need label={t('Last name')} value={v.last} onChange={f.up('last')} caps="words" error={f.need('last')} max={60} />
          <Field label={t('Name in the own letters')} value={v.local} onChange={f.up('local')} max={180} />
          <DayField need label={t('Born on')} value={v.born} onChange={f.up('born')} tried={f.tried} />
          <Choice need label={t('Gender')} form={g} list="gender" value={v.gender} onChange={f.up('gender')} error={f.need('gender')} />
          <Field need label={t('Mobile number')} value={v.mobile} onChange={f.up('mobile')} keys="phone-pad" error={f.tried && v.mobile.replace(/\D/g, '').length < 9 ? t('Write the full phone number.') : undefined} />
          {g?.languages.length ? <Select label={t('Language of the messages')} value={v.language || g.languages[0]!.code} options={g.languages.map((l) => ({ id: l.code, label: l.name }))} onChange={f.up('language')} /> : null}
        </FormCard>
      ) : step === 1 ? (
        <>
          <FormCard>
            <Select label={t('The client lives')} value={settlement} options={[{ id: 'town', label: t('In a town') }, { id: 'countryside', label: t('In the countryside') }]} onChange={setSettlement} />
            <Field label={t('Town or village')} value={v.city} onChange={f.up('city')} caps="words" max={100} />
            <Field label={t('Street, house or a place nearby')} value={v.street} onChange={f.up('street')} max={200} />
            <Choice label={t('Marital status')} form={g} list="marital_status" value={v.marital} onChange={f.up('marital')} />
            <Choice label={t('Where the money comes from')} form={g} list="income_source" value={v.source} onChange={f.up('source')} />
            <Field label={t('Income a month')} value={v.income} onChange={(x) => f.up('income')(typedMoney(x))} keys="decimal-pad" />
          </FormCard>
          <FormCard>
            <Field label={t('Somebody of the family')} value={v.spouse} onChange={f.up('spouse')} caps="words" max={180} />
            {v.spouse.trim() ? <Choice need label={t('Relationship')} form={g} list="relationship" value={v.relation} onChange={f.up('relation')} error={f.need('relation')} /> : null}
          </FormCard>
          {survey ? <FormCard><P>{survey.name}</P>{survey.questions.map((q, i) => <Select key={q.question} label={q.question} value={answers[i] === undefined ? '' : String(answers[i])} options={[...q.answers.map((a, k) => ({ id: String(k), label: a }))]} onChange={(x) => setAnswers((old) => { const n = [...old]; n[i] = Number(x); return n; })} />)}</FormCard> : null}
        </>
      ) : (
        <>
          <FormCard>
            <Select need label={t('Kind of ID')} value={v.id_type} options={(g?.id_types ?? []).map((x) => ({ id: x.name, label: x.name }))} onChange={f.up('id_type')} />
            <Field need label={t('Number of the ID')} value={v.id_number} onChange={f.up('id_number')} error={f.need('id_number')} max={60} />
            <DayField label={t('Good until')} value={v.id_until} onChange={f.up('id_until')} tried={f.tried} />
          </FormCard>
          <PhotoBox label={t('Photo of the client')} done={!!shots.photo} onPress={() => void shoot('photo', false)} />
          <PhotoBox label={t('Photo of the ID')} done={!!shots.id} onPress={() => void shoot('id', false)} />
          <SignBox label={t('The client signs here')} onDone={sign} />
          {f.tried && !ok[2]!() ? <Note kind="bad">{t('The ID, both photos and the signature are needed.')}</Note> : null}
        </>
      )}
      {failed(w.error)}
      <Go label={step < 2 ? t('Continue') : t('Save')} busy={w.busy} onPress={next} />
      {step === 2 ? <P>{t('The office looks at it before the client is open. You can ask for a loan or an account for the client now, it waits until then.')}</P> : null}
    </Screen>
  );
}
export function ClientEdit() {
  const go = useGo();
  const { id } = useParams('ClientEdit');
  const full = useRead<S['ClientFull']>(paths.client(id));
  return <Screen title={t('Change a client')} onBack={go.back}>{loaded(full, (d) => <EditForm key={d.version} d={d} />)}</Screen>;
}
function EditForm({ d }: { d: S['ClientFull'] }) {
  const go = useGo();
  const form = useRead<S['ClientForm']>(paths.clientForm());
  const { version, ...seen } = d.details;
  const home = seen.addresses?.find((a) => a.current) ?? seen.addresses?.[0];
  const f = useForm({ mobile: seen.mobile ?? '', email: seen.email ?? '', city: home?.city ?? '', street: home?.street ?? '', profession: seen.person?.profession ?? '', marital: seen.person?.marital_status ?? '', income: amountText(seen.work?.monthly_income ?? '') });
  const w = useWork();
  const v = f.f;
  const save = () => w.run(async () => {
    const address = { ...(home ?? { type: 'home' as const, current: true }), city: v.city.trim() || undefined, street: v.street.trim() || undefined };
    const body: S['ClientInput'] = {
      ...seen, version, mobile: v.mobile.trim() || undefined, email: v.email.trim() || undefined,
      person: seen.person ? { ...seen.person, profession: v.profession.trim() || undefined, marital_status: v.marital || undefined } : undefined,
      addresses: home ? seen.addresses!.map((a) => (a === home ? address : a)) : v.city.trim() || v.street.trim() ? [address] : seen.addresses,
      work: seen.work || v.income ? { ...seen.work, monthly_income: plainAmount(v.income) || undefined } : undefined,
    };
    await add({ kind: 'change', client: d.client.id, title: d.client.name, sub: t('Change a client'), method: 'PUT', path: paths.client(d.client.id), from: paths.client(d.client.id), body: body as Plain, seen: { ...seen, mobile: d.client.mobile, email: d.email } as Plain });
    go.back();
  });
  return (
    <Parts>
      <FormCard>
        <Field label={t('Mobile number')} value={v.mobile} onChange={f.up('mobile')} keys="phone-pad" hint={d.client.mobile} />
        <Field label={t('Email')} value={v.email} onChange={f.up('email')} keys="email-address" hint={d.email} />
        <Field label={t('Town or village')} value={v.city} onChange={f.up('city')} caps="words" max={100} />
        <Field label={t('Street, house or a place nearby')} value={v.street} onChange={f.up('street')} max={200} />
        {seen.person ? <><Choice label={t('Profession')} form={form.data} list="profession" value={v.profession} onChange={f.up('profession')} /><Choice label={t('Marital status')} form={form.data} list="marital_status" value={v.marital} onChange={f.up('marital')} /></> : null}
        <Field label={t('Income a month')} value={v.income} onChange={(x) => f.up('income')(typedMoney(x))} keys="decimal-pad" />
      </FormCard>
      {failed(w.error)}
      <Go label={t('Save')} busy={w.busy} onPress={() => void save()} />
      <P>{t('Names and the day of birth change only at the branch, with a paper.')}</P>
    </Parts>
  );
}
export function NoteNew() {
  const go = useGo();
  const p = useParams('NoteNew');
  const [text, setText] = useState('');
  const w = useWork();
  return (
    <Screen title={t('Write a note')} onBack={go.back}>
      <FormCard><Field label={t('Note about {name}', { name: p.name })} value={text} onChange={setText} lines={5} max={2000} /></FormCard>
      {failed(w.error)}
      <Go label={t('Save')} busy={w.busy} off={!text.trim()} onPress={() => void w.run(async () => { await add({ kind: 'note', client: p.id, title: p.name, sub: t('Note'), method: 'POST', path: paths.notes(p.id), body: { text: text.trim() } }); go.back(); })} />
    </Screen>
  );
}
export function PaperNew() {
  const go = useGo();
  const p = useParams('PaperNew');
  const form = useRead<S['ClientForm']>(paths.clientForm());
  const [kind, setKind] = useState<S['ClientPaperKind']>('identity');
  const [type, setType] = useState('');
  const [number, setNumber] = useState('');
  const [until, setUntil] = useState('');
  const [shot, setShot] = useState<Shot>();
  const w = useWork();
  const shoot = () => w.run(async () => { const got = await takePhoto('paper'); if (typeof got !== 'string') setShot({ key: newId(), ...got }); else if (got !== 'no') w.setError(got === 'denied' ? t('Allow the camera in the settings of the phone.') : t('A picture is not clear or too large. Take it again.')); });
  const identity = kind === 'identity';
  const save = () => w.run(async () => {
    const body: S['ClientPaperInput'] = { version: 0, kind, files: [`file:${shot!.key}`], status: 'active', ...(identity ? { type, number: number.trim(), country: form.data?.country } : {}), valid_until: isDay(until) ? until : undefined };
    await add({ kind: 'paper', client: p.id, title: p.name, sub: t('Paper'), method: 'PUT', path: `/clients/${p.id}/papers/${newId()}`, body, files: [shot!] });
    go.back();
  });
  return (
    <Screen title={t('Add a paper or a photo')} onBack={go.back}>
      <FormCard>
        <Select label={t('What it is')} value={kind} onChange={setKind} options={[{ id: 'identity', label: t('ID') }, { id: 'photo', label: t('Photo of the client') }, { id: 'address', label: t('Proof of the address') }, { id: 'income', label: t('Proof of the income') }, { id: 'other', label: t('Something else') }]} />
        {identity ? <><Select need label={t('Kind of ID')} value={type} options={(form.data?.id_types ?? []).map((x) => ({ id: x.name, label: x.name }))} onChange={setType} /><Field need label={t('Number of the ID')} value={number} onChange={setNumber} max={60} /></> : null}
        <DayField label={t('Good until')} value={until} onChange={setUntil} />
      </FormCard>
      <PhotoBox label={t('Photo of the paper')} done={!!shot} onPress={() => void shoot()} />
      {failed(w.error)}
      <Go label={t('Save')} busy={w.busy} off={!shot || (identity && (!type || !number.trim()))} onPress={() => void save()} />
    </Screen>
  );
}
