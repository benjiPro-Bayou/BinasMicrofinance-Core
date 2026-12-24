import React, { useEffect, useState, type ReactNode, type Ref } from 'react';
import { KeyboardAvoidingView, StyleSheet, View } from 'react-native';
import Animated, { FadeInDown, useAnimatedScrollHandler, useAnimatedStyle, useSharedValue, interpolate, Extrapolation } from 'react-native-reanimated';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { Icon, Mark, NightSky, Rosette, Waves, type IconName } from './art/Art';
import { Tap } from './parts';
import { Txt } from './text';
import { color } from './theme';

export type BarAction = { icon: IconName; label: string; onPress: () => void; badge?: number };
type Props = {
  title?: string;
  /** Shows the back arrow. Without it the page is one of the five main pages. */
  onBack?: () => void;
  actions?: BarAction[];
  /** Content on the blue, above the light sheet. */
  hero?: ReactNode;
  children: ReactNode;
  /** Room for the bottom bar. */
  tabs?: boolean;
  deco?: 'waves' | 'rosette';
  scrollRef?: Ref<Animated.ScrollView>;
};
const BAR = 56;

/** The parts of the page, also when they come inside <>…</>, so that each one gets the same space. */
const flat = (children: ReactNode): ReactNode[] => React.Children.toArray(children).flatMap((k) => (React.isValidElement<{ children?: ReactNode }>(k) && k.type === React.Fragment ? flat(k.props.children) : [k]));

/** A long page shows its first parts at once and adds the others one after another, so that it opens without a pause. */
const AT_ONCE = 3;
function useParts(count: number) {
  const [shown, setShown] = useState(AT_ONCE);
  useEffect(() => {
    if (shown >= count) return;
    const t = setTimeout(() => setShown((n) => n + 1), 50);
    return () => clearTimeout(t);
  }, [shown, count]);
  return shown;
}

/** A page: blue header, and a light sheet with round corners that slides over it. */
export function Screen({ title, onBack, actions = [], hero, children, tabs, deco = 'waves', scrollRef }: Props) {
  const inset = useSafeAreaInsets();
  const y = useSharedValue(0);
  const onScroll = useAnimatedScrollHandler((e) => { y.value = e.contentOffset.y; });
  const reach = hero ? 60 : 8;
  const cover = useAnimatedStyle(() => ({ opacity: interpolate(y.value, [reach * 0.3, reach], [0, 1], Extrapolation.CLAMP) }));
  const fade = useAnimatedStyle(() => ({ opacity: interpolate(y.value, [0, 160], [1, 0.25], Extrapolation.CLAMP), transform: [{ translateY: Math.max(0, y.value) * 0.28 }] }));
  const kids = flat(children);
  const shown = useParts(kids.length);
  return (
    <View style={{ flex: 1, backgroundColor: color.ground }}>
      <KeyboardAvoidingView behavior="padding" style={{ flex: 1 }}>
        <Animated.ScrollView ref={scrollRef} onScroll={onScroll} scrollEventThrottle={16} showsVerticalScrollIndicator={false} keyboardShouldPersistTaps="handled" contentContainerStyle={{ flexGrow: 1 }}>
          <View style={{ backgroundColor: color.night, overflow: 'hidden', paddingTop: inset.top + (title === undefined ? 14 : BAR), paddingBottom: hero ? 46 : 28 }}>
            <NightSky />
            {hero ? (deco === 'waves' ? <Waves hero opacity={0.3} /> : <View style={{ position: 'absolute', right: -190, top: -150 }}><Rosette size={400} opacity={0.24} /></View>) : null}
            {hero ? <Animated.View style={[{ paddingHorizontal: 20 }, fade]}>{hero}</Animated.View> : null}
          </View>
          <View style={{ flexGrow: 1, marginTop: -26, borderTopLeftRadius: 26, borderTopRightRadius: 26, backgroundColor: color.ground, paddingHorizontal: 18, paddingTop: 24, paddingBottom: inset.bottom + (tabs ? 124 : 28), gap: 18 }}>
            {kids.slice(0, shown).map((k, i) => <Animated.View key={(k as { key?: string }).key ?? i} entering={i < 7 ? FadeInDown.duration(340).delay(i < AT_ONCE ? 40 + i * 45 : 0) : undefined}>{k}</Animated.View>)}
          </View>
        </Animated.ScrollView>
      </KeyboardAvoidingView>
      {title === undefined ? (
        <Animated.View style={[{ position: 'absolute', left: 0, right: 0, top: 0, height: inset.top, backgroundColor: color.night, pointerEvents: 'none' }, cover]} />
      ) : (
        <View style={{ position: 'absolute', left: 0, right: 0, top: 0, paddingTop: inset.top, pointerEvents: 'box-none' }}>
          <Animated.View style={[StyleSheet.absoluteFill, { overflow: 'hidden', backgroundColor: color.night }, cover]}><NightSky /></Animated.View>
          <View style={{ height: BAR, flexDirection: 'row', alignItems: 'center', paddingHorizontal: onBack ? 8 : 20 }}>
            {onBack ? <Tap onPress={onBack} label="Back" to={0.88} style={side}><Icon name="arrow-left" size={36} tone="onDark" /></Tap> : <View style={{ marginRight: 12 }}><Mark size={28} /></View>}
            <Txt accessibilityRole="header" numberOfLines={1} w={onBack ? 'medium' : 'display'} size={onBack ? 17 : 26} c={color.white} center={!!onBack} style={{ flex: 1 }}>{title}</Txt>
            {actions.map((a) => <BarButton key={a.label} {...a} />)}
            {onBack && !actions.length ? <View style={side} /> : null}
          </View>
        </View>
      )}
    </View>
  );
}
const side = { width: 48, height: 48, alignItems: 'center', justifyContent: 'center' } as const;
export const BarButton = ({ icon, label, onPress, badge }: BarAction) => (
  <Tap onPress={onPress} label={badge ? `${label}, ${badge}` : label} to={0.88} style={side}>
    <Icon name={icon} size={29} tone="onDark" />
    {badge ? <View style={{ position: 'absolute', right: 3, top: 3, minWidth: 18, height: 18, borderRadius: 9, backgroundColor: color.gold, alignItems: 'center', justifyContent: 'center', paddingHorizontal: 4 }}><Txt size={11} w="bold" c={color.night} line={1.3}>{String(badge)}</Txt></View> : null}
  </Tap>
);

/** Full dark page for the PIN. */
export function DarkPage({ children, onBack }: { children: ReactNode; onBack?: () => void }) {
  const inset = useSafeAreaInsets();
  return (
    <View style={{ flex: 1, backgroundColor: color.night }}>
      <NightSky />
      <View style={{ position: 'absolute', top: -250, left: 0, right: 0, alignItems: 'center' }}><Rosette size={400} opacity={0.34} /></View>
      <View style={{ flex: 1, paddingTop: inset.top + 12, paddingBottom: inset.bottom + 14, paddingHorizontal: 20 }}>{children}</View>
      {onBack ? <View style={{ position: 'absolute', top: inset.top + 6, left: 8 }}><Tap onPress={onBack} label="Back" style={side}><Icon name="arrow-left" size={36} tone="onDark" /></Tap></View> : null}
    </View>
  );
}
