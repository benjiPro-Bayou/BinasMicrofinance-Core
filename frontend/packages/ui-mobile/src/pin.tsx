import React, { useState } from 'react';
import { View } from 'react-native';
import Animated, { useAnimatedStyle, useSharedValue, withSequence, withTiming, withSpring, useDerivedValue } from 'react-native-reanimated';
import { Icon } from './art/Art';
import { Tap, buzz, tick } from './parts';
import { Txt } from './text';
import { color } from './theme';

function Dot({ on }: { on: boolean }) {
  const v = useDerivedValue(() => withSpring(on ? 1 : 0, { damping: 12, stiffness: 300 }), [on]);
  const a = useAnimatedStyle(() => ({ transform: [{ scale: 0.6 + v.value * 0.6 }], opacity: Math.min(1, Math.max(0, v.value)) }));
  return <View style={{ width: 15, height: 15, borderRadius: 8, borderWidth: 1.3, borderColor: color.gold, alignItems: 'center', justifyContent: 'center' }}><Animated.View style={[{ width: 15, height: 15, borderRadius: 8, backgroundColor: color.gold }, a]} /></View>;
}

/** Six dots and the number keys, for a dark ground. `onFull` gives back an error text, or nothing when the PIN is fine. */
export function PinPad({ onFull, onFinger, size = 74, busy }: { onFull: (pin: string) => string | void; onFinger?: () => void; size?: number; busy?: boolean }) {
  const [pin, setPin] = useState('');
  const [error, setError] = useState('');
  const x = useSharedValue(0);
  const shake = useAnimatedStyle(() => ({ transform: [{ translateX: x.value }] }));
  const key = (d: string) => () => {
    if (pin.length >= 6 || busy) return;
    tick();
    setError('');
    const next = pin + d;
    setPin(next);
    if (next.length < 6) return;
    setTimeout(() => {
      const e = onFull(next);
      setPin('');
      if (!e) return;
      setError(e);
      buzz('error');
      x.value = withSequence(...[-12, 12, -9, 9, -5, 0].map((v) => withTiming(v, { duration: 55 })));
    }, 260);
  };
  const Key = ({ d }: { d: string }) => <Tap onPress={key(d)} label={d} to={0.88} style={{ width: size, height: size, borderRadius: size / 2, borderWidth: 1, borderColor: 'rgba(235,217,176,0.45)', backgroundColor: 'rgba(255,255,255,0.08)', alignItems: 'center', justifyContent: 'center' }}><Txt w="display" size={size * 0.38} c={color.white}>{d}</Txt></Tap>;
  const side = { width: size, height: size, alignItems: 'center', justifyContent: 'center' } as const;
  return (
    <View style={{ alignItems: 'center', gap: size * 0.28 }}>
      <Animated.View style={[{ flexDirection: 'row', gap: 17 }, shake]} accessible accessibilityLiveRegion="polite" accessibilityLabel={`${pin.length} of 6 digits`}>{[0, 1, 2, 3, 4, 5].map((i) => <Dot key={i} on={i < pin.length} />)}</Animated.View>
      <View style={{ minHeight: 40, justifyContent: 'center', paddingHorizontal: 10 }}><Txt size={14} w="medium" center c="#FFC9C1" accessibilityLiveRegion="polite">{error}</Txt></View>
      <View style={{ gap: size * 0.17, opacity: busy ? 0.4 : 1 }}>
        {['123', '456', '789'].map((r) => <View key={r} style={{ flexDirection: 'row', gap: size * 0.39 }}>{[...r].map((d) => <Key key={d} d={d} />)}</View>)}
        <View style={{ flexDirection: 'row', gap: size * 0.39 }}>
          {onFinger ? <Tap onPress={onFinger} label="Use fingerprint" style={side} to={0.88}><Icon name="fingerprint" size={size * 0.56} tone="onDark" /></Tap> : <View style={side} />}
          <Key d="0" />
          <Tap onPress={() => { tick(); setPin(pin.length < 6 ? pin.slice(0, -1) : pin); }} label="Delete the last digit" style={side} to={0.88}><Icon name="delete" size={size * 0.5} tone="onDark" /></Tap>
        </View>
      </View>
    </View>
  );
}
