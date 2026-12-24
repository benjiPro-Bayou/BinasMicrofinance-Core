import React, { useState } from 'react';
import { View } from 'react-native';
import Animated, { ZoomIn } from 'react-native-reanimated';
import { shortDay } from '@binas/format';
import { LANGUAGES, language } from '@binas/languages';
import { Big, Button, Buttons, Card, Chip, Field, FormCard, Group, H, Mark, Note, P, Pairs, Panel, Radio, Ring, Row, SampleFile, SampleMap, Screen, Search, Select, Steps, Switch, Tabs, Tap, TextLink, Txt, color, round, tick, type AppLook } from '@binas/ui-mobile';
import { CLIENT } from '../../data/client';
import { TODAY, type AccountId } from '../../data/sample';
import { accountOf, nameOf, payers, reset, set, setSetting, showBanner, useStore, type Outcome, type State } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import type { Routes } from '../../navigation/routes';

const VERSION = 'Preview 0.2.0';
type SettingName = keyof State['settings'];
const APP_LOOKS: { id: AppLook; title: string; sub: string; back: string; line: string }[] = [
  { id: 'fancy', title: 'Fancy', sub: 'Blue and gold', back: '#0A1740', line: '#EBD9B0' },
  { id: 'light', title: 'Light', sub: 'Blue and white', back: '#0B62D6', line: '#FFFFFF' },
];
function LookChoice() {
  const now = useStore((s) => s.appLook);
  return (
    <View style={{ gap: 7 }}>
      <Txt size={13.5} w="semi">Mode</Txt>
      <View style={{ flexDirection: 'row', gap: 12 }} accessibilityRole="radiogroup">
        {APP_LOOKS.map((l) => (
          <Tap key={l.id} onPress={() => { tick(); set({ appLook: l.id }); }} role="radio" state={{ selected: now === l.id }} label={l.title} style={{ flex: 1, padding: 10, gap: 9, borderRadius: round.field, borderWidth: now === l.id ? 2 : 1, borderColor: now === l.id ? color.deep : color.pill, backgroundColor: color.white }}>
            <View style={{ height: 66, borderRadius: 10, overflow: 'hidden', backgroundColor: '#F2F6FD', borderWidth: 1, borderColor: color.line }}><View style={{ height: 40, backgroundColor: l.back, alignItems: 'center', justifyContent: 'center' }}><Mark size={24} stroke={l.line} /></View></View>
            <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}><View style={{ flex: 1 }}><Txt w="semi" size={15}>{l.title}</Txt><Txt size={13} c={color.sub}>{l.sub}</Txt></View><Radio on={now === l.id} /></View>
          </Tap>
        ))}
      </View>
      <Txt size={13} c={color.sub}>The whole app changes at once. The choice stays on this phone.</Txt>
    </View>
  );
}
function SwitchRow({ name, title, sub }: { name: SettingName; title: string; sub?: string }) {
  const on = useStore((s) => s.settings[name]);
  return <Row title={title} sub={sub} right={<Switch label={title} value={on} onChange={(v) => setSetting({ [name]: v })} />} />;
}

