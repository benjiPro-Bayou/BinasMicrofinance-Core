import React, { useEffect, useState } from 'react';
import { TextInput, View } from 'react-native';
import Animated, { Easing, useAnimatedStyle, useSharedValue, withRepeat, withTiming } from 'react-native-reanimated';
import { fullDay, inCurrency, money, parseMoney, typedMoney, type Minor } from '@binas/format';
import { Big, Button, Buttons, Card, Check, Chip, DOTS, Facts, Field, FormCard, Group, H, Note, P, Pairs, Panel, Row, SampleFile, SampleQr, Screen, Search, Select, StepPills, Tabs, Tap, TextLink, Txt, Bead, color, displayScale, font, tick, IconGrid, Ring } from '@binas/ui-mobile';
import { BANK_FEE, BILLERS, RATES, SEND_FEE, TODAY, type AccountId } from '../../data/sample';
import { divide } from '../../data/rules';
import { accountOf, canPay, getState, leftToday, nameOf, pay, payers, set, usable, useSeen, useStore, type Intent } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { CategoryRow, PayFrom, PinSheet, usePayFrom, CategorySheet } from './PaySheets';
import { share } from '../share';

const initials = (name: string) => name.split(' ').map((x) => x[0]).slice(0, 2).join('');

/** The large amount of a payment. */
function Amount({ value, onChange, hint, error, chips }: { value: string; onChange: (t: string) => void; hint?: string; error?: string; chips?: number[] }) {
  return (
    <View style={{ gap: 12 }}>
      <Card style={{ alignItems: 'center', gap: 4 }}>
        <Txt size={14} c={color.sub}>Amount, ETB</Txt>
        <TextInput value={value} onChangeText={(t) => onChange(typedMoney(t))} placeholder="0.00" placeholderTextColor="#A9B3CB" keyboardType="decimal-pad" accessibilityLabel="Amount in ETB" selectionColor={color.deep} maxLength={13}
          style={{ alignSelf: 'stretch', textAlign: 'center', fontFamily: font.display, fontSize: 44 * displayScale(), color: error ? color.red : color.ink, paddingVertical: 4, includeFontPadding: false, outlineStyle: 'none' } as object} />
        <Txt size={13.5} center c={error ? color.red : color.sub} w={error ? 'medium' : 'regular'}>{error || hint}</Txt>
      </Card>
      {chips ? (
        <View style={{ flexDirection: 'row', gap: 8, flexWrap: 'wrap' }}>
          {chips.map((c) => { const on = parseMoney(value) === c * 100; return <Tap key={c} onPress={() => { tick(); onChange(typedMoney(String(c))); }} label={String(c)} state={{ selected: on }} style={{ flexGrow: 1, minHeight: 44, paddingHorizontal: 12, borderRadius: 99, borderWidth: 1, borderColor: on ? color.night : color.pill, backgroundColor: on ? color.night : color.white, alignItems: 'center', justifyContent: 'center' }}><Txt size={14.5} w="semi" nums c={on ? color.white : color.ink}>{typedMoney(String(c))}</Txt></Tap>; })}
        </View>
      ) : null}
    </View>
  );
}

