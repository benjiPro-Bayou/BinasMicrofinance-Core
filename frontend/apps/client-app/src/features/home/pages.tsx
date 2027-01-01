import React, { useEffect } from 'react';
import { View } from 'react-native';
import { t } from '@binas/languages';
import { AccountCard, Button, DOTS, Eye, H, Note, P, Screen, Txt, color } from '@binas/ui-mobile';
import * as session from '../../data/session';
import { useSeen, useStore } from '../../data/store';
import { useGo } from '../../navigation/go';
import { amountText, useWork } from '../say';
import { lowerText } from '../signin/pages';

export function Home() {
  const go = useGo();
  const me = useStore((s) => s.me);
  const accounts = useStore((s) => s.accounts);
  const { seen, flip } = useSeen();
  const w = useWork();
  useEffect(() => { void w.run(session.loadAccounts); }, []);
  if (!me) return null;
  return (
    <Screen actions={[{ icon: 'settings', label: t('Settings'), onPress: () => go.to('Settings') }]} hero={<View style={{ flexDirection: 'row', alignItems: 'center', gap: 10 }}><View style={{ flex: 1, gap: 4 }}><Txt size={15} c={color.onDark}>{t('Hello')}</Txt><Txt w="display" size={28} c={color.white}>{me.name}</Txt></View></View>}>
      {me.lower_until && me.lower_most ? <Note>{lowerText(`${me.currency ?? ''} ${amountText(me.lower_most)}`.trim(), me.lower_until)}</Note> : null}
      <H>{t('My accounts')}</H>
      {(accounts ?? []).map((a, n) => <AccountCard key={a.id} width="100%" look={n % 2 ? 'Midnight' : 'Sapphire'} name={a.product} number={a.number} note={a.currency} value={seen(a.id) ? amountText(a.free) : DOTS} eye={<Eye on={seen(a.id)} of={a.product} onPress={() => flip(a.id)} tone="onDark" />} />)}
      {accounts && !accounts.length ? <P>{t('You have no account that can be used in the app. Please ask your branch.')}</P> : null}
      {w.error ? <><Note kind="bad">{w.error}</Note><Button kind="plain" label={t('Try again')} onPress={() => w.run(session.loadAccounts)} /></> : null}
      <Button kind="plain" icon="settings" label={t('Settings')} onPress={() => go.to('Settings')} />
      <Button kind="plain" icon="log-out" label={t('Sign out')} onPress={() => session.signOut()} />
    </Screen>
  );
}
