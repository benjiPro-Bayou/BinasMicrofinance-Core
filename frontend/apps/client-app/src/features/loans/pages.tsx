import React, { useState } from 'react';
import { View } from 'react-native';
import { addMonthsToDay, fullDay, money, parseMoney, shortDay, typedMoney } from '@binas/format';
import { LANGUAGES } from '@binas/languages';
import { Bar, Big, Button, Buttons, Card, Check, Chip, DOTS, Eye, Facts, Field, Figure, FormCard, Group, H, IconGrid, MoneyTxt, NightBox, Note, P, Pairs, Panel, Row, SampleFile, Screen, Select, StepPills, Steps, Tabs, TextLink, Txt, color, tick } from '@binas/ui-mobile';
import { LOAN_PRINCIPAL, SCHEDULE, TODAY, type AccountId } from '../../data/sample';
import { divide, loanCost } from '../../data/rules';
import { accountOf, nameOf, nextPayment, now, payers, set, showBanner, usable, useSeen, useStore, type Application } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { PayFrom, PinSheet, usePayFrom } from '../payments/PaySheets';
import { share } from '../share';

const stamp = () => `23 Dec 2026, ${now()}`;
const apply = (title: string, kind: Application['kind'] = 'other') => set((s) => ({ applications: [{ id: `a${Date.now()}`, title, status: 'Pending', day: stamp(), kind }, ...s.applications] }));

