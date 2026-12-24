import React, { useMemo, useState } from 'react';
import { View, useWindowDimensions } from 'react-native';
import { addMonths, dayNumber, daysInMonth, fullDay, inCurrency, money, monthName, shortDay, signed, weekday, type Day } from '@binas/format';
import { Bead, Button, Buttons, Card, CardThumb, DOTS, Eye, Field, Figure, FormCard, Group, H, Icon, IconGrid, LOOKS, MoneyTxt, NightBox, Note, P, Pairs, Panel, Radio, Row, Screen, Select, Sheet, Switch, Tabs, Tap, TextLink, Txt, color, isLight, tick, type LookName } from '@binas/ui-mobile';
import { ACCOUNTS, CATEGORIES, FIRST_DAY, TODAY, type AccountId, type CategoryId } from '../../data/sample';
import { statement } from '../../data/rules';
import { accountOf, lineSub, nameOf, payers, set, setLineCategory, showBanner, usable, useSeen, useStore, type State } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { CategoryRow, CategorySheet } from '../payments/PaySheets';
import { LineTop } from '../payments/Receipt';
import { share } from '../share';
import { LinearGradient } from 'expo-linear-gradient';
import { AccountTile, CardRow } from './AccountTile';

export function Account() {
  const go = useGo();
  const { id } = useParams('Account');
  const s = useStore((x) => x);
  const a = accountOf(id);
  const usd = a.currency === 'USD';
  const { seen, flip } = useSeen();
  const linesKey = `lines-${id}` as const;
  const [tab, setTab] = useState<'lines' | 'facts' | 'change'>('lines');
  const [why, setWhy] = useState('');
  const [sent, setSent] = useState(false);
  const lines = s.lines.filter((l) => l.account === id);
  return (
    <Screen title={nameOf(s, id)} onBack={go.back} hero={<Figure label="Balance" eye={<Eye on={seen(id)} of="the balance" tone="onDark" onPress={() => flip(id)} />} value={<MoneyTxt w="display" size={usd ? (isLight() ? 29 : 36) : 42} hidden={!seen(id)} c={color.white} value={s.balances[id]} prefix={usd ? 'USD ' : ''} />} facts={[['Can use', seen(id) ? money(usable(s, id)) : DOTS], ['Interest', usd ? '1%' : '7%']]} />}>
      <IconGrid cells={usd
        ? [{ icon: 'banknote', label: 'Exchange', onPress: () => go.to('Exchange') }, { icon: 'file-down', label: 'Statement', onPress: () => go.to('Statement', { id }) }, { icon: 'wallet-cards', label: 'Card', onPress: () => go.to('Card', { id }) }]
        : [{ icon: 'arrow-left-right', label: 'Transfer', onPress: () => go.to('Send', { from: id }) }, { icon: 'plus', label: 'Add money', onPress: () => go.to('Send', { tab: 'own' }) }, { icon: 'qr-code', label: 'QR code', onPress: () => go.to('Qr') }, { icon: 'file-down', label: 'Statement', onPress: () => go.to('Statement', { id }) }]} />
      <Tabs value={tab} onChange={setTab} items={[['lines', 'Transactions'], ['facts', 'Details'], ['change', 'Change']]} />
      <Panel id={tab}>
        {tab === 'lines' ? <H eye={<Eye on={seen(linesKey)} of="the amounts of the transactions" onPress={() => flip(linesKey)} />}>Latest</H> : null}
        {tab === 'lines' ? <Group>{lines.slice(0, 12).map((l) => <Row key={l.id} icon={l.icon} title={l.title} sub={l.day === TODAY ? `Today, ${l.time ?? ''}` : fullDay(l.day)} value={seen(linesKey) ? signed(l.amount) : DOTS} valueColor={l.amount > 0 && seen(linesKey) ? color.good : undefined} chip={l.hold ? ['wait', 'On hold'] : undefined} onPress={() => go.to('Line', { id: l.id })} />)}</Group> : null}
        {tab === 'lines' && lines.length > 12 ? <Button kind="plain" icon="file-text" label="See older lines" onPress={() => go.to('Statement', { id })} /> : null}
        {tab === 'facts' ? <Pairs rows={[['Number', a.number], ['Opened', fullDay(FIRST_DAY)], ['Interest', usd ? '1%, monthly' : '7%, monthly'], ['Minimum balance', usd ? '5.00' : '50.00'], ['Product', a.product], ['Status', 'Active']]} /> : null}
        {tab === 'change' ? <><FormCard><Select label="Ask to move to" value="c" options={[{ id: 'c', label: 'Compulsory savings' }]} onChange={() => {}} /><Field label="Reason" value={why} onChange={setWhy} lines={3} /></FormCard>{sent ? <Note>Your request is with the branch. You get a message with the answer.</Note> : null}<Buttons><Button label={sent ? 'Withdraw request' : 'Send request'} kind={sent ? 'plain' : 'main'} disabled={!sent && !why.trim()} onPress={() => setSent(!sent)} /></Buttons></> : null}
      </Panel>
    </Screen>
  );
}