export function Profile() {
  const go = useGo();
  const s = useStore((x) => x);
  const waiting = s.applications.filter((a) => a.status === 'Pending').length;
  const letters = s.name.split(' ').map((x) => x[0]).slice(0, 2).join('');
  return (
    <Screen title="Profile" onBack={go.back} deco="rosette" hero={<View style={{ alignItems: 'center', gap: 6, paddingTop: 6 }}><Ring size={76}>{letters}</Ring><Txt w="display" size={25} c={color.white} style={{ marginTop: 6 }}>{s.name}</Txt><Txt size={14} c={color.onDark}>Client 000000123, Bole, since 2023</Txt></View>}>
      <H>Me</H>
      <Group>
        <Row icon="user" title="My details" sub="Phone, address, ID" onPress={() => go.to('Details')} />
        <Row icon="wallet" title="My cards" sub="Default card, names and order" onPress={() => go.to('Cards')} />
        <Row icon="gauge" title="Budget" sub="Limits and reminders" onPress={() => go.to('Budget')} />
        <Row icon="at-sign" title="My alias" sub="Short names people can pay" onPress={() => go.to('Alias')} />
        <Row icon="clipboard-check" title="My applications" sub={waiting ? `${waiting} waiting` : 'None waiting'} onPress={() => go.to('Applications')} />
      </Group>
      <H>Safety</H>
      <Group>
        <Row icon="smartphone" title="My phone" sub="One phone at a time" onPress={() => go.to('Phones')} />
        <Row icon="lock-keyhole" title="PIN" sub="6 digits, change it" onPress={() => go.to('PinChange')} />
        <Row icon="shield-check" title="My data" sub="What we keep and who can see it" onPress={() => go.to('MyData')} />
        <Row icon="settings" title="Settings" sub="Language, mode, fingerprint" onPress={() => go.to('Settings')} />
        <Row icon="log-out" title="Sign out" onPress={() => go.start('Login')} />
      </Group>
    </Screen>
  );
}
export function Details() {
  const go = useGo();
  const name = useStore((s) => s.name);
  return <Screen title="My details" onBack={go.back}><Pairs rows={[['Name', name], ['Birth date', CLIENT.birth], ['Mobile', '+251 9•• ••• 247'], ['Email', 'Not given'], ['Address', 'House 114, Bole'], ['Group', 'Selam Fire group'], ['ID', 'Kebele ID, •••• 4471']]} /><Button label="Ask to change" onPress={() => go.to('DetailsAsk')} /></Screen>;
}
export function DetailsAsk() {
  const go = useGo();
  const [what, setWhat] = useState('Address');
  const [value, setValue] = useState('');
  const [paper, setPaper] = useState(false);
  const [note, setNote] = useState('');
  const phone = what === 'Phone number';
  return (
    <Screen title="Change my details" onBack={go.back}>
      <FormCard>
        <Select need label="What changes?" value={what} onChange={setWhat} options={['Address', 'Email', 'Name', 'ID', 'Phone number'].map((x) => ({ id: x, label: x }))} />
        {phone ? null : <><Field need label="New value" value={value} onChange={setValue} /><SampleFile label="Picture of the paper" value={paper} onChange={setPaper} /><Field label="Note" value={note} onChange={setNote} lines={3} /></>}
      </FormCard>
      <Note kind={phone ? 'warn' : 'info'}>A new phone number is changed only at a branch, with your ID. This stops somebody else from taking your account.</Note>
      <Buttons>{phone ? <Button icon="map-pin" label="Find a branch" onPress={() => go.to('Branches')} /> : <Button label="Send the change" disabled={!value.trim()} onPress={() => { showBanner('Change sent', `${what}: a person at your branch checks it.`, 'clipboard-check'); go.back(); }} />}<Button kind="plain" label="Cancel" onPress={go.back} /></Buttons>
      <P>A person at your branch checks it. You see the new value after the yes.</P>
    </Screen>
  );
}
export function Alias() {
  const go = useGo();
  const s = useStore((x) => x);
  const [type, setType] = useState<'name' | 'phone'>('name');
  const [name, setName] = useState(CLIENT.newAlias);
  const [into, setInto] = useState<AccountId>('sav');
  const [find, setFind] = useState(false);
  const clean = name.trim().toLowerCase();
  const wrong = !/^[a-z0-9.]{5,20}$/.test(clean) ? 'Use 5 to 20 letters, digits or dot.' : s.aliases.some((a) => a.name === clean) ? 'You already have this name.' : '';
  const card = (id: AccountId) => `${nameOf(s, id)} ${accountOf(id).tail}`;
  return (
    <Screen title="My alias" onBack={go.back}>
      <P>People can pay you with a short name. They do not need your account number.</P>
      <Group>{s.aliases.map((a) => <Row key={a.name} icon="at-sign" title={a.name} sub={`Pays into ${card(a.into)}`} chip={['good', 'Active']} />)}</Group>
      <H>Add an alias</H>
      <FormCard>
        <Select need label="Type" value={type} onChange={setType} options={[{ id: 'name', label: 'Chosen name' }, { id: 'phone', label: 'Phone number' }]} />
        {type === 'name' ? <Field need label="Name" value={name} onChange={setName} max={20} hint="5 to 20 letters, digits or dot" error={name && wrong ? wrong : undefined} /> : <P>Your phone number is already an alias.</P>}
        <Select need label="Pays into" value={into} onChange={setInto} options={payers(s).map((id) => ({ id, label: card(id) }))} />
        <Row title="Let other banks find it" right={<Switch label="Let other banks find it" value={find} onChange={setFind} />} />
      </FormCard>
      <Buttons><Button label="Add alias" disabled={type === 'phone' || !!wrong} onPress={() => { set({ aliases: [...s.aliases, { name: clean, into }] }); setName(''); showBanner('Alias added', clean, 'at-sign'); }} /><Button kind="plain" icon="qr-code" label="Show as QR code" onPress={() => go.to('Qr')} /></Buttons>
    </Screen>
  );
}