export function Send() {
  const go = useGo();
  const p = useParams('Send');
  const s = useStore((x) => x);
  const [tab, setTab] = useState<'person' | 'own'>(p.tab ?? 'person');
  const person = s.people.find((x) => x.id === p.person) ?? s.people[0];
  const [text, setText] = useState(p.amount ? typedMoney(money(p.amount)) : '');
  const [note, setNote] = useState('');
  const amount = parseMoney(text);
  const from = usePayFrom(amount + (amount ? SEND_FEE : 0), 'fam', tab === 'person' && p.from && canPay(s, p.from) ? p.from : undefined);
  const over = person && amount > person.limit;
  const send = () => {
    if (!person) return;
    if (amount > leftToday(getState())) { go.to('Stopped', { asked: amount, view: 'limit' }); return; }
    go.to('Confirm', { intent: { kind: 'send', amount, fee: SEND_FEE, from: from.from!, category: from.category, title: person.name, icon: 'user', to: person.name, sub: 'ETB with the fee', rows: [['To', person.name], ['Account', person.number], ['Fee', money(SEND_FEE)], ...(note.trim() ? [['Note', note.trim()] as [string, string]] : []), ['Date', fullDay(TODAY)]], button: 'Confirm transfer', done: 'Sent', doneText: `sent to ${person.name}`, note } });
  };
  return (
    <Screen title="Send money" onBack={go.back}>
      <Tabs value={tab} onChange={setTab} items={[['person', 'To a person'], ['own', 'My cards']]} />
      {tab === 'person' ? (
        <Panel id="person">
          {person ? <Group><Row letters={initials(person.name)} title={person.name} sub={`${person.number}, ${person.office}`} right={<Txt size={14.5} w="semi" c={color.link}>Change</Txt>} onPress={() => go.to('People')} /></Group> : <Button kind="plain" icon="plus" label="Add a person first" onPress={() => go.to('PersonNew')} />}
          <Amount value={text} onChange={setText} chips={[500, 1000, 1500, 2000, 5000]} hint={person ? `You can send up to ${money(person.limit)} at once` : undefined} error={over ? `The most for ${person.name} is ${money(person.limit)} at once.` : undefined} />
          <PayFrom pay={from} />
          <FormCard><Field label="Note" value={note} onChange={setNote} max={60} placeholder="For example: rent share" /></FormCard>
          <Button label="Continue" disabled={!person || !amount || over || !from.ok} onPress={send} />
          <TextLink onPress={() => go.to('Stopped')}>When a transfer is not possible</TextLink>
        </Panel>
      ) : <Panel id="own"><Own start={p.from} /></Panel>}
    </Screen>
  );
}
function Own({ start }: { start?: AccountId }) {
  const go = useGo();
  const s = useStore((x) => x);
  const [text, setText] = useState('');
  const [from, setFrom] = useState<AccountId>(start && canPay(s, start) ? start : s.main);
  const targets = (['sch', ...payers(s)] as AccountId[]).filter((id) => id !== from);
  const [to, setTo] = useState<AccountId>('sch');
  const into = targets.includes(to) ? to : targets[0]!;
  const amount = parseMoney(text);
  const low = amount > usable(s, from);
  const full = (id: AccountId) => `${nameOf(s, id)} ${accountOf(id).tail}`;
  const { seen } = useSeen();
  const has = (id: AccountId) => (seen(id) ? money(s.balances[id]) : DOTS);
  return (
    <>
      <Amount value={text} onChange={setText} chips={[500, 1000, 2500, 5000]} hint="No fee between your own cards" error={low ? `${full(from)} has ${seen(from) ? `${money(usable(s, from))} to use` : 'too little money'}. Choose another card.` : undefined} />
      <FormCard>
        <Select label="From" value={from} onChange={setFrom} options={payers(s).filter((id) => canPay(s, id)).map((id) => ({ id, label: full(id), sub: has(id) }))} />
        <Select label="To" value={into} onChange={setTo} options={targets.map((id) => ({ id, label: full(id), sub: has(id) }))} />
      </FormCard>
      <P>Moves between your own cards do not count in a budget.</P>
      <Button label="Continue" disabled={!amount || low} onPress={() => go.to('Confirm', { intent: { kind: 'move', amount, fee: 0, from, into, title: `To ${nameOf(s, into)}`, icon: 'repeat', to: full(into), sub: 'ETB', rows: [['To', full(into)], ['Fee', '0.00'], ['Budget', 'Not counted'], ['Date', fullDay(TODAY)]], button: 'Move money', done: 'Moved', doneText: 'on your other card' } })} />
      <TextLink onPress={() => go.to('Repay')}>To pay your loan, open Pay loan</TextLink>
    </>
  );
}