export function Cards() {
  const go = useGo();
  const s = useStore((x) => x);
  const [tab, setTab] = useState<'cards' | 'order'>('cards');
  const Way = ({ on, icon, title, sub, press }: { on: boolean; icon: 'wallet-cards' | 'circle-question-mark'; title: string; sub: string; press: () => void }) => (
    <Tap onPress={() => { tick(); press(); }} role="radio" state={{ selected: on }} label={title} style={{ flex: 1, minHeight: 124, padding: 14, gap: 7, borderRadius: 18, borderWidth: on ? 2 : 1.5, borderColor: on ? color.deep : '#DDE3F0', backgroundColor: on ? '#F5F8FF' : color.white }}><Icon name={icon} size={32} /><Txt size={15} w="semi">{title}</Txt><Txt size={13.5} c={color.sub}>{sub}</Txt></Tap>
  );
  const move = (id: AccountId, by: number) => { tick(); const o = [...s.order]; const i = o.indexOf(id); const k = i + by; if (k < 0 || k >= o.length) return; [o[i], o[k]] = [o[k]!, o[i]!]; set({ order: o }); };
  return (
    <Screen title="My cards" onBack={go.back} actions={[{ icon: 'plus', label: 'Open an account', onPress: () => go.to('Apply') }]}>
      <Tabs value={tab} onChange={setTab} items={[['cards', 'Cards'], ['order', 'Order on Home']]} />
      {tab === 'cards' ? (
        <Panel id="cards">
          <H>When I pay</H>
          <View style={{ flexDirection: 'row', gap: 12 }}>
            <Way on={!s.ask} icon="wallet-cards" title="Use my default" sub={`${nameOf(s, s.main)} ${accountOf(s.main).tail}`} press={() => set({ ask: false })} />
            <Way on={s.ask} icon="circle-question-mark" title="Ask me each time" sub="I choose the card for each payment" press={() => set({ ask: true })} />
          </View>
          <H>Can pay</H><Group>{payers(s).map((id) => <CardRow key={id} id={id} />)}</Group>
          <H>Cannot pay</H><Group>{s.order.filter((id) => accountOf(id).use !== 'pay').map((id) => <CardRow key={id} id={id} />)}</Group>
          <Group><Row icon="folder" title="Pocket" sub="The total of the accounts you pick" onPress={() => go.to('Pocket')} /></Group>
        </Panel>
      ) : (
        <Panel id="order">
          <P>Choose the order of your cards and which ones show on Home. Hidden cards still work.</P>
          <Group>
            {s.order.map((id, i) => (
              <View key={id} style={{ flexDirection: 'row', alignItems: 'center', gap: 10, minHeight: 68 }}>
                <CardThumb look={s.look[id]} size={48} /><Txt w="semi" size={14.5} style={{ flex: 1 }}>{nameOf(s, id)}</Txt>
                <Tap onPress={() => move(id, -1)} disabled={i === 0} label={`Move ${nameOf(s, id)} up`} style={{ width: 36, height: 46, alignItems: 'center', justifyContent: 'center', opacity: i ? 1 : 0.3 }}><Icon name="arrow-up" size={21} /></Tap>
                <Tap onPress={() => move(id, 1)} disabled={i === s.order.length - 1} label={`Move ${nameOf(s, id)} down`} style={{ width: 36, height: 46, alignItems: 'center', justifyContent: 'center', opacity: i < s.order.length - 1 ? 1 : 0.3 }}><Icon name="arrow-down" size={21} /></Tap>
                <Switch label={`Show ${nameOf(s, id)} on Home`} value={!s.hidden.includes(id)} onChange={(on) => set({ hidden: on ? s.hidden.filter((x) => x !== id) : [...s.hidden, id] })} />
              </View>
            ))}
          </Group>
        </Panel>
      )}
    </Screen>
  );
}

