import React, { useState } from 'react';
import { View } from 'react-native';
import { t } from '@binas/languages';
import { Button, CardThumb, Chip, Field, FormCard, Group, H, Icon, Note, P, Radio, Row, Screen, Switch, Tap, Txt, color, tick } from '@binas/ui-mobile';
import type { Card } from '../../data/server';
import { useGo, useParams } from '../../navigation/go';
import { failed, Go, loaded } from '../loaded';
import { useWork } from '../say';
import { COLORS, lookOf } from '../words';
import { AccountTile, openAccount, ownOf, saveCards, useCards } from './cards';

/** One thing of a card that is on or off. */
function OnOff({ title, sub, value, off, onChange }: { title: string; sub: string; value: boolean; off?: boolean; onChange: (on: boolean) => void }) {
  return <View style={{ flexDirection: 'row', alignItems: 'center', gap: 14, minHeight: 68, opacity: off ? 0.6 : 1 }}><View style={{ flex: 1, gap: 2 }}><Txt w="semi" size={14.5}>{title}</Txt><Txt size={13} c={color.sub}>{sub}</Txt></View><Switch label={title} value={value} onChange={off ? () => {} : onChange} /></View>;
}

/** All cards: their order, which ones show on Home, and the one that pays by itself. Only the client sees any of it. */
export function Cards() {
  const go = useGo();
  const { cards, own } = useCards();
  const w = useWork();
  const items = cards.data?.items ?? [];
  const chosen = cards.data?.default_id;
  const save = (list: Card[], pays = chosen) => w.run(async () => { tick(); try { await saveCards(list, pays); } finally { await cards.again(); } });
  const move = (n: number, by: number) => { const list = [...items]; [list[n], list[n + by]] = [list[n + by]!, list[n]!]; void save(list); };
  const Arrow = ({ n, by, name }: { n: number; by: number; name: string }) => {
    const off = n + by < 0 || n + by >= own.length;
    return <Tap onPress={() => move(n, by)} disabled={off || w.busy} label={by < 0 ? t('Move {name} up', { name }) : t('Move {name} down', { name })} style={{ width: 40, height: 46, alignItems: 'center', justifyContent: 'center', opacity: off ? 0.35 : 1 }}><Icon name={by < 0 ? 'arrow-up' : 'arrow-down'} size={21} /></Tap>;
  };
  const payers = own.filter((a) => a.card?.may_pay && a.card.pays);
  return (
    <Screen title={t('My cards')} onBack={go.back}>
      {cards.data?.lost ? <Note kind="warn">{t('The card that paid by itself cannot be used any more. Choose another one.')}</Note> : null}
      <P>{t('Each account is a card. Names, colors and order are only for you.')}</P>
      {failed(w.error)}
      {loaded(cards, () => (own.length ? (
        <>
          <Group>{own.map((a, n) => {
            const name = `${a.product} ${a.number}`;
            return (
              <View key={a.id} style={{ flexDirection: 'row', alignItems: 'center', gap: 4, minHeight: 74 }}>
                <Tap onPress={() => go.to('CardPage', { id: a.id })} label={t('Change {name}', { name })} style={{ flex: 1, flexDirection: 'row', alignItems: 'center', gap: 10, minHeight: 60 }}>
                  <CardThumb look={lookOf(a, own)} size={46} />
                  <View style={{ flex: 1, gap: 3 }}><Txt w="semi" size={14.5}>{a.product}</Txt><Txt size={12.5} nums c={color.sub}>{a.number}</Txt>{a.card?.hidden ? <View style={{ flexDirection: 'row' }}><Chip>{t('Not on Home')}</Chip></View> : null}</View>
                </Tap>
                <Arrow n={n} by={-1} name={name} /><Arrow n={n} by={1} name={name} />
              </View>
            );
          })}</Group>
          <H>{t('Which card pays?')}</H>
          <Group>
            {payers.map((a) => <Row key={a.id} lead={<CardThumb look={lookOf(a, own)} />} title={a.product} sub={a.number} right={<Radio on={chosen === a.id} />} onPress={() => void save(items, a.id)} />)}
            <Row icon="circle-question-mark" title={t('Ask me each time')} sub={t('Nothing is paid before you choose one')} right={<Radio on={!chosen} />} onPress={() => w.run(async () => { tick(); await saveCards(items); await cards.again(); })} />
          </Group>
          <P>{t('Your PIN is always asked. A savings account in {currency} can pay by itself. In each payment you can choose another card.', { currency: payers[0]?.currency ?? own[0]!.currency })}</P>
        </>
      ) : <P center>{t('You have no account that can be used in the app. Please ask your branch.')}</P>))}
    </Screen>
  );
}