/** Last look before the PIN. Every payment of the app goes through here. */
export function Confirm() {
  const go = useGo();
  const { intent, choose } = useParams('Confirm');
  return <Screen title={intent.kind === 'mini' || intent.kind === 'shop' || intent.kind === 'charge' ? 'Check and pay' : 'Check and confirm'} onBack={go.back}><ConfirmBody intent={intent} choose={choose} onBack={go.back} /></Screen>;
}
export function ConfirmBody({ intent, choose, onBack, share: askShare }: { intent: Intent; choose?: boolean; onBack: () => void; share?: boolean }) {
  const go = useGo();
  const s = useStore((x) => x);
  const total = intent.amount + intent.fee;
  const p = usePayFrom(total, intent.category, intent.from);
  const [open, setOpen] = useState(false);
  const [cats, setCats] = useState(false);
  const [mine, setMine] = useState(false);
  const from = choose ? p.from : intent.from!;
  const ok = choose ? p.ok : usable(s, from!) >= total;
  const cur = intent.from === 'usd' ? 'USD' : 'ETB';
  const rows: [string, string][] = choose ? intent.rows : [intent.rows[0]!, ['From', `${nameOf(s, from!)} ${accountOf(from!).tail}`], ...intent.rows.slice(1)];
  return (
    <View style={{ gap: 18 }}>
      <Card><Big value={intent.big ?? inCurrency(total, cur)}><Txt size={14.5} c={color.sub} center>{intent.sub}</Txt></Big><Facts bare rows={rows} /></Card>
      {choose ? <PayFrom pay={p} /> : p.category ? <Card pad={0} style={{ paddingHorizontal: 16, paddingVertical: 2 }}><CategoryRow id={p.category} more={total} onPress={() => setCats(true)} /></Card> : null}
      {intent.kind === 'mini' || askShare ? <Check label="Share my name and phone number" value={mine} onChange={setMine} /> : null}
      <Buttons><Button label={intent.button} disabled={!ok} onPress={() => setOpen(true)} /><Button kind="plain" label={intent.kind === 'mini' || intent.kind === 'shop' ? 'Do not pay' : intent.kind === 'charge' ? 'Not now' : 'Change'} onPress={onBack} /></Buttons>
      {intent.kind === 'mini' || intent.kind === 'shop' ? <P>The company cannot see your PIN, your cards or your budget.</P> : null}
      <PinSheet open={open} onClose={() => setOpen(false)} onDone={() => go.swap('Receipt', { receipt: pay({ ...intent, category: p.category }, from!) })} />
      <CategorySheet open={cats} onClose={() => setCats(false)} value={p.category} onPick={p.setCategory} onBudgets={() => { setCats(false); go.to('Budget'); }} />
    </View>
  );
}

export function Bank() {
  const go = useGo();
  const { mode } = useParams('Bank');
  const [tab, setTab] = useState<'alias' | 'number'>(mode ?? 'alias');
  const [alias, setAlias] = useState('bekele.w');
  const [bank, setBank] = useState('[Bank A]');
  const [number, setNumber] = useState('');
  const [text, setText] = useState('');
  const [note, setNote] = useState('');
  const [found, setFound] = useState(false);
  const amount = parseMoney(text);
  const p = usePayFrom(amount + (amount ? BANK_FEE : 0), 'fam');
  const ready = tab === 'alias' ? alias.trim().length >= 3 : number.length === 13;
  const show = tab === 'alias' ? ready : found && ready;
  const go2 = () => {
    if (amount > leftToday(getState())) { go.to('Stopped', { asked: amount, view: 'limit' }); return; }
    go.to('Confirm', { intent: { kind: 'bank', amount, fee: BANK_FEE, from: p.from!, category: p.category, title: 'Bekele W•••••', icon: 'landmark', to: 'Bekele W•••••', sub: 'ETB with the fee', rows: [['To', 'Bekele W•••••'], tab === 'alias' ? ['Alias', alias] : ['Account', `•••• ${number.slice(-3)}`], ['Bank', bank], ['Fee', money(BANK_FEE)], ...(note.trim() ? [['Note', note.trim()] as [string, string]] : [])], button: 'Confirm transfer', done: 'Sent', doneText: 'sent to Bekele W•••••' } });
  };
  return (
    <Screen title="To another bank" onBack={go.back}>
      <Tabs value={tab} onChange={setTab} items={[['alias', 'Alias'], ['number', 'Account number']]} />
      <Panel id={tab}>
        <FormCard>
          {tab === 'alias' ? <Field need label="Alias or phone" value={alias} onChange={setAlias} /> : <><Select need label="Bank" value={bank} onChange={setBank} options={['[Bank A]', '[Bank B]', '[Wallet A]'].map((x) => ({ id: x, label: x }))} /><Field need label="Account number" value={number} onChange={(t) => { setNumber(t.replace(/\D/g, '').slice(0, 13)); setFound(false); }} keys="number-pad" hint={`13 digits, ${number.length} written`} /></>}
          {tab === 'number' && !show ? <Button kind="plain" icon="search" label="Find receiver" disabled={!ready} onPress={() => setFound(true)} /> : null}
        </FormCard>
        {show ? (
          <>
            <Card style={{ gap: 14 }}><Txt w="display" size={20}>Check the name</Txt><Pairs bare rows={[['Receiver', 'Bekele W•••••'], ['Bank', bank], ['Fee', money(BANK_FEE)], ['Total', money(amount + BANK_FEE)]]} /></Card>
            <Amount value={text} onChange={setText} hint="The fee comes on top" chips={[500, 1000, 2000, 5000]} />
            <PayFrom pay={p} />
            <FormCard><Field label="Note" value={note} onChange={setNote} max={60} /></FormCard>
            <Button label="Continue" disabled={!amount || !p.ok} onPress={go2} />
          </>
        ) : null}
      </Panel>
    </Screen>
  );
}

