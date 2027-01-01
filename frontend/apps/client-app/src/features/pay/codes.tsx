import React, { useState } from 'react';
import { View } from 'react-native';
import Svg, { Path } from 'react-native-svg';
import { typedMoney } from '@binas/format';
import { t } from '@binas/languages';
import { Button, Card, Field, FormCard, Group, Note, P, Row, Screen, Select, Txt, buzz, color } from '@binas/ui-mobile';
import { useStore } from '../../data/store';
import { useGo } from '../../navigation/go';
import { useCards } from '../accounts/cards';
import { loaded } from '../loaded';
import { amountText, isZero, plainAmount } from '../say';
import { Camera } from './camera';
import { readCode, squares, written } from './qr';

/** The own QR code. Who reads it still sees the name that the server gives. */
export function MyQr() {
  const go = useGo();
  const { cards, own } = useCards();
  const me = useStore((s) => s.me);
  const start = useStore((s) => s.start);
  const [pick, setPick] = useState('');
  const [text, setText] = useState('');
  const can = own.filter((a) => a.kind === 'savings' && a.state === 'active');
  const a = can.find((x) => x.id === (pick || cards.data?.default_id)) ?? can[0];
  const amount = plainAmount(text);
  const wants = amount && !isZero(amount) ? amount : undefined;
  const code = a && start ? squares(written({ institution: start.institution, to: a.number, amount: wants })) : null;
  return (
    <Screen title={t('Receive money')} onBack={go.back}>
      {loaded(cards, () => (a && code ? (
        <>
          <Card style={{ alignItems: 'center', gap: 12 }}>
            <View accessible accessibilityRole="image" accessibilityLabel={t('My QR code')} style={{ backgroundColor: '#FFFFFF', padding: 14, borderRadius: 16 }}>
              <Svg width={224} height={224} viewBox={`0 0 ${code.size} ${code.size}`}><Path d={code.path} fill="#0A1740" /></Svg>
            </View>
            <Txt w="display" size={20} center>{me?.name ?? ''}</Txt>
            <Txt size={14.5} nums c={color.sub}>{a.number}</Txt>
            {wants ? <Txt w="semi" size={17} nums>{`${a.currency} ${amountText(wants)}`}</Txt> : null}
          </Card>
          <P>{t('Show this to somebody who wants to pay you. The code has your account number and nothing else about you.')}</P>
          <FormCard>
            {can.length > 1 ? <Select label={t('The money goes to')} value={a.id} onChange={setPick} options={can.map((x) => ({ id: x.id, label: x.product, sub: x.number }))} /> : null}
            <Field label={t('Amount, {currency}', { currency: a.currency })} value={text} onChange={(x) => setText(typedMoney(x))} keys="decimal-pad" hint={t('You can leave it empty')} />
          </FormCard>
          <Group><Row icon="at-sign" title={t('My short names')} sub={t('So that others find you without your account number')} onPress={() => go.to('Aliases')} /></Group>
        </>
      ) : <P center>{t('You have no account that can get money.')}</P>))}
    </Screen>
  );
}

/** Reads the code of somebody else. The name, the amount and the fee still come before the PIN. */
export function Scan() {
  const go = useGo();
  const start = useStore((s) => s.start);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const read = (x: string) => {
    const code = readCode(x);
    const no = !code ? t('This is no code for a payment here.') : code.institution !== start?.institution ? t('This code is from another institution. Ask for the account number and pay to another bank.') : '';
    setError(no);
    buzz(no ? 'error' : 'success');
    if (code && !no) go.swap('Send', { to: code.to, amount: code.amount });
  };
  return (
    <Screen title={t('Scan to pay')} onBack={go.back}>
      {Camera ? <><Camera onCode={read} /><P center>{t('Hold the phone over the QR code of the receiver.')}</P></> : (
        <FormCard><Field label={t('What stands in the code')} value={text} onChange={(x) => { setText(x); setError(''); }} max={500} hint={t('A browser cannot use the camera here')} /><Button label={t('Read it')} disabled={!text.trim()} onPress={() => read(text)} /></FormCard>
      )}
      {error ? <Note kind="bad">{error}</Note> : null}
      <Group>
        <Row icon="send" title={t('Send money')} sub={t('With a phone number, a chosen name or an account number')} onPress={() => go.swap('Send', {})} />
        <Row icon="qr-code" title={t('Receive money')} sub={t('Show your own code')} onPress={() => go.swap('MyQr')} />
      </Group>
    </Screen>
  );
}
