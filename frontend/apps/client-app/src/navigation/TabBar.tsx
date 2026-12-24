import React from 'react';
import { View } from 'react-native';
import Animated, { useAnimatedStyle, useDerivedValue, withSpring } from 'react-native-reanimated';
import { LinearGradient } from 'expo-linear-gradient';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import type { BottomTabBarProps } from '@react-navigation/bottom-tabs';
import { Icon, Tap, Txt, color, isLight, tick, type IconName } from '@binas/ui-mobile';
import type { MainPage } from './routes';

const ITEMS: Record<MainPage, [string, IconName]> = { Home: ['Home', 'house'], Accounts: ['Accounts', 'wallet'], Pay: ['Pay', 'send'], MiniApps: ['Mini apps', 'layout-grid'], More: ['More', 'menu'] };

function Item({ name, on, press }: { name: MainPage; on: boolean; press: () => void }) {
  const [label, icon] = ITEMS[name];
  const lift = useDerivedValue(() => withSpring(on ? 1 : 0, { damping: 15, stiffness: 220 }), [on]);
  const up = useAnimatedStyle(() => ({ transform: [{ translateY: -2 * lift.value }, { scale: 1 + 0.08 * lift.value }] }));
  if (isLight()) return (
    <Tap onPress={press} role="tab" state={{ selected: on }} label={label} to={0.92} style={{ flex: 1, height: 64, alignItems: 'center', justifyContent: 'flex-end', paddingBottom: 7, gap: 3 }}>
      {name === 'Pay'
        ? <View style={{ position: 'absolute', top: -22, width: 60, height: 60, borderRadius: 30, borderWidth: 4, borderColor: color.white, backgroundColor: color.deep, alignItems: 'center', justifyContent: 'center' }}><Icon name={icon} size={30} tone="onDark" /></View>
        : <View style={{ width: 56, height: 30, borderRadius: 15, backgroundColor: on ? color.tint : 'transparent', alignItems: 'center', justifyContent: 'center' }}><Icon name={icon} size={28} one={on ? color.deep : color.sub} /></View>}
      <Txt size={12.5} w={on ? 'semi' : 'medium'} c={on ? color.deep : color.sub} numberOfLines={1} maxFontSizeMultiplier={1.1}>{label}</Txt>
    </Tap>
  );
  const text = <Txt size={12} w={on ? 'semi' : 'medium'} c={on ? color.gold : color.onDark} numberOfLines={1} maxFontSizeMultiplier={1.1}>{label}</Txt>;
  return (
    <Tap onPress={press} role="tab" state={{ selected: on }} label={label} to={0.92} style={{ flex: 1, height: 64, alignItems: 'center', justifyContent: 'flex-end', paddingBottom: 9, gap: 3 }}>
      {name === 'Pay' ? (
        <View style={{ position: 'absolute', top: -27, width: 64, height: 64, borderRadius: 32, backgroundColor: color.night, alignItems: 'center', justifyContent: 'center' }}>
          <LinearGradient colors={['#3A6CE0', '#143A94']} style={{ width: 54, height: 54, borderRadius: 27, borderWidth: 1, borderColor: color.gold, alignItems: 'center', justifyContent: 'center' }}><Animated.View style={up}><Icon name={icon} size={33} tone="onDark" /></Animated.View></LinearGradient>
        </View>
      ) : <Animated.View style={up}><Icon name={icon} size={28} tone={on ? 'gold' : 'onDark'} /></Animated.View>}
      {text}
    </Tap>
  );
}

/** The bar at the bottom, with the raised Pay button. */
export function TabBar({ state, navigation }: BottomTabBarProps) {
  const inset = useSafeAreaInsets();
  return (
    <View style={[{ position: 'absolute', flexDirection: 'row', paddingHorizontal: 4 }, isLight()
      ? { left: 0, right: 0, bottom: 0, height: 65 + inset.bottom, paddingBottom: inset.bottom, backgroundColor: color.white, borderTopWidth: 1, borderTopColor: color.line }
      : { left: 12, right: 12, bottom: Math.max(12, inset.bottom + 6), height: 64, borderRadius: 24, backgroundColor: color.night, boxShadow: '0 12px 28px -6px rgba(10,23,64,0.5)' }]} accessibilityRole="tablist">
      {state.routes.map((r, i) => (
        <Item key={r.key} name={r.name as MainPage} on={i === state.index} press={() => {
          const e = navigation.emit({ type: 'tabPress', target: r.key, canPreventDefault: true });
          if (i !== state.index && !e.defaultPrevented) { tick(); navigation.navigate(r.name); }
        }} />
      ))}
    </View>
  );
}