export function Bills() {
  const go = useGo();
  const s = useStore((x) => x);
  const paid = s.lines.filter((l) => l.id.startsWith('p') && l.icon !== 'user' && BILLERS.some((b) => b.saveAs === l.title));
  const powerPaid = paid.some((l) => l.title === 'Home power');
  return (
    <Screen title="Bills and airtime" onBack={go.back}>
      <H>Saved</H>
      <Group>
        <Row icon="lightbulb" title={powerPaid ? 'Home power' : 'Home power, 640.00'} sub="[Power company], •••• 518" right={powerPaid ? <Chip tone="good">Paid</Chip> : <View style={{ width: 84 }}><Button label="Pay" onPress={() => go.to('Bill', { kind: 'power', number: '10440518' })} /></View>} />
        <Row icon="droplets" title="Home water" sub="[Water company], •••• 207" right={<Chip>No bill</Chip>} />
      </Group>
      <H>New bill</H>
      <IconGrid cells={BILLERS.map((b) => ({ icon: b.icon, label: b.label, onPress: () => go.to('Bill', { kind: b.id }) }))} />
      <H>Paid</H>
      <Group>{paid.map((l) => <Row key={l.id} icon={l.icon} title={l.title} sub="Today" value={money(l.amount)} onPress={() => go.to('Line', { id: l.id })} />)}<Row icon="droplets" title="Home water" sub="14 Dec 2026" value="-380.00" onPress={() => go.to('Line', { id: 'day6' })} /><Row icon="lightbulb" title="Home power" sub="24 Nov 2026" value="-590.00" /></Group>
    </Screen>
  );
}
export function Bill() {
  const go = useGo();
  const { kind, number: known } = useParams('Bill');
  const b = BILLERS.find((x) => x.id === kind)!;
  const name = useStore((s) => s.name);
  const [step, setStep] = useState(known ? 1 : 0);
  const [number, setNumber] = useState(known ?? '');
  const [save, setSave] = useState(b.saveAs);
  const [text, setText] = useState('');
  const [least, most] = (b.hint.match(/\d+/g) ?? ['4', '12']).map(Number) as [number, number?];
  const good = number.length >= least! && number.length <= (most ?? least!);
  const amount: Minor = b.bill ?? parseMoney(text);
  const fee = kind === 'airtime' ? 0 : 5_00;
  const tail = `•••• ${number.slice(-3)}`;
  const back = step && !known ? () => setStep(0) : go.back;
  const [first, last = ''] = name.split(' ');
  return (
    <Screen title={b.title} onBack={back}>
      <StepPills names={['Find', 'Check and pay']} at={step} />
      {step === 0 ? (
        <Panel id="find">
          <FormCard>
            <Select need label={kind === 'school' ? 'School' : 'Biller'} value="1" options={[{ id: '1', label: b.company }]} onChange={() => {}} />
            <Field need label={b.ask} value={number} onChange={(t) => setNumber(t.replace(/\D/g, '').slice(0, most ?? least))} keys="number-pad" hint={b.hint} />
            <Field label="Save as" value={save} onChange={setSave} max={30} />
          </FormCard>
          {b.bill === undefined ? <Amount value={text} onChange={setText} chips={kind === 'airtime' ? [25, 50, 100, 200] : [100, 500, 1000]} hint={kind === 'airtime' ? 'No fee' : 'The fee is 5.00'} /> : null}
          <Buttons><Button label="Next: Check and pay" disabled={!good || !amount} onPress={() => setStep(1)} /><Button kind="plain" label="Preview: fill in a sample number" onPress={() => setNumber(('0911000247' + '55').slice(0, Math.max(least!, Math.min(most ?? least!, 10))))} /></Buttons>
        </Panel>
      ) : (
        <Panel id="pay">
          {b.bill ? <Card style={{ gap: 14 }}><Txt w="display" size={20}>Your bill</Txt><Pairs bare rows={[['Name', `${first} ${last[0] ?? ''}•••••`], ['Month', 'November 2026'], ['Amount', money(b.bill)], ['Due', '31 Dec 2026']]} /></Card> : null}
          <ConfirmBody choose onBack={back} intent={{ kind: 'bill', amount, fee, category: b.category, title: b.saveAs, icon: b.icon, to: b.company, sub: `ETB to ${b.company}`, rows: [[b.ask, tail], ['Fee', money(fee)]], button: `Pay ${money(amount + fee)}`, done: b.title, doneText: b.company, biller: b.id }} />
        </Panel>
      )}
    </Screen>
  );
}

