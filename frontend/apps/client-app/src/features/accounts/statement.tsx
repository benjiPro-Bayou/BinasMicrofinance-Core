import React, { useState } from 'react';
import { View } from 'react-native';
import { addMonths, addMonthsToDay, dayFromNumber, dayNumber, daysInMonth, weekday, type Day } from '@binas/format';
import { currentLanguage, t } from '@binas/languages';
import { Bead, Button, Buttons, Card, CardThumb, DOTS, Eye, Field, Figure, Group, Icon, Note, P, Panel, Radio, Row, Screen, Sheet, Tabs, Tap, TextLink, Txt, color, tick } from '@binas/ui-mobile';
import type { Account, Input, Statement as Sheets, StatementFile } from '../../data/server';
import { useMine } from '../../data/mine';
import { mine } from '../../data/session';
import { showBanner, useSeen } from '../../data/store';
import { useGo, useParams } from '../../navigation/go';
import { saveFile, saves, shareFile } from '../file';
import { failed, loaded } from '../loaded';
import { amountText, dayText, monthText, useWork } from '../say';
import { kindName, lookOf } from '../words';
import { moneyOf, useAccounts, useOrder } from './cards';
import { LineRows } from './lines';

type Side = 'from' | 'until';
const later = (a: Day, b: Day) => (a > b ? a : b);

/** The choices above the calendar. None of them begins before the account was opened. */
export function periods(today: Day, opened: Day): { id: string; name: string; from: Day; until: Day }[] {
  const month = today.slice(0, 7);
  const before = addMonths(month, -1);
  return [
    { id: 'month', name: t('This month'), from: `${month}-01`, until: today }, { id: 'week', name: t('7 days'), from: dayFromNumber(dayNumber(today) - 6), until: today },
    { id: 'before', name: t('Last month'), from: `${before}-01`, until: `${before}-${daysInMonth(before)}` }, { id: 'three', name: t('3 months'), from: addMonthsToDay(today, -3), until: today }, { id: 'year', name: t('This year'), from: `${today.slice(0, 4)}-01-01`, until: today },
  ].filter((p) => p.until >= opened).map((p) => ({ ...p, from: later(p.from, opened) }));
}

export function Statement() {
  const go = useGo();
  const asked = useParams('Statement').id;
  const accounts = useAccounts();
  const all = useOrder(accounts.data?.items);
  const list = all.filter((a) => a.kind !== 'share');
  const [id, setId] = useState(asked ?? '');
  const a = list.find((x) => x.id === id) ?? list[0];
  if (!a || !accounts.data) return <Screen title={t('Mini statement')} onBack={go.back}>{loaded(accounts, () => <P>{t('You have no account that can be used in the app. Please ask your branch.')}</P>)}</Screen>;
  return <Of key={a.id} of={a} list={list} all={all} today={accounts.data.today} choose={setId} />;
}