export function CardPage() {
  const go = useGo();
  const { id } = useParams('Card');
  const s = useStore((x) => x);
  const { width } = useWindowDimensions();
  const a = accountOf(id);
  const pays = a.use === 'pay';
  const main = !s.ask && s.main === id;
  const off = s.blocked.includes(id);
  const Line = ({ icon, title, sub, on, change }: { icon: 'shield-check' | 'send' | 'house'; title: string; sub: string; on: boolean; change: (v: boolean) => void }) => <Row icon={icon} title={title} sub={sub} right={<Switch label={title} value={on} onChange={change} />} />;
  return (
    <Screen title="Card" onBack={go.back}>
      <AccountTile id={id} width={width - 36} />
      <IconGrid cells={[
        pays ? { icon: 'arrow-left-right', label: 'Move money', onPress: () => go.to('Send', { tab: 'own', from: id }) } : id === 'usd' ? { icon: 'banknote', label: 'Exchange', onPress: () => go.to('Exchange') } : id === 'loan' ? { icon: 'hand-coins', label: 'Pay loan', onPress: () => go.to('Repay') } : { icon: 'plus', label: 'Add money', onPress: () => (id === 'sha' ? go.to('SharesNew') : go.to('Send', { tab: 'own' })) },
        { icon: 'qr-code', label: 'QR code', onPress: () => go.to('Qr') }, { icon: 'file-down', label: 'Statement', onPress: () => go.to('Statement', { id: id === 'sha' ? undefined : id }) },
        { icon: 'info', label: 'Details', onPress: () => (id === 'loan' ? go.to('Loan') : id === 'dep' || id === 'sch' ? go.to('Deposit', { id }) : id === 'sha' ? go.to('Shares') : go.to('Account', { id })) },
      ]} />
      <Group>
        {pays ? <Line icon="shield-check" title={main ? 'Your default card' : 'Make it the default card'} sub={main ? 'Payments come from here by themselves' : 'Payments then come from here by themselves'} on={main} change={() => { if (!off) set({ main: id, ask: false }); }} /> : null}
        {pays ? <Line icon="send" title="Use for payments" sub={main ? 'Choose another default card first' : off ? 'Off. Money can still come in' : 'On. You can choose it when you pay'} on={!off} change={(v) => { if (!main) set({ blocked: v ? s.blocked.filter((x) => x !== id) : [...s.blocked, id] }); }} /> : null}
        <Line icon="house" title="Show on Home" sub="You can hide it and it still works" on={!s.hidden.includes(id)} change={(v) => set({ hidden: v ? s.hidden.filter((x) => x !== id) : [...s.hidden, id] })} />
      </Group>
      {pays ? null : <Note>{`${a.why}. It cannot be your default card.`}</Note>}
      <FormCard>
        <Field label="Name on the card" value={s.nick[id] ?? a.name} onChange={(t) => set({ nick: { ...s.nick, [id]: t.slice(0, 24) } })} hint="Only you see this name." caps="words" />
        <View style={{ gap: 10 }}><Txt size={13.5} w="semi">Color</Txt>
          <View style={{ flexDirection: 'row', justifyContent: 'space-between' }}>
            {(Object.keys(LOOKS) as LookName[]).map((l) => <Tap key={l} onPress={() => { tick(); set({ look: { ...s.look, [id]: l } }); }} role="radio" state={{ selected: s.look[id] === l }} label={l} to={0.88} style={{ padding: 3, borderRadius: 26, borderWidth: 2, borderColor: s.look[id] === l ? color.deep : 'transparent' }}><LinearGradient colors={LOOKS[l].colors} start={{ x: 0, y: 0 }} end={{ x: 1, y: 1 }} style={{ width: 40, height: 40, borderRadius: 20, borderWidth: 1, borderColor: '#D5DDEE' }} /></Tap>)}
          </View>
        </View>
      </FormCard>
    </Screen>
  );
}