export function Stopped() {
  const go = useGo();
  const p = useParams('Stopped');
  const s = useStore((x) => x);
  const [tab, setTab] = useState<'limit' | 'out' | 'closed'>(p.view ?? 'limit');
  const left = leftToday(s);
  const { seen } = useSeen();
  return (
    <Screen title="Not possible now" onBack={go.back}>
      {p.asked ? null : <><P>Samples of the possible messages.</P><Tabs value={tab} onChange={setTab} items={[['limit', 'Above limit'], ['out', 'No money out'], ['closed', 'No access']]} /></>}
      <Panel id={tab}>
        {tab === 'limit' ? <><Card><Big value={money(left)}><Txt size={14.5} c={color.sub}>most you can send now, ETB</Txt></Big><P center>{`You asked for ${money(p.asked ?? 9000_00)}. The limit for today is 50,000.00 and you already used ${money(s.sentToday)}.`}</P></Card><Buttons>{left > 0 ? <Button label={`Send ${money(left)}`} onPress={() => go.swap('Send', { amount: left })} /> : null}<Button kind="plain" icon="map-pin" label="Ask at my branch" onPress={() => go.to('Branches')} /><Button kind="plain" label="Back" onPress={go.back} /></Buttons></> : null}
        {tab === 'out' ? <><Note kind="warn">You cannot take out money until 26 Dec, 08:00. Your money is safe.</Note><Facts rows={[['Savings balance', seen('sav') ? money(s.balances.sav) : DOTS], ['Loan left', seen('loan') ? money(s.balances.loan) : DOTS], ['Next payment', '5,500.80']]} /><Group><Row icon="hand-coins" title="Pay my loan" sub="Still open" onPress={() => go.to('Repay')} /><Row icon="qr-code" title="Receive money" sub="Still open" onPress={() => go.to('Qr')} /><Row icon="phone" title="Help or complaint" sub="[Phone number]" onPress={() => go.to('Help')} /></Group></> : null}
        {tab === 'closed' ? <><Card><Big value="Closed"><Txt size={14.5} c={color.sub}>until 26 Dec, 08:00</Txt></Big><P center>The app is closed for now. Your money is safe. You can repay your loan at any branch or through a partner.</P></Card><Buttons><Button icon="phone" label="Call us" onPress={() => go.to('Help')} /><Button kind="plain" icon="map-pin" label="Find a branch" onPress={() => go.to('Branches')} /></Buttons></> : null}
      </Panel>
    </Screen>
  );
}