export function Loan() {
  const go = useGo();
  const s = useStore((x) => x);
  const next = nextPayment(s);
  const owe = s.balances.loan;
  const later = SCHEDULE.slice(s.loanPaid).reduce((t, r) => t + r.amount, 0);
  const { seen, flip } = useSeen();
  const show = (text: string) => (seen('loan') ? text : DOTS);
  const share1 = (LOAN_PRINCIPAL - owe) / LOAN_PRINCIPAL;
  return (
    <Screen title={nameOf(s, 'loan')} onBack={go.back} hero={<Figure label="You owe" eye={<Eye on={seen('loan')} of="what you owe" tone="onDark" onPress={() => flip('loan')} />} value={<MoneyTxt hidden={!seen('loan')} w="display" size={42} c={color.white} value={owe} />} facts={[[next ? `Next, ${shortDay(next.day)}` : 'Next', next ? money(next.amount) : 'None'], ['Paid', `${s.loanPaid} of 12`]]} />}>
      <Card style={{ gap: 12 }}>
        <View style={{ flexDirection: 'row', justifyContent: 'space-between' }}><Txt size={14} c={color.sub}>Of the loan paid back</Txt><Txt size={14.5} w="semi">{`${(Math.floor(share1 * 1000) / 10).toFixed(1)}%`}</Txt></View>
        <Bar value={share1} />
        {owe ? <Facts bare rows={[['Close the loan today', `${show(money(owe))}, and the interest since 15 Dec`], [`${12 - s.loanPaid} payments left, with interest`, show(money(later))]]} /> : <P>The loan is paid back. Thank you.</P>}
      </Card>
      {owe ? <Button label="Pay loan" onPress={() => go.to('Repay')} /> : null}
      <IconGrid cells={[{ icon: 'calendar', label: 'Schedule', onPress: () => go.to('Schedule') }, { icon: 'file-text', label: 'Statement', onPress: () => go.to('Statement', { id: 'loan' }) }, { icon: 'info', label: 'Summary', onPress: () => go.to('LoanSummary') }, { icon: 'qr-code', label: 'Loan QR', onPress: () => go.to('Qr') }]} />
      <Group><Row icon="badge-percent" title="Charges" sub={s.charge ? '1 to pay' : 'None due'} onPress={() => go.to('Charges')} /><Row icon="shield-check" title="Guarantors" sub="Bekele Worku" onPress={() => go.to('Guarantors')} /></Group>
    </Screen>
  );
}
export function Repay() {
  const go = useGo();
  const s = useStore((x) => x);
  const next = nextPayment(s);
  const owe = s.balances.loan;
  const [way, setWay] = useState('card');
  const [what, setWhat] = useState<'next' | 'whole' | 'other'>('next');
  const [text, setText] = useState('');
  const amount = what === 'next' ? (next?.amount ?? 0) : what === 'whole' ? owe : parseMoney(text);
  const p = usePayFrom(amount);
  const { seen, flip } = useSeen();
  const show = (text: string) => (seen('loan') ? text : DOTS);
  const tooMuch = what === 'other' && amount > owe;
  if (!next || !owe) return <Screen title="Pay loan" onBack={go.back}><Card><Big value="Paid back"><Txt size={14.5} c={color.sub}>You owe nothing on this loan.</Txt></Big></Card></Screen>;
  return (
    <Screen title="Pay loan" onBack={go.back} actions={[{ icon: seen('loan') ? 'eye' : 'eye-off', label: seen('loan') ? 'Hide what I owe' : 'Show what I owe', onPress: () => { tick(); flip('loan'); } }]}>
      <Pairs rows={[['Loan', '000000457'], ['Next payment', money(next.amount)], ['Due', fullDay(next.day)], ['You owe now', show(money(owe))], ['With all later interest', show(money(SCHEDULE.slice(s.loanPaid).reduce((t, r) => t + r.amount, 0)))]]} />
      <FormCard>
        <Select label="Pay with" value={way} onChange={setWay} options={[{ id: 'card', label: 'My card' }, { id: 'mobile', label: 'Mobile money' }]} />
        <Select label="What to pay" value={what} onChange={setWhat} options={[{ id: 'next', label: 'Next payment' }, { id: 'whole', label: 'Whole loan' }, { id: 'other', label: 'Other amount' }]} />
        <Field need label="Amount" value={what === 'other' ? text : money(amount)} onChange={what === 'other' ? (t) => setText(typedMoney(t)) : undefined} keys="decimal-pad" error={tooMuch ? (seen('loan') ? `You owe only ${money(owe)}.` : 'This is more than you owe.') : undefined} />
      </FormCard>
      {way === 'mobile' ? <Note>Mobile money opens the app of the wallet company. It is not part of this preview, please choose My card.</Note> : <PayFrom pay={p} />}
      <P>Loan payments do not count in a budget.</P>
      <Button label="Continue" disabled={way === 'mobile' || !amount || tooMuch || !p.ok} onPress={() => go.to('Confirm', { intent: { kind: 'repay', repay: what, amount, fee: 0, from: p.from!, title: 'Loan payment', icon: 'hand-coins', to: 'Loan 000000457', sub: 'ETB', rows: [['To', 'Loan 000000457'], ['Fee', '0.00'], ['Budget', 'Not counted'], ['Date', fullDay(TODAY)]], button: `Pay ${money(amount)}`, done: 'Paid', doneText: 'loan 000000457' } })} />
    </Screen>
  );
}
export function Schedule() {
  const go = useGo();
  const paid = useStore((s) => s.loanPaid);
  return (
    <Screen title="Payment schedule" onBack={go.back}>
      <Group>{SCHEDULE.map((r, i) => <Row key={r.day} letters={String(i + 1)} title={fullDay(r.day)} sub={`Left after: ${money(r.left)}`} value={money(r.amount)} chip={i < paid ? ['good', 'Paid'] : i === paid ? ['info', 'Next'] : undefined} />)}</Group>
    </Screen>
  );
}
export function LoanSummary() {
  const go = useGo();
  const s = useStore((x) => x);
  const paid = SCHEDULE.slice(0, s.loanPaid).reduce((t, r) => t + r.amount, 0);
  const later = SCHEDULE.slice(s.loanPaid).reduce((t, r) => t + r.amount, 0);
  const { seen, flip } = useSeen();
  const show = (text: string) => (seen('loan') ? text : DOTS);
  return <Screen title="Loan summary" onBack={go.back} actions={[{ icon: seen('loan') ? 'eye' : 'eye-off', label: seen('loan') ? 'Hide what I owe' : 'Show what I owe', onPress: () => { tick(); flip('loan'); } }]}><Pairs rows={[['Loan', '000000457'], ['Status', s.balances.loan ? 'Active' : 'Paid back'], ['Principal', money(LOAN_PRINCIPAL)], ['Interest', '6,009.59'], ['Fees', '600.00'], ['Penalties', '0.00'], ['Paid, with the fee', money(paid + 600_00)], ['Left, with later interest', show(money(later))], ['You owe now', show(money(s.balances.loan))], ['Started', '15 Jul 2026'], ['Ends', '15 Jul 2027'], ['Officer', 'Selam Bekele']]} /></Screen>;
}