export function Deposit() {
  const go = useGo();
  const { id } = useParams('Deposit');
  const s = useStore((x) => x);
  const dep = id === 'dep';
  const { seen, flip } = useSeen();
  return (
    <Screen title={nameOf(s, id)} onBack={go.back} hero={<Figure label={dep ? 'Deposit' : 'Saved so far'} eye={<Eye on={seen(id)} of="the amount" tone="onDark" onPress={() => flip(id)} />} value={<MoneyTxt hidden={!seen(id)} w="display" size={42} c={color.white} value={s.balances[id]} />} facts={dep ? [['At the end', seen(id) ? '4,400,000.00' : DOTS], ['Ends', '1 Sep 2027']] : [['Each month', '500,000.00'], ['Ends', '1 Sep 2027']]} />}>
      <Card style={{ gap: 14 }}><Txt w="display" size={20}>Details</Txt><Pairs bare rows={[['Number', accountOf(id).number], ['Interest', dep ? '10% a year' : '8% a year'], ['Started', dep ? '1 Sep 2026' : '1 Oct 2026'], ['At the end', 'Moves to savings'], ['Closing early', '2% penalty']]} /></Card>
      <Buttons>{dep ? null : <Button label="Add money" onPress={() => go.to('Send', { tab: 'own' })} />}<Button kind="plain" icon="file-text" label="Mini statement" onPress={() => go.to('Statement', { id })} /></Buttons>
    </Screen>
  );
}
export function Shares() {
  const go = useGo();
  const n = useStore((s) => s.balances.sha);
  const { seen, flip } = useSeen();
  const on = seen('sha');
  const show = (text: string) => (on ? text : DOTS);
  return (
    <Screen title="Member shares" onBack={go.back} hero={<Figure label="Value" eye={<Eye on={on} of="the value" tone="onDark" onPress={() => flip('sha')} />} value={show(money(n))} facts={[['Shares', show(money(n / 100).slice(0, -3))], ['Price', '100.00']]} />}>
      <Group><Row icon="pie-chart" title="Bought shares" sub="10 Jan 2025" value={show('500,000.00')} /><Row icon="pie-chart" title="Bought shares" sub="4 Feb 2023" value={show('2,000,000.00')} /><Row icon="percent" title="Dividend" sub="Jul 2025 to Jun 2026" value={show('+187,500.00')} valueColor={on ? color.good : undefined} /></Group>
      <Button label="Buy more shares" onPress={() => go.to('SharesNew')} />
    </Screen>
  );
}
export function Pocket() {
  const go = useGo();
  const s = useStore((x) => x);
  const rest = ACCOUNTS.filter((a) => a.currency === 'ETB' && a.id !== 'loan' && !s.pocket.includes(a.id));
  const [pick, setPick] = useState<AccountId | ''>('');
  const now = rest.some((a) => a.id === pick) ? (pick as AccountId) : rest[0]?.id;
  const { seen, flip } = useSeen();
  const [taking, setTaking] = useState(false);
  return (
    <Screen title="Pocket" onBack={go.back}>
      <P>Keep the accounts you use most in one place.</P>
      <NightBox><Figure label="Total in pocket" eye={<Eye on={seen('pocket')} of="the total in pocket" tone="onDark" onPress={() => flip('pocket')} />} value={<MoneyTxt hidden={!seen('pocket')} w="display" size={40} c={color.white} value={s.pocket.reduce((t, id) => t + s.balances[id], 0)} />} facts={[['Accounts', String(s.pocket.length)]]} /></NightBox>
      <Group>{s.pocket.map((id) => <Row key={id} lead={<CardThumb look={s.look[id]} />} title={nameOf(s, id)} sub={accountOf(id).number} amount={taking ? undefined : seen(id) ? money(s.balances[id]) : DOTS} right={taking ? <Icon name="delete" tone="red" size={28} /> : <Eye on={seen(id)} of={`the amount of ${nameOf(s, id)}`} onPress={() => flip(id)} />} onPress={() => (taking ? set({ pocket: s.pocket.filter((x) => x !== id) }) : go.to('Card', { id }))} />)}</Group>
      {now ? <FormCard><Select label="Add account" value={now} options={rest.map((a) => ({ id: a.id, label: nameOf(s, a.id), sub: a.tail }))} onChange={setPick} /></FormCard> : null}
      <Buttons>{now ? <Button label="Add to pocket" onPress={() => set({ pocket: [...s.pocket, now] })} /> : null}{s.pocket.length ? <Button kind={taking ? 'plain' : 'danger'} label={taking ? 'Done' : 'Remove an account'} onPress={() => setTaking(!taking)} /> : null}</Buttons>
    </Screen>
  );
}