export function Scan() {
  const go = useGo();
  const [light, setLight] = useState(false);
  const [h, setH] = useState(0);
  const y = useSharedValue(0);
  useEffect(() => { y.value = withRepeat(withTiming(1, { duration: 2200, easing: Easing.inOut(Easing.quad) }), -1, true); }, [y]);
  const beam = useAnimatedStyle(() => ({ transform: [{ translateY: y.value * h }] }), [h]);
  const corner = (o: object) => <View style={[{ position: 'absolute', width: 38, height: 38, borderColor: color.gold }, o]} />;
  return (
    <Screen title="Scan a QR code" onBack={go.back}>
      <View style={{ height: 370, borderRadius: 26, backgroundColor: light ? '#26376E' : color.night, alignItems: 'center', justifyContent: 'center', overflow: 'hidden' }}>
        <View style={{ width: 230, height: 230 }} onLayout={(e) => setH(e.nativeEvent.layout.height - 4)}>
          {corner({ left: 0, top: 0, borderLeftWidth: 4, borderTopWidth: 4, borderTopLeftRadius: 14 })}{corner({ right: 0, top: 0, borderRightWidth: 4, borderTopWidth: 4, borderTopRightRadius: 14 })}{corner({ left: 0, bottom: 0, borderLeftWidth: 4, borderBottomWidth: 4, borderBottomLeftRadius: 14 })}{corner({ right: 0, bottom: 0, borderRightWidth: 4, borderBottomWidth: 4, borderBottomRightRadius: 14 })}
          <Animated.View style={[{ position: 'absolute', left: 12, right: 12, height: 3, borderRadius: 2, backgroundColor: color.gold, boxShadow: '0 0 14px 3px rgba(235,217,176,0.6)' }, beam]} />
        </View>
      </View>
      <P center>Hold the code inside the frame.</P>
      <Buttons><Button icon="qr-code" label="Preview: read a sample code" onPress={() => go.swap('Send', { person: 'bw' })} /><Button kind="plain" icon="flashlight" label={light ? 'Turn off light' : 'Turn on light'} onPress={() => setLight(!light)} /></Buttons>
      <P size={13} center>Preview: the camera is not used yet.</P>
    </Screen>
  );
}
export function Qr() {
  const go = useGo();
  const s = useStore((x) => x);
  const [id, setId] = useState<AccountId>('sav');
  return (
    <Screen title="My QR code" onBack={go.back}>
      <Card style={{ alignItems: 'center', gap: 8 }}><SampleQr size={236} /><Txt w="display" size={26}>{s.name}</Txt><Txt size={14.5} c={color.sub}>{`${nameOf(s, id)} ${accountOf(id).number}`}</Txt></Card>
      <FormCard><Select label="Account" value={id} onChange={setId} options={[...payers(s), 'loan' as AccountId].map((a) => ({ id: a, label: `${nameOf(s, a)} ${accountOf(a).number}` }))} /></FormCard>
      <Buttons><Button icon="share-2" label="Share" onPress={() => share(`${s.name}\n${nameOf(s, id)} ${accountOf(id).number}\n(Sample from the Binas Core preview)`)} /><Button kind="plain" icon="scan-line" label="Scan a code" onPress={() => go.to('Scan')} /></Buttons>
      <P center size={13}>This picture is a sample and holds no data.</P>
    </Screen>
  );
}