const LOANS = [{ id: 'biz', label: 'Small business loan', sub: '18% a year' }, { id: 'school', label: 'School fee loan', sub: '18% a year' }];
const RATE = 18;
const inRange = (a: number) => a >= 5000_00 && a <= 100000_00;
export function LoanNew() {
  const go = useGo();
  const [step, setStep] = useState(0);
  const [kind, setKind] = useState('biz');
  const [text, setText] = useState('40,000.00');
  const [months, setMonths] = useState('12');
  const [why, setWhy] = useState('stock');
  const [into, setInto] = useState<AccountId>('sav');
  const [docs, setDocs] = useState([false, false]);
  const [yes, setYes] = useState([false, false]);
  const s = useStore((x) => x);
  const amount = parseMoney(text);
  const n = Number(months) || 0;
  const good = inRange(amount) && n >= 1 && n <= 36;
  const c = loanCost(amount || 1, n || 1, RATE, TODAY);
  const back = step ? () => setStep(step - 1) : go.back;
  const label = LOANS.find((l) => l.id === kind)!.label;
  return (
    <Screen title="Loan application" onBack={back}>
      <StepPills names={['Loan', 'Cost', 'Documents', 'Confirm']} at={step} />
      <Panel id={String(step)}>
        {step === 0 ? <><FormCard><Select need label="Product" value={kind} onChange={setKind} options={LOANS} /><Field need label="Amount" value={text} onChange={(t) => setText(typedMoney(t))} keys="decimal-pad" hint="5,000 to 100,000" error={amount && !inRange(amount) ? 'Choose from 5,000 to 100,000.' : undefined} /><Field need label="Months" value={months} onChange={(t) => setMonths(t.replace(/\D/g, '').slice(0, 2))} keys="number-pad" hint="1 to 36" error={n > 36 ? 'At most 36 months.' : undefined} /><Select need label="Purpose" value={why} onChange={setWhy} options={[{ id: 'stock', label: 'Buy stock' }, { id: 'tools', label: 'Equipment' }, { id: 'school', label: 'School fees' }]} /><Select label="Money goes to" value={into} onChange={setInto} options={payers(s).map((id) => ({ id, label: `${nameOf(s, id)} ${accountOf(id).tail}` }))} /></FormCard><Button label="Next: Cost" disabled={!good} onPress={() => setStep(1)} /></> : null}
        {step === 1 ? <><Card><Big value={money(c.each)}><Txt size={14.5} c={color.sub}>each month</Txt></Big><Facts bare rows={[['Total interest', money(c.interest)], ['Fee', money(c.fee)]]} total={['You pay back in all', money(c.total)]} /></Card><P>Based on 18% a year. The branch sends the final facts, and you accept them before you get the money.</P><Buttons><Button label="Next: Documents" onPress={() => setStep(2)} /><Button kind="plain" label="Back" onPress={back} /></Buttons></> : null}
        {step === 2 ? <><FormCard><SampleFile label="Business licence" value={docs[0]!} onChange={(v) => setDocs([v, docs[1]!])} /><SampleFile label="Income proof" value={docs[1]!} onChange={(v) => setDocs([docs[0]!, v])} /></FormCard><Buttons><Button label="Next: Confirm" disabled={!docs.every(Boolean)} onPress={() => setStep(3)} /><Button kind="plain" label="Back" onPress={back} /></Buttons></> : null}
        {step === 3 ? <><Facts rows={[['Product', label], ['Amount', money(amount)], ['Months', String(n)], ['Each month', money(c.each)]]} total={['You pay back in all', money(c.total)]} /><Card pad={8} style={{ paddingHorizontal: 18 }}><Check label="The bank may check my other loans" value={yes[0]!} onChange={(v) => setYes([v, yes[1]!])} /><Check label="I accept the terms" value={yes[1]!} onChange={(v) => setYes([yes[0]!, v])} /></Card><Buttons><Button label="Send application" disabled={!yes.every(Boolean)} onPress={() => { apply(`${label}, ${money(amount)}`, 'loan'); go.swap('Applications'); }} /><Button kind="plain" label="Back" onPress={back} /></Buttons></> : null}
      </Panel>
    </Screen>
  );
}
export function Calculator() {
  const go = useGo();
  const [text, setText] = useState('40,000.00');
  const [months, setMonths] = useState('12');
  const [tab, setTab] = useState<'pay' | 'cost'>('pay');
  const amount = parseMoney(text);
  const n = Number(months) || 0;
  const good = amount > 0 && n >= 1 && n <= 60;
  const c = loanCost(amount || 1, n || 1, RATE, TODAY);
  return (
    <Screen title="Loan calculator" onBack={go.back}>
      <FormCard><Field label="Amount" value={text} onChange={(t) => setText(typedMoney(t))} keys="decimal-pad" /><Field label="Months" value={months} onChange={(t) => setMonths(t.replace(/\D/g, '').slice(0, 2))} keys="number-pad" hint="1 to 60" /><Select label="Loan" value="biz" options={[{ id: 'biz', label: 'Small business loan, 18% a year' }]} onChange={() => {}} /></FormCard>
      {good ? (
        <>
          <NightBox><Figure label="Each month" value={<MoneyTxt w="display" size={40} c={color.white} value={c.each} />} facts={[['Interest', money(c.interest)], ['Total cost', money(c.total)]]} /></NightBox>
          <Tabs value={tab} onChange={setTab} items={[['pay', 'Payments'], ['cost', 'What it costs']]} />
          <Panel id={tab}>
            {tab === 'pay' ? <Card pad={16} style={{ paddingVertical: 6 }}>{[{ day: 'Due', amount: 'Payment', left: 'Left' }, ...c.rows.map((r) => ({ day: fullDay(r.day), amount: money(r.amount), left: money(r.left) }))].map((r, i) => <View key={r.day} style={{ flexDirection: 'row', paddingVertical: 11, borderTopWidth: i ? 1 : 0, borderTopColor: color.line }}>{[r.day, r.amount, r.left].map((x, k) => <Txt key={k} size={14} nums right={k > 0} c={i ? color.ink : color.sub} style={{ flex: 1 }}>{x}</Txt>)}</View>)}</Card> : <Facts rows={[['Loan', money(amount)], ['Interest', money(c.interest)], ['Fee', money(c.fee)]]} total={['Total', money(c.total)]} />}
          </Panel>
          <Note>This is an estimate.</Note>
          <Button label="Apply for this loan" onPress={() => go.to('LoanNew')} />
        </>
      ) : <P center>Write an amount and the months.</P>}
    </Screen>
  );
}
export function LoanOffer() {
  const go = useGo();
  const [lang, setLang] = useState('en');
  const [read, setRead] = useState(false);
  const [open, setOpen] = useState(false);
  return (
    <Screen title="Your loan facts" onBack={go.back}>
      <P><Txt w="bold" size={14.5}>The branch said yes.</Txt> Sample of the last step before the money.</P>
      <NightBox><Figure label="You get, after the fee" value="39,600.00" facts={[['Each month', '3,667.20'], ['First payment', '23 Jan 2027']]} /></NightBox>
      <FormCard><Select label="Read this in" value={lang} onChange={setLang} options={LANGUAGES.map((l) => ({ id: l.id as string, label: l.own }))} /></FormCard>
      {lang === 'en' ? null : <Note>This text is not written yet in this language. The preview shows it in English.</Note>}
      <Card style={{ gap: 14 }}><Txt w="display" size={20}>The full cost</Txt><Pairs bare rows={[['Loan', '40,000.00'], ['Fee, taken at the start', '400.00'], ['Payments', '12, one each month'], ['Interest in all', '4,006.38'], ['You pay back', '44,006.38'], ['Interest rate', '18% a year'], ['Yearly cost with the fee, APR', '19.9%'], ['Last payment', '23 Dec 2027']]} /></Card>
      <Card style={{ gap: 14 }}><Txt w="display" size={20}>Good to know</Txt><Pairs bare rows={[['If you pay late', '2% of the late payment'], ['If you pay early', 'No extra cost, less interest'], ['If you change your mind', '3 days to give the money back, without interest'], ['Guarantor', 'Eden Gebre, 10,000.00'], ['Problem', 'Send a report in Help']]} /></Card>
      <Check label="I read the facts, or somebody read them to me" value={read} onChange={setRead} />
      <Buttons><Button label="Accept the loan" disabled={!read} onPress={() => setOpen(true)} /><Button kind="plain" icon="download" label="Keep a copy" onPress={() => share('Loan 40,000.00, 12 payments of 3,667.20, interest 4,006.38, fee 400.00\n(Sample from the Binas Core preview)')} /><Button kind="danger" label="No, I do not want it" onPress={go.back} /></Buttons>
      <P>The money is paid only after you accept. A second person at the branch releases it.</P>
      <PinSheet open={open} onClose={() => setOpen(false)} why="Your PIN is your signature under these facts." onDone={() => { set((s) => { const i = s.applications.findIndex((a) => a.kind === 'loan' && a.status === 'Pending'); return { applications: s.applications.map((a, k) => (k === i ? { ...a, status: 'Approved' } : a)) }; }); showBanner('Loan accepted', 'The branch releases the money now.', 'hand-coins'); go.back(); }} />
    </Screen>
  );
}
export function LoanChange() {
  const go = useGo();
  const app = useStore((s) => s.applications).find((a) => a.kind === 'loan' && a.status === 'Pending');
  const [tab, setTab] = useState<'change' | 'out'>('change');
  const [text, setText] = useState(app?.title.split(', ')[1] ?? '40,000.00');
  const [months, setMonths] = useState('12');
  const [why, setWhy] = useState('stock');
  const [reason, setReason] = useState('');
  if (!app) return <Screen title="Change application" onBack={go.back}><P center>There is no loan application to change.</P></Screen>;
  const save = (change: Partial<Application>) => { set((s) => ({ applications: s.applications.map((a) => (a.id === app.id ? { ...a, ...change } : a)) })); go.back(); };
  return (
    <Screen title="Change application" onBack={go.back}>
      <P>{`${app.title}. You can change it until the branch decides.`}</P>
      <Tabs value={tab} onChange={setTab} items={[['change', 'Change'], ['out', 'Withdraw']]} />
      <Panel id={tab}>
        {tab === 'change' ? <><FormCard><Field need label="Amount" value={text} onChange={(t) => setText(typedMoney(t))} keys="decimal-pad" error={inRange(parseMoney(text)) ? undefined : 'Choose from 5,000 to 100,000.'} /><Field need label="Months" value={months} onChange={(t) => setMonths(t.replace(/\D/g, '').slice(0, 2))} keys="number-pad" /><Select label="Purpose" value={why} onChange={setWhy} options={[{ id: 'stock', label: 'Buy stock' }, { id: 'tools', label: 'Equipment' }]} /></FormCard><Button label="Save changes" disabled={!inRange(parseMoney(text)) || !Number(months)} onPress={() => save({ title: `${app.title.split(', ')[0]}, ${money(parseMoney(text))}` })} /></> : null}
        {tab === 'out' ? <><FormCard><Field need label="Reason" value={reason} onChange={setReason} lines={3} /></FormCard><Button kind="danger" label="Withdraw application" disabled={!reason.trim()} onPress={() => save({ status: 'Withdrawn' })} /></> : null}
      </Panel>
    </Screen>
  );
}

