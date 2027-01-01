import React, { useEffect, useState } from 'react';
import { View } from 'react-native';
import { t } from '@binas/languages';
import { Button, Group, Note, P, Row, Screen, Switch, Txt, color } from '@binas/ui-mobile';
import { useMine } from '../../data/mine';
import type { Inbox as Box, Ways as Chosen } from '../../data/server';
import { mine } from '../../data/session';
import { showBanner } from '../../data/store';
import { useGo } from '../../navigation/go';
import { failed, loaded } from '../loaded';
import { momentText, useWork, why } from '../say';

/** Every message for this client can be read again here, whatever way it took. */
export function Inbox() {
  const go = useGo();
  const box = useMine<Box>('/inbox');
  const [older, setOlder] = useState<{ items: Box['items']; next?: string }>();
  const w = useWork();
  const top = box.data?.items[0]?.id;
  const unread = box.data?.unread;
  // What was new stays marked while the page is open.
  const [fresh, setFresh] = useState<string[]>([]);
  useEffect(() => {
    if (!top || !unread) return;
    setFresh((now) => [...now, ...box.data!.items.filter((m) => !m.read).map((m) => m.id)]);
    void mine('POST', '/inbox/read', { until: top }).catch(() => {});
  }, [top, unread]);
  const next = older ? older.next : box.data?.next;
  const more = () => w.run(async () => { const got = await mine<Box>('GET', `/inbox?cursor=${encodeURIComponent(next!)}`); setOlder({ items: [...(older?.items ?? []), ...got.items], next: got.next }); });
  return (
    <Screen title={t('Messages')} onBack={go.back} actions={[{ icon: 'settings', label: t('How messages come'), onPress: () => go.to('Ways') }]}>
      {loaded(box, (d) => {
        const seen = new Set<string>();
        const items = [...d.items, ...(older?.items ?? [])].filter((m) => !seen.has(m.id) && seen.add(m.id));
        return items.length ? (
          <>
            <Group>{items.map((m) => (
              <View key={m.id} style={{ paddingVertical: 14, gap: 4 }}>
                <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}><Txt w="semi" size={15.5} style={{ flex: 1 }}>{m.title}</Txt>{!m.read || fresh.includes(m.id) ? <View style={{ borderRadius: 9, backgroundColor: color.deep, paddingHorizontal: 8, paddingVertical: 1 }}><Txt size={11.5} w="semi" c={color.white}>{t('New')}</Txt></View> : null}</View>
                <Txt size={14.5} line={1.5} selectable>{m.text}</Txt>
                <Txt size={12.5} c={color.sub}>{momentText(m.at)}</Txt>
              </View>
            ))}</Group>
            {failed(w.error)}
            {next ? <Button kind="plain" label={w.busy ? t('One moment') : t('Show older messages')} disabled={w.busy} onPress={more} /> : null}
          </>
        ) : <P center>{t('There are no messages yet.')}</P>;
      })}
    </Screen>
  );
}

export function Ways() {
  const go = useGo();
  const ways = useMine<Chosen>('/ways');
  const [now, setNow] = useState<Chosen>();
  const save = (next: Chosen, before: Chosen) => { setNow(next); mine('PUT', '/ways', next).catch((e) => { setNow(before); showBanner(t('This was not saved.'), why(e), 'alert-triangle'); }); };
  return (
    <Screen title={t('How messages come')} onBack={go.back}>
      {loaded(ways, (kept) => {
        const c = now ?? kept;
        return (
          <Group>
            <Row icon="bell" title={t('In this app')} sub={t('Always. You can read each message again.')} />
            <Row icon="message-square" title={t('SMS')} right={<Switch label={t('SMS')} value={c.sms} onChange={(sms) => save({ ...c, sms }, c)} />} />
            <Row icon="at-sign" title={t('Email')} right={<Switch label={t('Email')} value={c.email} onChange={(email) => save({ ...c, email }, c)} />} />
          </Group>
        );
      })}
      <Note>{t('Codes and messages about your safety always come by SMS, also when it is off here.')}</Note>
    </Screen>
  );
}