export function Exchange() {
  const go = useGo();
  const s = useStore((x) => x);
  const [tab, setTab] = useState<'buy' | 'sell' | 'rates'>('buy');
  const [code, setCode] = useState('USD');
  const [text, setText] = useState('50');
  const [why, setWhy] = useState('travel');
  const [file, setFile] = useState(false);
  const [into, setInto] = useState<AccountId>(s.main);
  const r = RATES.find((x) => x.code === code)!;
  const amount = parseMoney(text);
  const buying = divide(amount * r.sell, 100);
  const selling = divide(amount * r.buy, 100);
  const p = usePayFrom(buying);
  const euro = code !== 'USD';
  const { seen } = useSeen();
  const low = tab === 'sell' && amount > usable(s, 'usd');
  const head = (label: string) => <><Select label={label} value={code} onChange={setCode} options={[{ id: 'USD', label: 'USD' }, { id: 'EUR', label: 'EUR' }]} /><Field need label="Amount" value={text} onChange={(t) => setText(typedMoney(t))} keys="decimal-pad" error={low ? (seen('usd') ? `You have ${money(usable(s, 'usd'))} USD to use.` : 'You have too little USD.') : undefined} /></>;
  const none = euro ? <Note action="Open a euro account" onAction={() => go.to('SavingsNew')}>You have no euro account yet.</Note> : null;
  return (
    <Screen title="Exchange" onBack={go.back}>
      <Tabs value={tab} onChange={setTab} items={[['buy', 'Buy'], ['sell', 'Sell'], ['rates', 'Rates']]} />
      <Panel id={tab}>
        {tab === 'buy' ? (
          <>
            <FormCard>{head('I want')}<Select need label="Reason" value={why} onChange={setWhy} options={[{ id: 'travel', label: 'Travel' }, { id: 'school', label: 'School abroad' }]} /><SampleFile label="Papers" value={file} onChange={setFile} /></FormCard>{none}
            <Pairs rows={[['Rate', money(r.sell)], ['You pay', `ETB ${money(buying)}`], ['Put in', 'US dollar savings'], ['Fee', '0.00']]} />
            <PayFrom pay={p} />
            <Button label="Continue" disabled={!amount || !p.ok || euro} onPress={() => go.to('Confirm', { intent: { kind: 'exchange', amount: buying, fee: 0, from: p.from!, into: 'usd', into_amount: amount, title: `Bought USD ${money(amount)}`, icon: 'banknote', to: 'US dollar savings', big: `USD ${money(amount)}`, sub: `for ETB ${money(buying)}`, rows: [['To', 'US dollar savings •••• 844'], ['You pay', `ETB ${money(buying)}`], ['Rate', money(r.sell)], ['Rate held for', '2 minutes']], button: 'Exchange now', done: 'Exchanged', doneText: 'in US dollar savings' } })} />
          </>
        ) : null}
        {tab === 'sell' ? (
          <>
            <FormCard>{head('I sell')}<Select label="Put in" value={into} onChange={setInto} options={payers(s).map((id) => ({ id, label: `${nameOf(s, id)} ${accountOf(id).tail}` }))} /></FormCard>{none}
            <Pairs rows={[['Rate', money(r.buy)], ['You get', `ETB ${money(selling)}`]]} />
            <Button label="Continue" disabled={!amount || low || euro} onPress={() => go.to('Confirm', { intent: { kind: 'exchange', amount, fee: 0, from: 'usd', into, into_amount: selling, title: `Sold USD ${money(amount)}`, icon: 'banknote', to: nameOf(s, into), big: `ETB ${money(selling)}`, sub: `for USD ${money(amount)}`, rows: [['To', `${nameOf(s, into)} ${accountOf(into).tail}`], ['Rate', money(r.buy)], ['Rate held for', '2 minutes']], button: 'Exchange now', done: 'Exchanged', doneText: `in ${nameOf(s, into)}` } })} />
          </>
        ) : null}
        {tab === 'rates' ? <Card pad={16} style={{ paddingVertical: 6 }}>{[['Currency', 'We buy', 'We sell'], ...RATES.map((x) => [`${x.code}, ${x.name}`, money(x.buy), money(x.sell)])].map((row, i) => <View key={row[0]} style={{ flexDirection: 'row', paddingVertical: 13, borderTopWidth: i ? 1 : 0, borderTopColor: color.line }}><Txt size={i ? 14.5 : 13.5} w={i ? 'semi' : 'regular'} c={i ? color.ink : color.sub} style={{ flex: 1.7 }}>{row[0]}</Txt><Txt size={i ? 14.5 : 13.5} nums right c={i ? color.ink : color.sub} style={{ flex: 1 }}>{row[1]}</Txt><Txt size={i ? 14.5 : 13.5} nums right c={i ? color.ink : color.sub} style={{ flex: 1 }}>{row[2]}</Txt></View>)}</Card> : null}
      </Panel>
      <Note>Sample rates, for the design only.</Note>
    </Screen>
  );
}

export function Charges() {
  const go = useGo();
  const open = useStore((s) => s.charge);
  const [tab, setTab] = useState<'due' | 'paid'>('due');
  return (
    <Screen title="Charges" onBack={go.back}>
      <Tabs value={tab} onChange={setTab} items={[['due', 'To pay'], ['paid', 'Paid']]} />
      <Panel id={tab}>
        {tab === 'due' ? (open ? <Group><Row icon="badge-percent" title="Passbook replacement" sub="Due 10 Jan 2027" value="50.00" onPress={() => go.to('Confirm', { choose: true, intent: { kind: 'charge', amount: 50_00, fee: 0, category: 'oth', title: 'Passbook replacement', icon: 'badge-percent', to: 'Binas Core', sub: 'ETB', rows: [['For', 'Passbook replacement'], ['Fee', '0.00'], ['Due', '10 Jan 2027']], button: 'Pay 50.00', done: 'Paid', doneText: 'passbook replacement' } })} /></Group> : <Card style={{ alignItems: 'center', gap: 8 }}><Bead icon="check" size={54} /><Txt w="display" size={20}>Nothing to pay</Txt><P center>You have no open charges.</P></Card>) : null}
        {tab === 'paid' ? <Group>{open ? null : <Row icon="badge-percent" title="Passbook replacement" sub={fullDay(TODAY)} value="50.00" />}<Row icon="badge-percent" title="Membership fee" sub="4 Feb 2023" value="200.00" /><Row icon="badge-percent" title="Loan processing fee" sub="15 Jul 2026" value="600.00" /></Group> : null}
      </Panel>
    </Screen>
  );
}

