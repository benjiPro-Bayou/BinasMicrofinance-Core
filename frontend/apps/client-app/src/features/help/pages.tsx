import React, { useState } from 'react';
import { Linking, Platform } from 'react-native';
import { t } from '@binas/languages';
import { Button, Buttons, Card, Check, Chip, Facts, Field, FormCard, Group, H, Note, P, Row, Screen, Search, Select, Txt, buzz, color } from '@binas/ui-mobile';
import { newId } from '../../data/id';
import { useMine } from '../../data/mine';
import type { Branch, Complaint, Input } from '../../data/server';
import { mine } from '../../data/session';
import { useGo, useParams } from '../../navigation/go';
import { Go, failed, loaded } from '../loaded';
import { dayText, momentText, useWork } from '../say';

type About = Complaint['about'];
const abouts = (): { id: About; label: string }[] => [{ id: 'payment', label: t('A payment') }, { id: 'account', label: t('An account') }, { id: 'loan', label: t('A loan') }, { id: 'fee', label: t('A fee') }, { id: 'person', label: t('A member of staff') }, { id: 'other', label: t('Something else') }];
const aboutName = (about: About) => abouts().find((a) => a.id === about)?.label ?? '';
const useBranches = () => useMine<{ items: Branch[] }>('/branches');
const call = (phone: string) => { void Linking.openURL(`tel:${phone.replace(/[^\d+]/g, '')}`).catch(() => {}); };

export function Help() {
  const go = useGo();
  const branches = useBranches();
  const own = branches.data?.items.find((b) => b.own);
  return (
    <Screen title={t('Help')} onBack={go.back}>
      <Group>
        {own?.phone ? <Row icon="phone" title={t('Call my branch')} sub={`${own.name}, ${own.phone}`} onPress={() => call(own.phone!)} /> : null}
        <Row icon="user" title={t('Ask for a person')} sub={t('Somebody of us calls you')} onPress={() => go.to('ComplaintNew', { call: true })} />
        <Row icon="alert-triangle" title={t('Report a problem')} sub={t('A wrong payment, a fee, or anything else')} onPress={() => go.to('ComplaintNew')} />
        <Row icon="clipboard-list" title={t('My reports')} sub={t('See the answers')} onPress={() => go.to('Complaints')} />
        <Row icon="map-pin" title={t('Branches')} onPress={() => go.to('Branches')} />
      </Group>
      <Note kind="warn">{t('You lost your phone, or somebody knows your PIN? Call us at once. We never ask for your PIN, your password or a code.')}</Note>
      <H>{t('Often asked')}</H>
      {[
        [t('I sent money to the wrong person.'), t('Report it here at once with the day and the amount. We ask the other person or bank to give it back. We cannot take it back alone.')],
        [t('Why does my phone ask for a code?'), t('A new phone has to prove that it is yours. The code comes by SMS to the number that your branch knows.')],
        [t('My name or address is wrong.'), t('Open "My data" and tell us how it is right. A new mobile number needs a visit at a branch with your ID.')],
      ].map(([question, answer]) => <Card key={question} style={{ gap: 6 }}><Txt w="semi">{question}</Txt><P>{answer}</P></Card>)}
    </Screen>
  );
}

