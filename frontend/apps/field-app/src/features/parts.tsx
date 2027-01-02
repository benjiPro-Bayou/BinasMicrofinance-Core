import React, { useState, type ReactNode } from 'react';
import { View } from 'react-native';
import { t } from '@binas/languages';
import { Button, Card, Facts, Icon, Note, P, Row, Tap, Txt, color, type IconName, type Tone } from '@binas/ui-mobile';
import type { Entry, Kind, State } from '../data/line';
import { type Read } from '../data/reads';
import { sync } from '../data/queue';
import { useStore } from '../data/store';
import { useGo } from '../navigation/go';
import { amountText, codeOf, since, why } from './say';

/** What was read, and how old it is when it comes from the phone. Call it as a function, so that its parts stand in the page one by one. */
export function loaded<T>(from: Read<T>, show: (data: T) => ReactNode): ReactNode {
  const away = ['no_connection', 'later', ''].includes(codeOf(from.error));
  return (
    <>
      {from.data && from.old && from.at && !from.busy ? <Note key="old" kind="info">{t('No connection. This is how it was {when}.', { when: since(from.at) })}</Note> : null}
      {from.data ? show(from.data) : from.busy ? <P key="wait" center>{t('One moment')}</P>
        : <Note key="error" kind={away ? 'info' : 'bad'} action={t('Try again')} onAction={from.again}>{away ? t('This is not on the phone yet. It comes with the next connection.') : why(from.error)}</Note>}
    </>
  );
}
export const failed = (error: string) => (error ? <Note kind="bad">{error}</Note> : null);
export const Go = ({ label, busy, off, onPress, icon }: { label: string; busy?: boolean; off?: boolean; onPress: () => void; icon?: IconName }) => <Button label={busy ? t('One moment') : label} icon={icon} disabled={busy || off} onPress={onPress} />;

const STATES: Record<State, [Tone, () => string]> = { waits: ['wait', () => t('On this phone')], sent: ['good', () => t('Sent')], asked: ['info', () => t('Somebody checks it')], refused: ['bad', () => t('The office said no')], clash: ['bad', () => t('Changed twice')] };
export const stateChip = (s: State): [Tone, string] => [STATES[s][0], STATES[s][1]()];
const ICONS: Record<Kind, IconName> = { collection: 'hand-coins', visit: 'map-pin', client: 'user', change: 'pencil', note: 'message-square', paper: 'image', group: 'users', meeting: 'clipboard-check', application: 'file-text', opening: 'piggy-bank', contact: 'phone' };
export const EntryRow = ({ e, onPress }: { e: Entry; onPress: () => void }) => <Row icon={ICONS[e.kind]} title={e.title} sub={e.sub} under={since(e.at)} amount={e.money ? `${e.money.currency} ${amountText(e.money.amount)}` : undefined} chip={stateChip(e.state)} onPress={onPress} />;
/** What the officer wrote about this and the office does not show yet. */
export const useMine = (pick: (e: Entry) => boolean) => useStore((s) => s.line).filter((e) => e.state !== 'sent' && pick(e));

/** One line at the top of each main page: connected or not, and what waits. */
export function Connection() {
  const go = useGo();
  const { online, line, sending, loading, seen } = useStore((s) => s);
  const waits = line.filter((e) => e.state === 'waits').length;
  const look = line.filter((e) => e.state === 'refused' || e.state === 'clash').length;
  const text = loading ? t('Your day comes to the phone: {done} of {all}', { ...loading }) : online ? t('Connected') : seen ? t('No connection since {when}', { when: since(seen) }) : t('No connection');
  const more = look ? t('{n} entries need you', { n: look }) : waits ? t('{n} entries wait to be sent', { n: waits }) : t('Everything is sent');
  return (
    <Tap onPress={() => { void sync(); go.to('Waits'); }} label={`${text}. ${more}`} to={0.985} style={{ flexDirection: 'row', alignItems: 'center', gap: 12, minHeight: 56, borderRadius: 14, paddingHorizontal: 14, paddingVertical: 8, backgroundColor: look ? '#FDEDEA' : online ? color.white : '#FFF6E0', borderWidth: 1, borderColor: color.line }}>
      <Icon name={look ? 'alert-triangle' : online ? 'wifi' : 'ban'} size={26} />
      <View style={{ flex: 1 }}><Txt size={14} w="semi">{text}</Txt><Txt size={13} c={color.sub}>{sending ? t('Sending') : more}</Txt></View>
      <Icon name="chevron-right" size={20} />
    </Tap>
  );
}
/** Words in a form that the officer fills in, by name. */
export function useForm<T extends Record<string, string>>(start: T) {
  const [f, setF] = useState(start);
  const [tried, setTried] = useState(false);
  return { f, up: (k: keyof T) => (v: string) => setF((old) => ({ ...old, [k]: v })), setF, tried, setTried, need: (k: keyof T) => (tried && !f[k]!.trim() ? t('Please fill this in.') : undefined) };
}
/** A sum that leads a page, with what belongs to it below. */
export const Sum = ({ label, value, facts }: { label: string; value: string; facts: [string, string][] }) => <Card style={{ gap: 12 }}><View><Txt size={14} c={color.sub}>{label}</Txt><Txt size={27} w="semi" nums>{value}</Txt></View><Facts bare rows={facts} /></Card>;
/** Parts of a page that come from one place, with the same space as between the others. */
export const Parts = ({ children }: { children: ReactNode }) => <View style={{ gap: 18 }}>{children}</View>;