export function Phones() {
  const go = useGo();
  return (
    <Screen title="My phones" onBack={go.back}>
      <H>In use</H><Group><Row icon="smartphone" title="This phone" sub="[Phone model], since 4 Feb 2023" chip={['good', 'Active']} right={null} onPress={() => go.to('Phone')} /></Group>
      <H>Before</H><Group><Row icon="smartphone" title="[Old phone model]" sub="Until 4 Feb 2023" chip={['info', 'Removed']} right={null} onPress={() => go.to('Phone')} /></Group>
      <P>Only one phone can be used at a time. A new phone replaces this one.</P>
      <Button kind="danger" label="I lost a phone" onPress={() => go.to('Phone', { tab: 'lost' })} />
    </Screen>
  );
}
export function Phone() {
  const go = useGo();
  const [tab, setTab] = useState(useParams('Phone').tab ?? 'this');
  const [which, setWhich] = useState('old');
  const [what, setWhat] = useState('Lost');
  return (
    <Screen title="Phone" onBack={go.back}>
      <Tabs value={tab} onChange={setTab} items={[['this', 'This phone'], ['other', 'Someone else?'], ['lost', 'Lost phone']]} />
      <Panel id={tab}>
        {tab === 'this' ? <><Pairs rows={[['Model', '[Phone model]'], ['Device ID', 'BC-•••• 7F2A'], ['App version', VERSION], ['First use', '4 Feb 2023'], ['Last use', 'Today, 12:20'], ['Safety check', 'Passed']]} /><Button kind="danger" label="Sign out and remove" onPress={() => go.start('Login')} /></> : null}
        {tab === 'other' ? <><Card style={{ gap: 12 }}><Animated.View entering={ZoomIn.delay(150)}><Txt w="display" size={60} center c={color.deep}>47</Txt></Animated.View><Txt w="semi" center>A new phone wants to use your account</Txt></Card><Pairs rows={[['Model', '[Phone model]'], ['When', 'Today, 12:24'], ['Near', 'Addis Ababa']]} /><Buttons><Button label="Yes, it is me" onPress={go.back} /><Button kind="danger" label="No, stop it" onPress={() => { showBanner('Stopped', 'The other phone was not let in.', 'shield-check'); go.swap('Help'); }} /></Buttons></> : null}
        {tab === 'lost' ? <><Note kind="warn">Blocking works at once. Money can still come in, and you can still repay your loan.</Note><FormCard><Select need label="Which phone" value={which} onChange={setWhich} options={[{ id: 'old', label: '[Old phone model]' }, { id: 'this', label: 'This phone' }]} /><Select need label="What happened" value={what} onChange={setWhat} options={['Lost', 'Stolen', 'Sold'].map((x) => ({ id: x, label: x }))} /></FormCard><Buttons><Button kind="danger" label="Block this phone" onPress={() => { showBanner('Phone blocked', which === 'this' ? 'Sign in again to use the app.' : '[Old phone model]', 'smartphone'); if (which === 'this') go.start('Login'); else go.back(); }} /><Button kind="plain" icon="phone" label="Call us" onPress={() => go.to('Help')} /></Buttons></> : null}
      </Panel>
    </Screen>
  );
}
export function MyData() {
  const go = useGo();
  const [tab, setTab] = useState<'mine' | 'who' | 'copy'>('mine');
  const [asked, setAsked] = useState(false);
  return (
    <Screen title="My data" onBack={go.back}>
      <Tabs value={tab} onChange={setTab} items={[['mine', 'My choices'], ['who', 'Who sees it'], ['copy', 'My copy']]} />
      <Panel id={tab}>
        {tab === 'mine' ? <><P>You can change these at any time.</P><Group><SwitchRow name="otherLoans" title="Check my other loans, when I ask for a loan" /><SwitchRow name="offers" title="Tell me about offers" /><SwitchRow name="location" title="Use my location to find a branch" /><SwitchRow name="shareName" title="Share my name with a mini app when I pay" /></Group><P>Some data we must keep by law, for example your ID and your payments.</P></> : null}
        {tab === 'who' ? <Group><Row icon="users" title="Our staff" sub="Only for their work, and each look is written down" /><Row icon="landmark" title="Credit bureau" sub="Your loans, 10 Jul 2026" /><Row icon="shopping-bag" title="[Shop company]" sub="Name and phone, 21 Dec 2026" /></Group> : null}
        {tab === 'copy' ? <><P>You get a file with everything we know about you.</P><Button label={asked ? 'We prepare your file' : 'Ask for my data'} disabled={asked} onPress={() => setAsked(true)} /><Button kind="danger" label="Close my app access" onPress={() => go.to('Report')} /><P>Closing the app does not close your accounts.</P></> : null}
      </Panel>
    </Screen>
  );
}