export function Statement() {
  const go = useGo();
  const s = useStore((x) => x);
  const start = useParams('Statement').id;
  const { seen, flip } = useSeen();
  const open = seen('statement');
  const show = (text: string) => (open ? text : DOTS);
  const [id, setId] = useState<AccountId>(start ?? s.main);
  const loan = id === 'loan';
  const [from, setFrom] = useState<Day>(loan ? '2026-07-15' : '2026-12-01');
  const [to, setTo] = useState<Day>(TODAY);
  const [side, setSide] = useState<'from' | 'to' | null>(null);
  const [sheet, setSheet] = useState<'account' | 'pdf' | null>(null);
  const [word, setWord] = useState('');
  const wrong = from > to;
  const long = !wrong && dayNumber(to) - dayNumber(from) > 366;
  const st = useMemo(() => statement(s.lines, id, s.balances[id], from, to), [s.lines, s.balances, id, from, to]);
  const cur = accountOf(id).currency;
  const bad = wrong || long;
  const quick: [string, string, Day, Day][] = [['m', 'This month', '2026-12-01', TODAY], ['w', '7 days', '2026-12-17', TODAY], ['l', 'Last month', '2026-11-01', '2026-11-30'], ['q', '3 months', '2026-09-24', TODAY], ['y', 'This year', '2026-01-01', TODAY]];
  const on = quick.find((q) => q[2] === from && q[3] === to)?.[0] ?? '';
  const choose = (a: AccountId) => { setId(a); setFrom(a === 'loan' ? '2026-07-15' : a === 'dep' ? '2026-09-01' : '2026-12-01'); setTo(TODAY); setSheet(null); };
  const file = `Statement ${nameOf(s, id)} ${accountOf(id).tail}, ${fullDay(from)} to ${fullDay(to)}`;
  const DayBox = ({ which, label, day }: { which: 'from' | 'to'; label: string; day: Day }) => (
    <Tap onPress={() => { tick(); setSide(side === which ? null : which); }} state={{ expanded: side === which }} label={`${label}, ${fullDay(day)}`} style={{ flex: 1, flexDirection: 'row', alignItems: 'center', gap: 9, minHeight: 68, paddingHorizontal: 12, borderRadius: 18, borderWidth: side === which ? 2 : 1.5, borderColor: side === which ? color.deep : '#DDE3F0', backgroundColor: side === which ? '#F5F8FF' : color.white }}><Icon name="calendar" size={27} /><View><Txt size={13} c={color.sub}>{label}</Txt><Txt size={15} w="semi" nums>{fullDay(day)}</Txt></View></Tap>
  );
  return (
    <Screen title="Mini statement" onBack={go.back} hero={<Figure label={bad ? 'Choose the dates' : `${loan ? 'You owe on' : 'Balance on'} ${fullDay(to)}`} eye={bad ? undefined : <Eye on={open} of="the amounts of the statement" tone="onDark" onPress={() => flip('statement')} />} value={bad ? '•••' : show(inCurrency(st.close, cur))} facts={[['At the start', bad ? '•••' : show(money(st.open))], [loan ? 'Paid out' : 'Money in', bad ? '•••' : show(money(st.in))], [loan ? 'Paid back' : 'Money out', bad ? '•••' : show(money(st.out))]]} />}>
      <Group><Row lead={<CardThumb look={s.look[id]} />} title={nameOf(s, id)} sub={accountOf(id).tail} right={<View style={{ flexDirection: 'row', alignItems: 'center', gap: 3 }}><Txt size={14} w="semi" c={color.deep}>Change</Txt><Icon name="chevron-right" size={16} /></View>} onPress={() => setSheet('account')} /></Group>
      <View style={{ flexDirection: 'row', gap: 10 }}><DayBox which="from" label="From" day={from} /><DayBox which="to" label="To" day={to} /></View>
      {side ? <Calendar key={side} title={side === 'from' ? 'First day' : 'Last day'} from={from} to={to} at={side === 'from' ? from : to} onPick={(d) => { if (side === 'from') { setFrom(d); setSide(d > to ? 'to' : null); } else { setTo(d); setSide(null); } }} /> : null}
      <Tabs value={on} onChange={(q) => { const x = quick.find((y) => y[0] === q)!; setFrom(x[2]); setTo(x[3]); setSide(null); }} items={quick.map((q) => [q[0], q[1]])} />
      {bad ? <Note kind="bad">{wrong ? 'The first day is after the last day. Change one of them.' : 'One statement can have 12 months at most. Choose a shorter time.'}</Note> : null}
      {!bad ? (
        <Panel id={`${id}${from}${to}`}>
          <View style={{ flexDirection: 'row', alignItems: 'baseline', justifyContent: 'space-between' }}><Txt w="display" size={20}>Lines</Txt><Txt size={13} c={color.sub}>{st.rows.length ? `${st.rows.length} ${st.rows.length === 1 ? 'line' : 'lines'}, balance below` : ''}</Txt></View>
          {st.rows.length ? (
            <Group>
              <Edge label={`At the end, ${fullDay(to)}`} value={show(money(st.close))} />
              {st.rows.map((l) => <Row key={l.id} icon={l.icon} title={l.title} sub={`${shortDay(l.day)}, ${l.note}`} value={show(signed(l.amount))} valueColor={open && l.amount > 0 && !loan ? color.good : undefined} under={show(money(l.after))} onPress={() => go.to('Line', { id: l.id })} />)}
              <Edge label={`At the start, ${fullDay(from)}`} value={show(money(st.open))} />
            </Group>
          ) : <Card style={{ alignItems: 'center', gap: 8 }}><Bead icon="calendar" size={54} /><Txt w="display" size={20}>No lines in these days</Txt><P center>{`Nothing moved from ${fullDay(from)} to ${fullDay(to)}. Your balance did not change. You can still save the statement.`}</P></Card>}
        </Panel>
      ) : null}
      <Buttons><Button icon="download" label="Save as PDF" disabled={bad} onPress={() => setSheet('pdf')} /><Button kind="plain" icon="share-2" label="Share" disabled={bad} onPress={() => share(`${file}\nAt the start: ${money(st.open)}\nIn: ${money(st.in)}\nOut: ${money(st.out)}\nAt the end: ${money(st.close)}\n(Sample from the Binas Core preview)`)} /></Buttons>
      <View><P>Need it on paper with a stamp? Ask at a branch. The fee is 50.00.</P><TextLink onPress={() => go.to('Branches')}>See the branches</TextLink></View>
      <Sheet open={sheet === 'account'} onClose={() => setSheet(null)} title="Which account?">
        <Group>{(['day', 'sav', 'biz', 'usd', 'loan', 'dep', 'sch'] as AccountId[]).map((a) => <Row key={a} lead={<CardThumb look={s.look[a]} />} title={nameOf(s, a)} sub={`${accountOf(a).product}, ${accountOf(a).tail}`} right={<Radio on={a === id} />} onPress={() => choose(a)} />)}</Group>
      </Sheet>
      <Sheet open={sheet === 'pdf'} onClose={() => setSheet(null)} title="Your statement is ready" sub={file}>
        <Field need label="Password for the file" value={word} onChange={setWord} secret hint="The file opens only with this password. A bank or an office can check the number on our website." />
        <Buttons>
          <Button icon="download" label="Save on this phone" disabled={word.length < 4} onPress={() => { setSheet(null); setWord(''); showBanner('Statement', 'Preview: the real app saves a PDF here.', 'file-down'); }} />
          <Button kind="plain" icon="message-square" label="Send to my email" disabled={word.length < 4} onPress={() => { setSheet(null); setWord(''); showBanner('Statement', 'Preview: no email is sent.', 'file-down'); }} />
        </Buttons>
      </Sheet>
    </Screen>
  );
}
const Edge = ({ label, value }: { label: string; value: string }) => <View style={{ flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center', minHeight: 50 }}><Txt size={14} c={color.sub}>{label}</Txt><Txt size={15} w="bold" nums>{value}</Txt></View>;

function Calendar({ title, from, to, at, onPick }: { title: string; from: Day; to: Day; at: Day; onPick: (d: Day) => void }) {
  const [month, setMonth] = useState(at.slice(0, 7));
  const lead = weekday(`${month}-01`);
  const n = daysInMonth(month);
  const cells = Array.from({ length: Math.ceil((lead + n) / 7) * 7 }, (_, i) => { const d = i - lead + 1; return d > 0 && d <= n ? `${month}-${String(d).padStart(2, '0')}` : ''; });
  const first = month <= FIRST_DAY.slice(0, 7);
  const last = month >= TODAY.slice(0, 7);
  const Arrow = ({ by, off }: { by: number; off: boolean }) => <Tap onPress={() => { tick(); setMonth(addMonths(month, by)); }} disabled={off} label={by < 0 ? 'Month before' : 'Next month'} style={{ width: 44, height: 44, borderRadius: 22, borderWidth: 1, borderColor: '#DDE3F0', alignItems: 'center', justifyContent: 'center', opacity: off ? 0.3 : 1 }}><View style={by < 0 ? { transform: [{ scaleX: -1 }] } : undefined}><Icon name="chevron-right" size={20} /></View></Tap>;
  return (
    <Card pad={14} style={{ gap: 10 }}>
      <View style={{ flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between' }}><Arrow by={-1} off={first} /><View style={{ alignItems: 'center' }}><Txt size={13} c={color.sub}>{title}</Txt><Txt w="display" size={20}>{monthName(month)}</Txt></View><Arrow by={1} off={last} /></View>
      <View style={{ flexDirection: 'row' }}>{['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su'].map((d) => <View key={d} style={{ flex: 1 }}><Txt size={12.5} w="semi" c={color.sub} center>{d}</Txt></View>)}</View>
      {Array.from({ length: cells.length / 7 }, (_, r) => (
        <View key={r} style={{ flexDirection: 'row' }}>
          {cells.slice(r * 7, r * 7 + 7).map((d, i) => {
            if (!d) return <View key={i} style={{ flex: 1, height: 44 }} />;
            const off = d > TODAY || d < FIRST_DAY;
            const edge = d === from || d === to;
            const mid = d > from && d < to;
            return <Tap key={d} disabled={off} onPress={() => { tick(); onPick(d); }} label={fullDay(d)} state={{ selected: edge }} to={0.9} style={{ flex: 1, height: 44, alignItems: 'center', justifyContent: 'center', borderRadius: edge ? 14 : mid ? 0 : 14, backgroundColor: edge ? color.deep : mid ? '#E9EFFC' : 'transparent' }}><Txt size={15.5} w={edge ? 'bold' : 'medium'} nums c={edge ? color.white : off ? '#A3ACC4' : color.ink}>{String(Number(d.slice(8)))}</Txt></Tap>;
          })}
        </View>
      ))}
    </Card>
  );
}

export function Activity() {
  const go = useGo();
  const s = useStore((x) => x);
  const [tab, setTab] = useState<'all' | 'in' | 'out'>('all');
  const [card, setCard] = useState<AccountId | 'all'>('all');
  const [cat, setCat] = useState<CategoryId | 'all'>('all');
  const [n, setN] = useState(15);
  const { seen, flip } = useSeen();
  const open = seen('activity');
  const rows = s.lines.filter((l) => l.account !== 'loan' && l.account !== 'dep' && (card === 'all' || l.account === card) && (cat === 'all' || l.category === cat) && (tab === 'all' || (tab === 'in' ? l.amount > 0 : l.amount < 0)));
  return (
    <Screen title="Activity" onBack={go.back} actions={[{ icon: open ? 'eye' : 'eye-off', label: open ? 'Hide amounts' : 'Show amounts', onPress: () => { tick(); flip('activity'); } }]}>
      <Group><Row icon="file-text" title="Mini statement" sub="One account, from a date to a date" onPress={() => go.to('Statement')} /></Group>
      <Tabs value={tab} onChange={(t) => { setTab(t); setN(15); }} items={[['all', 'All'], ['in', 'Money in'], ['out', 'Money out']]} />
      <FormCard>
        <Select label="Card" value={card} onChange={setCard} options={[{ id: 'all', label: 'All cards' }, ...payers(s).map((id) => ({ id, label: `${nameOf(s, id)} ${accountOf(id).tail}` }))]} />
        <Select label="Category" value={cat} onChange={setCat} options={[{ id: 'all', label: 'All' }, ...CATEGORIES.map((c) => ({ id: c.id, label: c.name }))]} />
      </FormCard>
      <Panel id={`${tab}${card}${cat}`}>
        {rows.length ? <Group>{rows.slice(0, n).map((l) => <Row key={l.id} icon={l.icon} title={l.title} sub={lineSub(l)} value={open ? signed(l.amount) : DOTS} valueColor={open && l.amount > 0 ? color.good : undefined} chip={l.hold ? ['wait', 'On hold'] : undefined} onPress={() => go.to('Line', { id: l.id })} />)}</Group> : <P center>Nothing here yet.</P>}
        {rows.length > n ? <Button kind="plain" label="Show more" onPress={() => setN(n + 15)} /> : null}
      </Panel>
    </Screen>
  );
}

/** One line of an account, with its category. A payment in the wrong category can be moved here. */
export function LinePage() {
  const go = useGo();
  const { id } = useParams('Line');
  const s = useStore((x) => x) as State;
  const l = s.lines.find((x) => x.id === id);
  const [open, setOpen] = useState(false);
  if (!l) return <Screen title="Transaction" onBack={go.back}><P center>This line is not in the samples any more.</P></Screen>;
  const c = l.category;
  const rows: [string, string][] = [['Date', fullDay(l.day) + (l.time ? `, ${l.time}` : '')], [l.amount < 0 ? 'From' : 'To', `${nameOf(s, l.account)} ${accountOf(l.account).tail}`], ['About', l.note], ['Reference', l.reference]];
  const amount = inCurrency(Math.abs(l.amount), accountOf(l.account).currency);
  return (
    <Screen title={c ? 'Payment' : 'Transaction'} onBack={go.back}>
      <LineTop amount={amount} text={l.title} hold={l.hold} rows={rows} />
      {c ? <Card pad={0} style={{ paddingHorizontal: 16, paddingVertical: 2 }}><CategoryRow id={c} sub="Counted in this budget" onPress={() => setOpen(true)} /></Card> : null}
      <Buttons><Button icon="share-2" label="Share receipt" onPress={() => share(`${l.title}\n${amount}\n${rows.map((r) => r.join(': ')).join('\n')}\n(Sample from the Binas Core preview)`)} /><Button kind="plain" label="Report a problem" onPress={() => go.to('Report')} /></Buttons>
      <CategorySheet open={open} onClose={() => setOpen(false)} value={c} onPick={(k) => setLineCategory(l.id, k)} onBudgets={() => { setOpen(false); go.to('Budget'); }} />
    </Screen>
  );
}