/** One card: its name, its color and what it does. */
export function CardPage() {
  const go = useGo();
  const { id } = useParams('CardPage');
  const { cards, own } = useCards();
  const c = cards.data?.items.find((x) => x.account.id === id);
  return <Screen title={t('Change the card')} onBack={go.back}>{loaded(cards, () => (c ? <Change key={id} card={c} all={own} saved={async (list, pays) => { await saveCards(list, pays); await cards.again(); go.back(); }} items={cards.data!.items} chosen={cards.data!.default_id} /> : <P>{t('This is not there any more.')}</P>))}</Screen>;
}
function Change({ card: c, all, items, chosen, saved }: { card: Card; all: ReturnType<typeof ownOf>[]; items: Card[]; chosen?: string; saved: (list: Card[], pays?: string) => Promise<void> }) {
  const go = useGo();
  const w = useWork();
  const [name, setName] = useState(c.name ?? '');
  const [paint, setPaint] = useState(c.color);
  const [hidden, setHidden] = useState(c.hidden);
  const [pays, setPays] = useState(c.pays);
  const [first, setFirst] = useState(chosen === c.account.id);
  const now: Card = { ...c, name: name.trim() || undefined, color: paint, hidden, pays };
  const own = ownOf(now);
  return (
    <View style={{ gap: 18 }}>
      <View style={{ alignItems: 'center' }}><AccountTile of={own} all={all} pays={first} /></View>
      <FormCard>
        <Field label={t('Name')} value={name} onChange={setName} max={40} placeholder={c.account.product} hint={t('For example: house money. Nobody else sees it.')} />
        <View style={{ gap: 9 }}>
          <Txt size={13.5} w="semi">{t('Color')}</Txt>
          <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 10 }} accessibilityRole="radiogroup">
            {COLORS.map((x) => { const on = lookOf(own, all) === x.look; return <Tap key={x.id} role="radio" label={x.name()} state={{ checked: on }} onPress={() => { tick(); setPaint(x.id); }} style={{ padding: 4, borderRadius: 14, borderWidth: 2, borderColor: on ? color.deep : 'transparent' }}><CardThumb look={x.look} /></Tap>; })}
          </View>
        </View>
      </FormCard>
      <Group>
        <OnOff title={t('Show it on Home')} sub={t('A card that does not show still works')} value={!hidden} onChange={(on) => setHidden(!on)} />
        {c.account.kind === 'savings' ? <OnOff title={t('I want to pay with it')} sub={t('Otherwise it is not offered when you pay')} value={pays} onChange={(on) => { setPays(on); if (!on) setFirst(false); }} /> : null}
        {c.may_pay ? <OnOff title={t('It pays by itself')} sub={t('You are not asked which card, only for your PIN')} value={first} off={!pays} onChange={setFirst} /> : null}
      </Group>
      {failed(w.error)}
      <Go label={t('Save')} busy={w.busy} onPress={() => w.run(() => saved(items.map((x) => (x.account.id === c.account.id ? now : x)), first ? c.account.id : chosen === c.account.id ? undefined : chosen))} />
      <Button kind="plain" label={t('See the account')} onPress={() => openAccount(go, c.account)} />
    </View>
  );
}