const SPECIAL: [string, keyof Routes, object?][] = [['Payment not possible', 'Stopped'], ['Budget reminders', 'BudgetAlerts'], ['A new phone signs in', 'NewPhone'], ['Another phone wants in', 'Phone', { tab: 'other' }], ['PIN locked', 'PinLocked'], ['This account can not use the app', 'NoApp'], ['Your loan facts', 'LoanOffer']];
export function Settings() {
  const go = useGo();
  const s = useStore((x) => x);
  const [tab, setTab] = useState(useParams('Settings').tab ?? 'app');
  const [w, setW] = useState({ now: '', next: '', again: '' });
  const differ = !!w.again && w.next !== w.again;
  return (
    <Screen title="Settings" onBack={go.back}>
      <Tabs value={tab} onChange={setTab} items={[['app', 'App'], ['safe', 'Security'], ['preview', 'Preview']]} />
      <Panel id={tab}>
        {tab === 'app' ? (
          <>
            <FormCard>
              <Select label="Language" value={s.language} onChange={(id) => set({ language: id })} options={LANGUAGES.map((l) => ({ id: l.id, label: l.own, sub: l.english || undefined }))} />
              {language(s.language).ready ? null : <Note>The texts in this language are not written yet. The preview stays in English.</Note>}
              <LookChoice />
            </FormCard>
            <Group><SwitchRow name="hide" title="Hide amounts when the app opens" /><SwitchRow name="remind" title="Payment reminders" /></Group>
            <H>Easier to use</H>
            <Group><SwitchRow name="larger" title="Larger text" /><SwitchRow name="read" title="Read the screen to me" sub="Not in this preview" /><SwitchRow name="pictures" title="Pictures with each step" sub="Not in this preview" /></Group>
            <H>Messages</H>
            <Group><Row title="In the app" value="Always on" /><SwitchRow name="lock" title="Show them on the phone screen" /><SwitchRow name="offers" title="Offers and news of products" /></Group>
          </>
        ) : null}
        {tab === 'safe' ? (
          <>
            <Group><SwitchRow name="finger" title="Unlock with fingerprint" /><SwitchRow name="fingerPay" title="Pay with fingerprint in place of the PIN" /><Row icon="lock-keyhole" title="Change my PIN" sub="6 digits" onPress={() => go.to('PinChange')} /><Row icon="smartphone" title="My phone" sub="One phone at a time" onPress={() => go.to('Phones')} /></Group>
            <H>Password for online banking</H>
            <FormCard><Field secret label="Current password" value={w.now} onChange={(now) => setW({ ...w, now })} /><Field secret label="New password" value={w.next} onChange={(next) => setW({ ...w, next })} /><Field secret label="Repeat new password" value={w.again} onChange={(again) => setW({ ...w, again })} error={differ ? 'The two passwords are not the same.' : undefined} /><Button label="Change password" disabled={!w.now || !w.next || w.next !== w.again} onPress={() => { setW({ now: '', next: '', again: '' }); showBanner('Password', 'This is a preview, nothing was saved.', 'lock-keyhole'); }} /></FormCard>
          </>
        ) : null}
        {tab === 'preview' ? (
          <>
            <P>These tools are only in the preview. They help you to see every screen.</P>
            <FormCard><Select<Outcome> label="The next payment" value={s.outcome} onChange={(outcome) => set({ outcome })} options={[{ id: 'paid', label: 'Works' }, { id: 'pending', label: 'Waits for the other side' }, { id: 'failed', label: 'Fails, no money leaves' }, { id: 'refund', label: 'Fails, and the money comes back' }]} /></FormCard>
            <H>Special screens</H>
            <Group>{SPECIAL.map(([label, name, params]) => <Row key={label} title={label} onPress={() => go.to(name as 'Phone', params as Routes['Phone'])} />)}</Group>
            <Button kind="danger" icon="rotate-ccw" label="Start again with the first samples" onPress={() => { reset(); showBanner('Samples are back', 'All balances are as at the start.', 'rotate-ccw'); go.main(); }} />
          </>
        ) : null}
      </Panel>
    </Screen>
  );
}