export function Guarantors() {
  const go = useGo();
  const s = useStore((x) => x);
  const [who, setWho] = useState('');
  const [kin, setKin] = useState('friend');
  const [text, setText] = useState('');
  return (
    <Screen title="Guarantors" onBack={go.back}>
      <H>For my loan 000000457</H>
      <Group><Row letters="BW" title="Bekele Worku" sub="Friend, said yes on 9 Jul 2026" value="20,000.00" />{s.askedGuarantors.map((g) => <Row key={g} icon="user" title={g} sub="We asked today" chip={['wait', 'Waiting']} />)}</Group>
      <H>People who ask me</H>
      <Group><Row letters="HM" title="Hana Mulugeta" sub="Asks you to guarantee 10,000.00" chip={s.guarantee === 'waiting' ? ['wait', 'Waiting'] : s.guarantee === 'yes' ? ['good', 'You said yes'] : ['info', 'You said no']} right={null} onPress={s.guarantee === 'waiting' ? () => go.to('GuaranteeAsk') : undefined} /></Group>
      <FormCard><Txt w="semi" c={color.deep}>Ask somebody</Txt><Field need label="Phone number or alias" value={who} onChange={setWho} /><Select need label="Relationship" value={kin} onChange={setKin} options={[{ id: 'friend', label: 'Friend' }, { id: 'spouse', label: 'Spouse' }, { id: 'sibling', label: 'Sibling' }]} /><Field need label="Amount" value={text} onChange={(t) => setText(typedMoney(t))} keys="decimal-pad" /></FormCard>
      <Button label="Send the question" disabled={who.trim().length < 3 || !parseMoney(text)} onPress={() => { set({ askedGuarantors: [...s.askedGuarantors.filter((x) => x !== who.trim()), who.trim()] }); setWho(''); setText(''); }} />
      <P>A guarantor must say yes in their own app or at a branch.</P>
    </Screen>
  );
}
export function GuaranteeAsk() {
  const go = useGo();
  const s = useStore((x) => x);
  const { seen, flip } = useSeen();
  const on = seen('total');
  const free = payers(s).reduce((t, id) => t + usable(s, id), 0);
  const [ok, setOk] = useState(false);
  const [open, setOpen] = useState(false);
  return (
    <Screen title="A request to you" onBack={go.back} hero={<Figure label="Hana Mulugeta asks you to guarantee" value="10,000.00" facts={[['Their loan', '40,000.00'], ['Time', '12 months']]} />}>
      <Card style={{ gap: 10 }}><P c={color.ink}><Txt w="bold" size={14.5}>What it means.</Txt> If Hana does not pay, we first talk to Hana. After 90 days we can take up to 10,000.00 from your savings.</P><P c={color.ink}>This amount stays on hold in your savings until the loan is paid back or somebody takes your place.</P></Card>
      <Card style={{ gap: 14 }}><H eye={<Eye on={on} of="your savings" onPress={() => flip('total')} />}>Your savings</H><Pairs bare rows={[['You can use now', on ? money(free) : DOTS], ['After you say yes', on ? money(free - 10000_00) : DOTS], ['Ends', 'With the loan, planned 23 Dec 2027'], ['Answer before', '28 Dec 2026']]} /></Card>
      <Check label="I say yes because I want to. Nobody forces me." value={ok} onChange={setOk} />
      <Buttons><Button label="Yes, I guarantee" disabled={!ok} onPress={() => setOpen(true)} /><Button kind="danger" label="No, thank you" onPress={() => { set({ guarantee: 'no' }); go.back(); }} /></Buttons>
      <P>Hana sees only yes or no, never your balance.</P>
      <PinSheet open={open} onClose={() => setOpen(false)} why="Your PIN is your signature." onDone={() => { set({ guarantee: 'yes' }); go.back(); }} />
    </Screen>
  );
}