export function People() {
  const go = useGo();
  const people = useStore((s) => s.people);
  const [q, setQ] = useState('');
  const rows = people.filter((p) => p.name.toLowerCase().includes(q.trim().toLowerCase()));
  return (
    <Screen title="Beneficiaries" onBack={go.back} actions={[{ icon: 'plus', label: 'Add', onPress: () => go.to('PersonNew') }]}>
      <Search value={q} onChange={setQ} placeholder="Name" />
      {rows.length ? <Group>{rows.map((p) => <Row key={p.id} letters={initials(p.name)} title={p.name} sub={`${p.number}, ${p.office}`} value={money(p.limit)} onPress={() => go.to('PersonDetail', { id: p.id })} />)}</Group> : <P center>Nobody found.</P>}
      <P>The amount is your limit for each transfer.</P>
    </Screen>
  );
}
export function PersonDetail() {
  const go = useGo();
  const { id } = useParams('PersonDetail');
  const p = useStore((s) => s.people).find((x) => x.id === id);
  if (!p) return <Screen title="Beneficiary" onBack={go.back}><P center>This person is not in your list any more.</P></Screen>;
  return (
    <Screen title={p.name} onBack={go.back}>
      <View style={{ alignItems: 'center' }}><Ring size={84}>{initials(p.name)}</Ring></View>
      <Pairs rows={[['Account', p.number], ['Type', p.kind], ['Office', p.office], ['Limit', money(p.limit)]]} />
      <Buttons><Button label="Send money" onPress={() => go.to('Send', { person: p.id })} /><Button kind="plain" label="Change limit" onPress={() => go.to('PersonNew', { id: p.id })} /><Button kind="danger" label="Remove" onPress={() => { set((s) => ({ people: s.people.filter((x) => x.id !== p.id) })); go.back(); }} /></Buttons>
    </Screen>
  );
}
export function PersonNew() {
  const go = useGo();
  const params = useParams('PersonNew');
  const old = getState().people.find((x) => x.id === params.id);
  const [f, setF] = useState({ kind: old?.kind ?? 'Savings', number: old?.number ?? '', office: old?.office ?? 'Bole', name: old?.name ?? '', limit: old ? money(old.limit) : '5,000.00' });
  const ok = f.number.length === 9 && f.name.trim().length > 2 && parseMoney(f.limit) > 0;
  const save = () => {
    const p = { id: old?.id ?? `p${Date.now()}`, name: f.name.trim(), number: f.number, office: f.office, limit: parseMoney(f.limit), kind: f.kind as 'Savings' | 'Loan' };
    set((s) => ({ people: old ? s.people.map((x) => (x.id === old.id ? p : x)) : [...s.people, p] }));
    go.back();
  };
  return (
    <Screen title={old ? 'Change limit' : 'Add beneficiary'} onBack={go.back}>
      <FormCard>
        <Select need label="Account type" value={f.kind} onChange={(kind) => setF({ ...f, kind })} options={[{ id: 'Savings', label: 'Savings' }, { id: 'Loan', label: 'Loan' }]} />
        <Field need label="Account number" value={f.number} onChange={old ? undefined : (t) => setF({ ...f, number: t.replace(/\D/g, '').slice(0, 9) })} keys="number-pad" hint="9 digits" />
        <Select need label="Office" value={f.office} onChange={(office) => setF({ ...f, office })} options={[{ id: 'Bole', label: 'Bole' }, { id: 'Merkato', label: 'Merkato' }]} />
        <Field need label="Name" value={f.name} onChange={old ? undefined : (name) => setF({ ...f, name })} caps="words" />
        <Field need label="Transfer limit" value={f.limit} onChange={(t) => setF({ ...f, limit: typedMoney(t) })} keys="decimal-pad" />
      </FormCard>
      <Buttons><Button label="Save" disabled={!ok} onPress={save} />{old ? null : <Button kind="plain" icon="qr-code" label="Preview: fill from a sample code" onPress={() => setF({ ...f, number: '000000752', name: 'Hana Mulugeta' })} />}</Buttons>
    </Screen>
  );
}