const stateOf = (c: Complaint): ['good' | 'wait', string] => (c.state === 'answered' ? ['good', t('Answered')] : ['wait', t('We look at it')]);
const useComplaints = () => useMine<{ items: Complaint[] }>('/complaints');
export function Complaints() {
  const go = useGo();
  const list = useComplaints();
  return (
    <Screen title={t('My reports')} onBack={go.back}>
      {loaded(list, ({ items }) => (items.length ? <Group>{items.map((c) => <Row key={c.id} icon="clipboard-list" title={`${c.number}, ${aboutName(c.about)}`} sub={dayText(c.taken_at)} chip={stateOf(c)} right={null} onPress={() => go.to('ComplaintPage', { id: c.id })} />)}</Group> : <P center>{t('You have reported nothing.')}</P>))}
      <Button kind="plain" icon="plus" label={t('Report a problem')} onPress={() => go.to('ComplaintNew')} />
    </Screen>
  );
}
export function ComplaintPage() {
  const go = useGo();
  const { id } = useParams('ComplaintPage');
  const list = useComplaints();
  const c = list.data?.items.find((x) => x.id === id);
  if (!c) return <Screen title={t('Report')} onBack={go.back}>{loaded(list, () => <P center>{t('This is not there any more.')}</P>)}</Screen>;
  return (
    <Screen title={t('Report {number}', { number: c.number })} onBack={go.back}>
      {c.answer ? <Card style={{ gap: 8 }}><Txt w="display" size={20} accessibilityRole="header" aria-level={2}>{t('Our answer')}</Txt><Txt line={1.5}>{c.answer}</Txt>{c.answered_on ? <Txt size={13} c={color.sub}>{dayText(c.answered_on)}</Txt> : null}{c.money_back ? <Note>{t('You got {amount} back.', { amount: c.money_back })}</Note> : null}</Card> : <Note>{t('You get an answer until {when}.', { when: dayText(c.due_on) })}</Note>}
      <Facts rows={[[t('Number'), c.number], [t('About'), aboutName(c.about)], [t('Sent'), momentText(c.taken_at)], [t('State'), stateOf(c)[1]]]} />
      <H>{t('Your words')}</H>
      <Card><Txt line={1.5}>{c.said}</Txt></Card>
      {c.answer ? <P>{t('You do not agree? Your branch tells you who else can look at it.')}</P> : null}
    </Screen>
  );
}
export function ComplaintNew() {
  const go = useGo();
  const { said: first, call: person } = useParams('ComplaintNew');
  const [id] = useState(newId);
  const [about, setAbout] = useState<About>(first ? 'payment' : 'other');
  const [said, setSaid] = useState(first ?? '');
  const [phone, setPhone] = useState(!!person);
  const w = useWork();
  return (
    <Screen title={person ? t('Ask for a person') : t('Report a problem')} onBack={go.back}>
      <FormCard>
        <Select need label={t('What is it about?')} value={about} options={abouts()} onChange={setAbout} />
        <Field need label={person ? t('What do you want to talk about?') : t('What happened?')} value={said} onChange={setSaid} lines={5} max={1000} hint={t('Write the day and the amount when it is about a payment. Never write your PIN.')} />
        <Check label={t('Somebody should call me')} value={phone} onChange={setPhone} />
      </FormCard>
      {about === 'person' ? <Note>{t('Somebody else than this person reads it.')}</Note> : null}
      {failed(w.error)}
      <Go label={t('Send')} busy={w.busy} off={said.trim().length < 5} onPress={() => w.run(async () => { await mine('POST', '/complaints', { id, about, said: said.trim(), call: phone || undefined } satisfies Input['complaint']); buzz('success'); go.swap('ComplaintPage', { id }); })} />
    </Screen>
  );
}

const map = (b: Branch) => { const at = `${b.latitude},${b.longitude}`; void Linking.openURL(Platform.OS === 'android' ? `geo:${at}?q=${at}(${encodeURIComponent(b.name)})` : `https://www.openstreetmap.org/?mlat=${b.latitude}&mlon=${b.longitude}#map=17/${b.latitude}/${b.longitude}`).catch(() => {}); };
export function Branches() {
  const go = useGo();
  const branches = useBranches();
  const [find, setFind] = useState('');
  const word = find.trim().toLowerCase();
  return (
    <Screen title={t('Branches')} onBack={go.back}>
      <Search value={find} onChange={setFind} placeholder={t('Name or place')} />
      {loaded(branches, ({ items }) => {
        const found = items.filter((b) => !word || `${b.name} ${b.place ?? ''}`.toLowerCase().includes(word)).sort((a, b) => Number(b.own) - Number(a.own));
        return found.length ? <>{found.slice(0, 30).map((b) => (
          <Card key={b.name} style={{ gap: 10 }}>
            <Txt w="semi" size={16.5}>{b.name}</Txt>
            {b.own ? <Chip>{t('My branch')}</Chip> : null}
            {b.place ? <P>{b.place}</P> : null}
            {b.services.length ? <Facts bare rows={b.services.map((s) => [s.name, s.open ? (s.opens && s.closes ? `${s.opens} – ${s.closes}` : t('Open')) : t('Closed')])} /> : null}
            {b.phone || (b.latitude && b.longitude) ? <Buttons>{b.phone ? <Button kind="plain" icon="phone" label={b.phone} onPress={() => call(b.phone!)} /> : null}{b.latitude && b.longitude ? <Button kind="plain" icon="map-pin" label={t('Show on a map')} onPress={() => map(b)} /> : null}</Buttons> : null}
          </Card>
        ))}{found.length > 30 ? <P center>{t('Write a name to see others.')}</P> : null}</> : <P center>{t('No branch has this name.')}</P>;
      })}
    </Screen>
  );
}