export function Apply() {
  const go = useGo();
  const waiting = useStore((s) => s.applications).filter((a) => a.status === 'Pending').length;
  return (
    <Screen title="Open or apply" onBack={go.back}>
      <Group><Row icon="hand-coins" title="Loan" sub="5,000 to 100,000" onPress={() => go.to('LoanNew')} /><Row icon="piggy-bank" title="Savings account" sub="7% interest" onPress={() => go.to('SavingsNew')} /><Row icon="lock-keyhole" title="Fixed deposit" sub="Up to 10% interest" onPress={() => go.to('DepositNew')} /><Row icon="pie-chart" title="Shares" sub="100.00 each" onPress={() => go.to('SharesNew')} /></Group>
      <H>Before you ask</H>
      <Group><Row icon="calculator" title="Loan calculator" sub="See the payment first" onPress={() => go.to('Calculator')} /><Row icon="clipboard-check" title="My applications" sub={waiting ? `${waiting} waiting` : 'None waiting'} onPress={() => go.to('Applications')} /></Group>
    </Screen>
  );
}
export function SavingsNew() {
  const go = useGo();
  const [kind, setKind] = useState('Voluntary savings');
  const [cur, setCur] = useState('ETB');
  const [ok, setOk] = useState(false);
  const pick = (k: string) => { setKind(k); setCur(k.startsWith('Foreign') ? 'USD' : 'ETB'); };
  return (
    <Screen title="Open savings account" onBack={go.back}>
      <FormCard><Select need label="Product" value={kind} onChange={pick} options={['Voluntary savings', 'Compulsory savings', 'Foreign currency savings'].map((x) => ({ id: x, label: x }))} /><Select need label="Currency" value={cur} onChange={setCur} options={(kind.startsWith('Foreign') ? ['USD', 'EUR'] : ['ETB']).map((x) => ({ id: x, label: x }))} /></FormCard>
      <Pairs rows={[['Interest', cur === 'ETB' ? '7% a year' : '1% a year'], ['Minimum opening', cur === 'ETB' ? '100.00' : '10.00'], ['Monthly fee', cur === 'ETB' ? '5.00' : '0.00']]} />
      <Card pad={8} style={{ paddingHorizontal: 18 }}><Check label="I accept the terms" value={ok} onChange={setOk} /></Card>
      <Button label="Send application" disabled={!ok} onPress={() => { apply(`${kind}, ${cur}`); go.swap('Applications'); }} />
    </Screen>
  );
}
export function DepositNew() {
  const go = useGo();
  const [text, setText] = useState('5,000.00');
  const [time, setTime] = useState<'3' | '6' | '12'>('12');
  const amount = parseMoney(text);
  const rate = { 3: 7, 6: 8, 12: 10 }[time];
  const p = usePayFrom(amount);
  return (
    <Screen title="Open fixed deposit" onBack={go.back}>
      <FormCard><Field need label="Amount" value={text} onChange={(t) => setText(typedMoney(t))} keys="decimal-pad" hint="From 1,000.00" /><Select need label="Time" value={time} onChange={setTime} options={[{ id: '12', label: '12 months', sub: '10% a year' }, { id: '6', label: '6 months', sub: '8% a year' }, { id: '3', label: '3 months', sub: '7% a year' }]} /></FormCard>
      <Pairs rows={[['Interest', `${rate}% a year`], ['You get', money(amount + divide(amount * rate * Number(time), 1200))], ['On', fullDay(addMonthsToDay(TODAY, Number(time)))]]} />
      <PayFrom pay={p} />
      <Button label="Send application" disabled={amount < 1000_00 || !p.ok} onPress={() => { apply(`Fixed deposit, ${money(amount)}`); go.swap('Applications'); }} />
      <P>The money leaves your card after the branch says yes.</P>
    </Screen>
  );
}
export function SharesNew() {
  const go = useGo();
  const [n, setN] = useState('5');
  const count = Number(n) || 0;
  const total = count ? count * 100_00 + 10_00 : 0;
  const p = usePayFrom(total);
  return (
    <Screen title="Buy shares" onBack={go.back}>
      <FormCard><Field need label="Number of shares" value={n} onChange={(t) => setN(t.replace(/\D/g, '').slice(0, 4))} keys="number-pad" /><Facts bare rows={[['Price', '100.00'], ['Fee', '10.00']]} total={['Total', money(total)]} /></FormCard>
      <PayFrom pay={p} />
      <Button label="Send application" disabled={!count || !p.ok} onPress={() => { apply(`${count} shares, ${money(total)}`); go.swap('Applications'); }} />
      <P>The money leaves your card after the branch says yes.</P>
    </Screen>
  );
}
export function Applications() {
  const go = useGo();
  const apps = useStore((s) => s.applications);
  const tone = { Pending: 'wait', Approved: 'good', Withdrawn: 'info' } as const;
  const loan = apps.find((a) => a.kind === 'loan' && a.status === 'Pending');
  return (
    <Screen title="My applications" onBack={go.back}>
      {loan ? (
        <Card style={{ gap: 14 }}>
          <View style={{ gap: 6 }}><Txt w="display" size={20}>{loan.title}</Txt><View style={{ flexDirection: 'row' }}><Chip tone="wait">Pending</Chip></View></View>
          <Steps rows={[['Application sent', loan.day], ['Documents checked', 'Waiting'], ['Branch decision', 'Waiting'], ['You accept the loan facts', 'Waiting'], ['Money paid', 'Waiting']]} />
        </Card>
      ) : null}
      <Group>{apps.filter((a) => a !== loan).map((a) => <Row key={a.id} icon={a.kind === 'loan' ? 'hand-coins' : 'clipboard-check'} title={a.title} sub={a.day} chip={[tone[a.status], a.status]} />)}<Row icon="piggy-bank" title="Voluntary savings" sub="Opened 4 Feb 2023" chip={['good', 'Approved']} right={null} onPress={() => go.to('Account', { id: 'sav' })} /></Group>
      {loan ? <><Button kind="plain" label="Change or withdraw" onPress={() => go.to('LoanChange')} /><TextLink onPress={() => go.to('LoanOffer')}>See what you get after the decision</TextLink></> : null}
    </Screen>
  );
}