const Story = ({ title, sub, children, more }: { title: string; sub: string; children: string; more?: React.ReactNode }) => <Card style={{ gap: 10 }}><Txt w="display" size={20}>{title}</Txt><Txt line={1.5}>{children}</Txt><Txt size={13} c={color.sub}>{sub}</Txt>{more}</Card>;
export function Notifications() {
  const go = useGo();
  const notices = useStore((s) => s.notices);
  const [tab, setTab] = useState<'all' | 'news'>('all');
  return (
    <Screen title="Notifications" onBack={go.back}>
      <Tabs value={tab} onChange={setTab} items={[['all', 'All'], ['news', 'News']]} />
      <Panel id={tab}>
        {tab === 'all' ? <Group>{notices.map((n) => <Row key={n.id} icon={n.icon} title={n.title} sub={n.sub} right={<View style={{ alignItems: 'flex-end', gap: 6 }}><Txt size={13} c={color.sub}>{n.day === TODAY ? 'Today' : shortDay(n.day)}</Txt>{n.unread ? <View accessibilityLabel="New" style={{ width: 9, height: 9, borderRadius: 5, backgroundColor: color.deep }} /> : null}</View>} onPress={() => { set((s) => ({ notices: s.notices.map((x) => (x.id === n.id ? { ...x, unread: false } : x)) })); if (n.news) setTab('news'); else if (n.to) go.to(n.to); }} />)}</Group> : (
          <>
            <Story title="Longer hours in Merkato" sub="To clients of Merkato, today at 10:00" more={<Button kind="plain" label="See branches" onPress={() => go.to('Branches')} />}>From 4 January our Merkato branch is open until 18:00, Monday to Saturday.</Story>
            <Story title="Never share your PIN" sub="To all clients, 14 Dec">We never ask for your PIN, your password or a code. Not by phone, not by SMS and not in a message like this one.</Story>
            <P>News always comes here. Choose in Settings if you also want offers.</P>
            <TextLink onPress={() => go.to('Settings')}>Settings</TextLink>
          </>
        )}
      </Panel>
    </Screen>
  );
}