function Of({ of: a, list, all, today, choose }: { of: Account; list: Account[]; all: Account[]; today: Day; choose: (id: string) => void }) {
  const go = useGo();
  const loan = a.kind === 'loan';
  const quick = periods(today, a.opened_on);
  const { seen, flip } = useSeen();
  const open = seen('statement');
  const show = (amount?: string) => (amount === undefined ? '…' : open ? amountText(amount) : DOTS);
  const [from, setFrom] = useState<Day>(loan ? later(a.opened_on, addMonthsToDay(today, -12 + 1)) : quick[0]!.from);
  const [until, setUntil] = useState<Day>(today);
  const [side, setSide] = useState<Side | null>(null);
  const [sheet, setSheet] = useState<'account' | 'file' | null>(null);
  const turned = from > until;
  const long = !turned && until >= addMonthsToDay(from, 12);
  const bad = turned || long;
  const s = useMine<Sheets>(bad ? null : `/statement?account=${a.id}&from=${from}&until=${until}`);
  const d = s.data;
  const pick = (day: Day) => {
    if (side === 'from') { setFrom(day); setSide(day > until ? 'until' : null); } else { setUntil(day); setSide(null); }
  };
  const DayBox = ({ which, label, day }: { which: Side; label: string; day: Day }) => (
    <Tap onPress={() => { tick(); setSide(side === which ? null : which); }} state={{ expanded: side === which }} label={`${label}, ${dayText(day)}`} style={{ flex: 1, flexDirection: 'row', alignItems: 'center', gap: 9, minHeight: 68, paddingHorizontal: 12, borderRadius: 18, borderWidth: side === which ? 2 : 1.5, borderColor: side === which ? color.deep : color.pill, backgroundColor: side === which ? color.tile : color.white }}><Icon name="calendar" size={27} /><View style={{ flex: 1 }}><Txt size={13} c={color.sub}>{label}</Txt><Txt size={14.5} w="semi" nums>{dayText(day)}</Txt></View></Tap>
  );
  return (
    <Screen title={t('Mini statement')} onBack={go.back} hero={
      <Figure label={bad ? t('Choose the days') : loan ? t('You owe on {when}', { when: dayText(until) }) : t('Balance on {when}', { when: dayText(until) })} eye={bad ? undefined : <Eye on={open} of={t('the amounts of the statement')} tone="onDark" onPress={() => flip('statement')} />}
        value={bad || !d ? '…' : moneyOf(a, d.end, open)} facts={[[t('At the start'), show(bad ? undefined : d?.start)], [loan ? t('Borrowed') : t('Money in'), show(bad ? undefined : d?.in)], [loan ? t('Paid back') : t('Money out'), show(bad ? undefined : d?.out)]]} />
    }>
      <Group><Row lead={<CardThumb look={lookOf(a, all)} />} title={a.product} sub={a.number} right={<View style={{ flexDirection: 'row', alignItems: 'center', gap: 3 }}><Txt size={14} w="semi" c={color.deep}>{t('Change')}</Txt><Icon name="chevron-right" size={16} /></View>} onPress={() => setSheet('account')} /></Group>
      <View style={{ flexDirection: 'row', gap: 10 }}><DayBox which="from" label={t('From')} day={from} /><DayBox which="until" label={t('Until')} day={until} /></View>
      {side ? <Calendar key={side} title={side === 'from' ? t('First day') : t('Last day')} from={from} until={until} at={side === 'from' ? from : until} oldest={a.opened_on} today={today} onPick={pick} /> : null}
      <Tabs value={quick.find((q) => q.from === from && q.until === until)?.id ?? ''} onChange={(q) => { const x = quick.find((y) => y.id === q)!; setFrom(x.from); setUntil(x.until); setSide(null); }} items={quick.map((q) => [q.id, q.name])} />
      {turned ? <Note kind="bad">{t('The first day is after the last day. Change one of them.')}</Note> : null}
      {long ? <Note kind="bad">{t('One statement can have 12 months at most. Choose a shorter time.')}</Note> : null}
      {bad ? null : loaded(s, (x) => (
        <Panel id={`${from}${until}`}>
          <View style={{ flexDirection: 'row', alignItems: 'baseline', justifyContent: 'space-between' }}><Txt w="display" size={20} accessibilityRole="header" aria-level={2}>{t('Payments')}</Txt>{x.lines.length ? <Txt size={13} c={color.sub}>{t('The balance stands below')}</Txt> : null}</View>
          {x.lines.length ? (
            <>
              <Group><Edge label={t('At the end, {when}', { when: dayText(until) })} value={show(x.end)} /></Group>
              <LineRows rows={[...x.lines].reverse().map((line) => ({ line, of: a }))} seen={open} below />
              <Group><Edge label={t('At the start, {when}', { when: dayText(from) })} value={show(x.start)} /></Group>
            </>
          ) : <Card style={{ alignItems: 'center', gap: 8 }}><Bead icon="calendar" size={54} /><Txt w="display" size={20} center>{t('No payments in this time.')}</Txt><P center>{t('The balance was {amount} the whole time. You can still save the statement.', { amount: show(x.end) })}</P></Card>}
        </Panel>
      ))}
      <Button icon="download" label={t('Save or share as PDF')} disabled={bad || !d} onPress={() => setSheet('file')} />
      <View><P>{t('Do you need it on paper with a stamp? Ask at a branch.')}</P><TextLink onPress={() => go.to('Branches')}>{t('See the branches')}</TextLink></View>
      <Sheet open={sheet === 'account'} onClose={() => setSheet(null)} title={t('Which account?')}>
        <Group>{list.map((x) => <Row key={x.id} lead={<CardThumb look={lookOf(x, all)} />} title={x.product} sub={`${kindName(x.kind)}, ${x.number}`} right={<Radio on={x.id === a.id} />} onPress={() => { setSheet(null); choose(x.id); }} />)}</Group>
      </Sheet>
      <FileSheet open={sheet === 'file'} onClose={() => setSheet(null)} of={a} from={from} until={until} />
    </Screen>
  );
}
const Edge = ({ label, value }: { label: string; value: string }) => <View style={{ flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center', minHeight: 50, gap: 12 }}><Txt size={14} c={color.sub} style={{ flex: 1 }}>{label}</Txt><Txt size={15} w="bold" nums>{value}</Txt></View>;

/** The PDF opens only with a password that the client chooses here. We do not keep it. */
function FileSheet({ open, onClose, of: a, from, until }: { open: boolean; onClose: () => void; of: Account; from: Day; until: Day }) {
  const [word, setWord] = useState('');
  const w = useWork();
  const make = (give: (f: StatementFile) => Promise<unknown>) => w.run(async () => {
    const f = await mine<StatementFile>('POST', '/statement/file', { account: a.id, from, until, password: word, language: currentLanguage() } satisfies Input['file']);
    if (await give(f) === false) return;
    setWord('');
    onClose();
    showBanner(t('Your statement is ready'), t('Its number is {number}.', { number: f.number }), 'file-down');
  });
  const off = word.length < 6 || w.busy;
  return (
    <Sheet open={open} onClose={onClose} title={t('Statement as PDF')} sub={`${a.product} ${a.number}, ${dayText(from)} – ${dayText(until)}`}>
      <Field need secret label={t('Password for the file')} value={word} onChange={setWord} hint={t('At least 6 letters or digits. The file opens only with it, and we cannot find it again.')} />
      {failed(w.error)}
      <Buttons>
        {saves ? <Button icon="download" label={w.busy ? t('One moment') : t('Save on this phone')} disabled={off} onPress={() => make(saveFile)} /> : null}
        <ShareButton main={!saves} off={off} onPress={() => make(shareFile)} />
      </Buttons>
      <P>{t('Whoever gets the file can check its number on our website.')}</P>
    </Sheet>
  );
}
/** A browser has no share window for files that we can count on. */
const ShareButton = ({ main, off, onPress }: { main: boolean; off: boolean; onPress: () => void }) => (typeof document === 'undefined' ? <Button kind={main ? 'main' : 'plain'} icon="share-2" label={main ? t('Save or share') : t('Share')} disabled={off} onPress={onPress} /> : null);

function Calendar({ title, from, until, at, oldest, today, onPick }: { title: string; from: Day; until: Day; at: Day; oldest: Day; today: Day; onPick: (d: Day) => void }) {
  const [month, setMonth] = useState(at.slice(0, 7));
  const lead = weekday(`${month}-01`);
  const n = daysInMonth(month);
  const cells = Array.from({ length: Math.ceil((lead + n) / 7) * 7 }, (_, i) => { const d = i - lead + 1; return d > 0 && d <= n ? `${month}-${String(d).padStart(2, '0')}` : ''; });
  const Arrow = ({ by, off }: { by: number; off: boolean }) => <Tap onPress={() => { tick(); setMonth(addMonths(month, by)); }} disabled={off} label={by < 0 ? t('Month before') : t('Next month')} style={{ width: 44, height: 44, borderRadius: 22, borderWidth: 1, borderColor: color.pill, alignItems: 'center', justifyContent: 'center' }}><View style={by < 0 ? { transform: [{ scaleX: -1 }] } : undefined}><Icon name="chevron-right" size={20} /></View></Tap>;
  return (
    <Card pad={14} style={{ gap: 10 }}>
      <View style={{ flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between' }}><Arrow by={-1} off={month <= oldest.slice(0, 7)} /><View style={{ alignItems: 'center' }}><Txt size={13} c={color.sub}>{title}</Txt><Txt w="display" size={20}>{monthText(month)}</Txt></View><Arrow by={1} off={month >= today.slice(0, 7)} /></View>
      <View style={{ flexDirection: 'row' }}>{[t('Mo'), t('Tu'), t('We'), t('Th'), t('Fr'), t('Sa'), t('Su')].map((d, i) => <View key={i} style={{ flex: 1 }}><Txt size={12.5} w="semi" c={color.sub} center>{d}</Txt></View>)}</View>
      {Array.from({ length: cells.length / 7 }, (_, r) => (
        <View key={r} style={{ flexDirection: 'row' }}>
          {cells.slice(r * 7, r * 7 + 7).map((d, i) => {
            if (!d) return <View key={i} style={{ flex: 1, height: 44 }} />;
            const off = d > today || d < oldest;
            const edge = d === from || d === until;
            const mid = d > from && d < until;
            return <Tap key={d} disabled={off} onPress={() => { tick(); onPick(d); }} label={dayText(d)} state={{ selected: edge }} to={0.9} style={{ flex: 1, height: 44, alignItems: 'center', justifyContent: 'center', borderRadius: edge ? 14 : mid ? 0 : 14, backgroundColor: edge ? color.deep : mid ? color.tint : 'transparent' }}><Txt size={15.5} w={edge ? 'bold' : 'medium'} nums c={edge ? color.white : color.ink}>{String(Number(d.slice(8)))}</Txt></Tap>;
          })}
        </View>
      ))}
    </Card>
  );
}