const SLIPS = ['November 2026', 'October 2026', 'September 2026'];
export function Salary() {
  const go = useGo();
  return (
    <Screen title="My salary" onBack={go.back} hero={<Figure label="Last salary, November" value="7,770.00" facts={[['Paid on', '25 Nov'], ['Next', '25 Dec']]} />}>
      <Buttons><Button label="Get an advance" onPress={() => go.to('Advance')} /><Button kind="plain" label="Salary loan" onPress={() => go.to('LoanNew')} /></Buttons>
      <H>Payslips</H>
      <Group>{SLIPS.map((month) => <Row key={month} icon="file-text" title={month} sub="Selam Flour Mill" value="7,770.00" onPress={() => go.to('Payslip', { month })} />)}</Group>
    </Screen>
  );
}
export function Payslip() {
  const go = useGo();
  const { month } = useParams('Payslip');
  const m = month.split(' ')[0]!;
  return (
    <Screen title={`Payslip, ${m}`} onBack={go.back} hero={<Figure label={`ETB, paid on 25 ${m.slice(0, 3)} 2026`} value="7,770.00" />}>
      <Facts rows={[['Gross pay', '9,000.00'], ['Income tax', '-600.00'], ['Pension', '-630.00']]} total={['Net pay', '7,770.00']} />
      <Button icon="share-2" label="Share" onPress={() => share(`Payslip ${month}, net pay 7,770.00\n(Sample from the Binas Core preview)`)} />
    </Screen>
  );
}
export function Advance() {
  const go = useGo();
  const [text, setText] = useState('2,000.00');
  const [why, setWhy] = useState('');
  const amount = parseMoney(text);
  const over = amount > 2331_00;
  return (
    <Screen title="Salary advance" onBack={go.back}>
      <Note>You can ask for up to 2,331.00, which is 30% of your net pay.</Note>
      <FormCard><Field need label="Amount" value={text} onChange={(t) => setText(typedMoney(t))} keys="decimal-pad" error={over ? 'At most 2,331.00.' : undefined} /><Field label="Reason" value={why} onChange={setWhy} /></FormCard>
      <Pairs rows={[['Fee', '20.00'], ['Taken from', 'December salary'], ['Your employer confirms', 'Yes']]} />
      <Buttons><Button label="Send request" disabled={!amount || over} onPress={() => { apply(`Salary advance, ${money(amount)}`); go.swap('Applications'); }} /><Button kind="plain" label="Cancel" onPress={go.back} /></Buttons>
    </Screen>
  );
}