const ASKED: [string, keyof Routes, object?][] = [['How do I pay my loan?', 'Repay'], ['How do I add a person to pay?', 'PersonNew'], ['What if I lose my phone?', 'Phone', { tab: 'lost' }], ['I forgot my PIN', 'PinForgot']];
export function Help() {
  const go = useGo();
  const report = useStore((s) => s.report);
  const [q, setQ] = useState('');
  const hits = ASKED.filter(([t]) => t.toLowerCase().includes(q.trim().toLowerCase()));
  return (
    <Screen title="Help" onBack={go.back}>
      <Search value={q} onChange={setQ} placeholder="Search help" />
      {hits.length ? <Group>{hits.map(([t, name, params]) => <Row key={t} icon="circle-question-mark" title={t} onPress={() => go.to(name as 'Phone', params as Routes['Phone'])} />)}</Group> : <P center>Nothing found. Try another word.</P>}
      <Group><Row icon="phone" title="Call us" sub="[Phone number]" /><Row icon="file-text" title="Report a problem" sub="A payment, a loan, a person" onPress={() => go.to('Report')} /><Row icon="clipboard-list" title="My reports" sub={report ? '2 open' : '1 open'} onPress={() => go.to('ReportView')} /></Group>
    </Screen>
  );
}
export function Report() {
  const go = useGo();
  const lines = useStore((s) => s.lines).filter((l) => l.amount < 0).slice(0, 6);
  const [about, setAbout] = useState('A payment');
  const [which, setWhich] = useState(lines[0]?.id ?? 'other');
  const [text, setText] = useState('');
  const [picture, setPicture] = useState(false);
  const [by, setBy] = useState('App and SMS');
  return (
    <Screen title="Report a problem" onBack={go.back}>
      <FormCard>
        <Select need label="What is it about?" value={about} onChange={setAbout} options={['A payment', 'A loan', 'An account', 'A fee', 'A mini app', 'A person at a branch', 'Something else'].map((x) => ({ id: x, label: x }))} />
        {about === 'A payment' ? <Select label="Which payment" value={which} onChange={setWhich} options={[...lines.map((l) => ({ id: l.id, label: l.title, sub: `${l.day === TODAY ? 'Today' : shortDay(l.day)}` })), { id: 'other', label: 'Another one' }]} /> : null}
        <Field need label="What happened?" value={text} onChange={setText} lines={4} />
        <SampleFile label="Picture" value={picture} onChange={setPicture} />
        <Select label="Tell me the answer by" value={by} onChange={setBy} options={['App and SMS', 'Phone call'].map((x) => ({ id: x, label: x }))} />
      </FormCard>
      <P>You get a number at once. We answer within 10 working days. A report never changes how we treat you.</P>
      <Buttons><Button label="Send report" disabled={text.trim().length < 3} onPress={() => { set({ report: true }); go.swap('ReportView'); }} /><Button kind="plain" icon="phone" label="Call us" onPress={() => go.to('Help')} /></Buttons>
    </Screen>
  );
}
export function ReportView() {
  const go = useGo();
  const [text, setText] = useState('');
  const [sent, setSent] = useState<string[]>([]);
  return (
    <Screen title="Report C-2041" onBack={go.back}>
      <Card style={{ gap: 14 }}><Big value="8 Jan 2027"><Txt size={14.5} c={color.sub}>Your answer comes before</Txt></Big><Pairs bare rows={[['Status', 'We look into it'], ['Sent', '23 Dec']]} /></Card>
      <Card style={{ gap: 14 }}><Txt w="display" size={20}>A payment, 1,500.00</Txt><Steps rows={[['We got your report', '23 Dec 2026, 12:40'], ['Bethlehem Tadesse looks into it', '23 Dec 2026, 14:05'], ...sent.map((t) => ['You added', t] as [string, string]), ['Our answer', 'Waiting']]} /></Card>
      <FormCard><Field label="Add something" value={text} onChange={setText} lines={3} /><Button label="Send" disabled={!text.trim()} onPress={() => { setSent([...sent, text.trim()]); setText(''); }} /></FormCard>
      <Button kind="plain" label="I am not happy with the answer" onPress={() => go.to('Report')} />
      <P>Still not solved? You can also ask [Name of the supervisor of banks], [Phone number].</P>
    </Screen>
  );
}
const BRANCHES = [['Bole', '08:00 to 16:00', '1.4 km', '24%', '30%'], ['Merkato', '08:00 to 16:00', '3.9 km', '64%', '46%'], ['Head office', '08:30 to 16:30', '5.2 km', '42%', '70%']] as const;
export function Branches() {
  const go = useGo();
  return (
    <Screen title="Branches" onBack={go.back}>
      <View style={{ height: 250, borderRadius: 22, overflow: 'hidden' }} accessible accessibilityLabel="Sample map with three branches">
        <SampleMap />
        {BRANCHES.map(([name, , , left, top], i) => <Animated.View key={name} entering={ZoomIn.delay(250 + i * 120)} style={{ position: 'absolute', left, top, width: 38, height: 38, borderRadius: 19, borderWidth: 2, borderColor: color.gold, backgroundColor: color.night, alignItems: 'center', justifyContent: 'center' }}><Txt w="bold" c={color.white}>{String(i + 1)}</Txt></Animated.View>)}
      </View>
      <Group>{BRANCHES.map(([name, hours, far], i) => <Row key={name} letters={String(i + 1)} title={name} sub={hours} value={far} />)}</Group>
      <P size={13}>Sample map. The real app shows the real streets.</P>
    </Screen>
  );
}
export function About() {
  const go = useGo();
  return (
    <Screen title="About" onBack={go.back} deco="rosette" hero={<View style={{ alignItems: 'center', gap: 10 }}><Mark size={64} /><Txt w="display" size={27} c={color.white}>Binas Core</Txt></View>}>
      <Pairs rows={[['App', 'Binas Core'], ['Version', VERSION], ['Institution', '[Institution name]']]} />
      <Group><Row icon="file-text" title="Terms of use" onPress={() => go.to('Text', { kind: 'terms' })} /><Row icon="shield-check" title="Privacy" onPress={() => go.to('Text', { kind: 'privacy' })} /></Group>
      <Note>This is a preview with sample data. No real account, no real money, and nothing leaves this phone.</Note>
    </Screen>
  );
}
export function Text() {
  const go = useGo();
  const terms = useParams('Text').kind === 'terms';
  return <Screen title={terms ? 'Terms of use' : 'Privacy'} onBack={go.back}><Card style={{ gap: 10 }}><View style={{ flexDirection: 'row' }}><Chip tone="wait">To be written</Chip></View><P c={color.ink}>{`The institution and its lawyer write the ${terms ? 'terms' : 'privacy text'}. It shows here.`}</P></Card></Screen>;
}
