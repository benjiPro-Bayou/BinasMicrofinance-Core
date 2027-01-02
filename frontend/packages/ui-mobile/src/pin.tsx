import React, { useState } from 'react';
import { View } from 'react-native';
import Animated, { useAnimatedStyle, useSharedValue, withSequence, withTiming, withSpring, useDerivedValue } from 'react-native-reanimated';
import { Icon } from './art/Art';
import { Tap, buzz, tick } from './parts';
import { Txt } from './text';
import { t } from '@binas/languages';
import { color, isLight } from './theme';

function Dot({ on }: { on: boolean }) {
  const v = useDerivedValue(() => withSpring(on ? 1 : 0, { damping: 12, stiffness: 300 }), [on]);
  const a = useAnimatedStyle(() => ({ transform: [{ scale: 0.6 + v.value * 0.6 }], opacity: Math.min(1, Math.max(0, v.value)) }));
  const c = isLight() ? color.deep : color.gold;
  return <View style={{ width: 15, height: 15, borderRadius: 8, borderWidth: 1.3, borderColor: c, alignItems: 'center', justifyContent: 'center' }}><Animated.View style={[{ width: 15, height: 15, borderRadius: 8, backgroundColor: c }, a]} /></View>;
}

/** Six dots and the number keys, for a dark ground, or as white keys on the light ground of the Light look. `onFull` gives back an error text, or nothing when the PIN is fine. While it asks, the keys wait. */
export function PinPad({ onFull, onFinger, size = 74 }: { onFull: (pin: string) => string | void | Promise<string | void>; onFinger?: () => void; size?: number }) {
  const [pin, setPin] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const x = useSharedValue(0);
  const shake = useAnimatedStyle(() => ({ transform: [{ translateX: x.value }] }));
  const key = (d: string) => () => {
    if (pin.length >= 6 || busy) return;
    tick();
    setError('');
    const next = pin + d;
    setPin(next);
    if (next.length < 6) return;
    setBusy(true);
    setTimeout(async () => {
      const e = await onFull(next);
      setBusy(false);
      setPin('');
      if (!e) return;
      setError(e);
      buzz('error');
      x.value = withSequence(...[-12, 12, -9, 9, -5, 0].map((v) => withTiming(v, { duration: 55 })));
    }, 260);
  };
  const light = isLight();
  const keyColor = light ? color.ink : undefined;
  const Key = ({ d }: { d: string }) => light ? <Tap onPress={key(d)} label={d} to={0.95} style={[side, { borderRadius: 12, borderWidth: 1, borderColor: color.line, backgroundColor: color.white }]}><Txt w="semi" size={23}>{d}</Txt></Tap> : <Tap onPress={key(d)} label={d} to={0.88} style={{ width: size, height: size, borderRadius: size / 2, borderWidth: 1, borderColor: color.goldLine, backgroundColor: 'rgba(255,255,255,0.08)', alignItems: 'center', justifyContent: 'center' }}><Txt w="display" size={size * 0.38} c={color.white}>{d}</Txt></Tap>;
  const side = light ? { flex: 1, height: size * 0.8, alignItems: 'center', justifyContent: 'center' } as const : { width: size, height: size, alignItems: 'center', justifyContent: 'center' } as const;
  return (
    <View style={{ alignItems: 'center', gap: light ? 8 : size * 0.28 }}>
      <Animated.View style={[{ flexDirection: 'row', gap: 17 }, shake]} accessible accessibilityRole="image" accessibilityLiveRegion="polite" accessibilityLabel={t('{n} of 6 digits', { n: pin.length })}>{[0, 1, 2, 3, 4, 5].map((i) => <Dot key={i} on={i < pin.length} />)}</Animated.View>
      <View style={{ minHeight: 40, justifyContent: 'center', paddingHorizontal: 10 }}><Txt size={14} w="medium" center c={light ? color.red : '#FFC9C1'} accessibilityLiveRegion="polite">{error}</Txt></View>
      <View style={{ gap: light ? 10 : size * 0.17, opacity: busy ? 0.4 : 1, alignSelf: light ? 'stretch' : undefined }}>
        {['123', '456', '789'].map((r) => <View key={r} style={{ flexDirection: 'row', gap: light ? 10 : size * 0.39 }}>{[...r].map((d) => <Key key={d} d={d} />)}</View>)}
        <View style={{ flexDirection: 'row', gap: light ? 10 : size * 0.39 }}>
          {onFinger ? <Tap onPress={onFinger} label={t('Use fingerprint')} style={side} to={0.88}><Icon name="fingerprint" size={size * 0.56} tone="onDark" one={keyColor} /></Tap> : <View style={side} />}
          <Key d="0" />
          <Tap onPress={() => { tick(); setPin(pin.length < 6 ? pin.slice(0, -1) : pin); }} label={t('Delete the last digit')} style={side} to={0.88}><Icon name="delete" size={size * 0.5} tone="onDark" one={keyColor} /></Tap>
        </View>
      </View>
    </View>
  );
}
