import React, { useEffect, useState, type ReactNode, type Ref } from 'react';
import { KeyboardAvoidingView, Platform, StyleSheet, View } from 'react-native';
import Animated, { FadeInDown, useAnimatedScrollHandler, useAnimatedStyle, useSharedValue, interpolate, Extrapolation } from 'react-native-reanimated';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { Icon, Mark, NightSky, Rosette, Waves, type IconName } from './art/Art';
import { Tap } from './parts';
import { Txt } from './text';
import { t } from '@binas/languages';
import { color, isLight } from './theme';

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
/** In a browser a page can be moved with the keys. */
const KEYS = Platform.OS === 'web' ? { tabIndex: 0 as const } : null;

/** The parts of the page, also when they come inside <>…</>, so that each one gets the same space. */
const flat = (children: ReactNode, path = ''): ReactNode[] => React.Children.toArray(children).flatMap((k) => {
  if (!React.isValidElement<{ children?: ReactNode }>(k)) return [k];
  const key = `${path}${k.key}`;
  return k.type === React.Fragment ? flat(k.props.children, key) : [React.cloneElement(k, { key })];
});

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

type PageProps = Props & {
  /** Home: large buttons on the header. In the Light look they are in a white card that lies over its edge. */
  quick?: ReactNode;
};
export const Screen = (p: PageProps) => (isLight() ? <LightScreen {...p} /> : <FancyScreen {...p} />);

const LIGHT_BAR = 58;
/** A page of the Light look: a white bar, or the large title of a main page, and flat cards. Only Home has a blue head. */
function LightScreen({ title, onBack, actions = [], hero, quick, children, tabs, scrollRef }: PageProps) {
  const inset = useSafeAreaInsets();
  const kids = flat(children);
  const shown = useParts(kids.length);
  // Home and the welcome pages have a blue head in place of a title.
  const home = !title;
  return (
    <View style={{ flex: 1, backgroundColor: color.ground }}>
      {home ? <View style={{ height: inset.top, backgroundColor: color.night }} /> : (
        <View style={{ paddingTop: inset.top, backgroundColor: onBack ? color.white : color.ground, borderBottomWidth: onBack ? 1 : 0, borderBottomColor: color.line }}>
          <View style={{ height: onBack ? LIGHT_BAR : 64, flexDirection: 'row', alignItems: 'center', gap: onBack ? 2 : 10, paddingLeft: onBack ? 6 : 16, paddingRight: 6 }}>
            {onBack ? <Tap onPress={onBack} label={t('Back')} to={0.88} style={side}><Icon name="arrow-left" size={29} one={color.ink} /></Tap> : <View style={{ width: 38, height: 38, borderRadius: 11, backgroundColor: color.deep, alignItems: 'center', justifyContent: 'center' }}><Mark size={24} stroke={color.white} /></View>}
            <Txt accessibilityRole="header" numberOfLines={1} w="semi" size={onBack ? 18.5 : 25} line={1.25} style={{ flex: 1 }}>{title}</Txt>
            {actions.map((a) => <BarButton key={a.label} {...a} ink />)}
          </View>
        </View>
      )}
      <KeyboardAvoidingView behavior="padding" style={{ flex: 1 }}>
        <Animated.ScrollView ref={scrollRef} {...KEYS} showsVerticalScrollIndicator={false} keyboardShouldPersistTaps="handled" contentContainerStyle={{ flexGrow: 1, paddingBottom: inset.bottom + (tabs ? 100 : 24) }}>
          {home && hero ? <View style={{ backgroundColor: color.night, borderBottomLeftRadius: 26, borderBottomRightRadius: 26, paddingHorizontal: 18, paddingTop: onBack ? 0 : 12, paddingBottom: quick ? 66 : 24 }}>{onBack ? <View style={{ marginLeft: -12 }}><Tap onPress={onBack} label={t('Back')} to={0.88} style={side}><Icon name="arrow-left" size={29} tone="onDark" /></Tap></View> : null}{hero}</View> : null}
          <View style={{ paddingHorizontal: 16, paddingTop: 16, gap: 16 }}>
            {home && quick ? <View style={{ marginTop: -66, backgroundColor: color.white, borderRadius: 18, borderWidth: 1, borderColor: color.line, paddingVertical: 12, paddingHorizontal: 6 }}>{quick}</View> : null}
            {!home && hero ? <View style={{ backgroundColor: color.night, borderRadius: 18, padding: 18, overflow: 'hidden' }}>{hero}</View> : null}
            {kids.slice(0, shown).map((k, i) => <View key={(k as { key?: string }).key ?? i}>{k}</View>)}
          </View>
        </Animated.ScrollView>
      </KeyboardAvoidingView>
    </View>
  );
}

/** A page: blue header, and a light sheet with round corners that slides over it. */
function FancyScreen({ title, onBack, actions = [], hero, quick, children, tabs, deco = 'waves', scrollRef }: PageProps) {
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
        <Animated.ScrollView ref={scrollRef} onScroll={onScroll} scrollEventThrottle={16} {...KEYS} showsVerticalScrollIndicator={false} keyboardShouldPersistTaps="handled" contentContainerStyle={{ flexGrow: 1 }}>
          <View style={{ backgroundColor: color.night, overflow: 'hidden', paddingTop: inset.top + (title === undefined ? 14 : BAR), paddingBottom: hero ? 46 : 28 }}>
            <NightSky />
            {hero ? (deco === 'waves' ? <Waves hero opacity={0.3} /> : <View style={{ position: 'absolute', right: -190, top: -150 }}><Rosette size={400} opacity={0.24} /></View>) : null}
            {hero ? <Animated.View style={[{ paddingHorizontal: 20 }, fade]}>{hero}{quick ? <View style={{ paddingTop: 18 }}>{quick}</View> : null}</Animated.View> : null}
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
            {onBack ? <Tap onPress={onBack} label={t('Back')} to={0.88} style={side}><Icon name="arrow-left" size={36} tone="onDark" /></Tap> : <View style={{ marginRight: 12 }}><Mark size={28} /></View>}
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
export const BarButton = ({ icon, label, onPress, badge, ink }: BarAction & { ink?: boolean }) => (
  <Tap onPress={onPress} label={badge ? `${label}, ${badge}` : label} to={0.88} style={side}>
    <Icon name={icon} size={29} tone="onDark" one={ink ? color.ink : undefined} />
    {badge ? <View style={{ position: 'absolute', right: 3, top: 3, minWidth: 18, height: 18, borderRadius: 9, backgroundColor: ink ? color.deep : color.gold, alignItems: 'center', justifyContent: 'center', paddingHorizontal: 4 }}><Txt size={11} w="bold" c={ink ? color.white : color.night} line={1.3}>{String(badge)}</Txt></View> : null}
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
      {onBack ? <View style={{ position: 'absolute', top: inset.top + 6, left: 8 }}><Tap onPress={onBack} label={t('Back')} style={side}><Icon name="arrow-left" size={36} tone="onDark" /></Tap></View> : null}
    </View>
  );
}

/** A page that one thing fills, such as the page of another company. It does not scroll by itself. */
export function FullScreen({ title, onBack, children }: { title: string; onBack: () => void; children: ReactNode }) {
  const inset = useSafeAreaInsets();
  const light = isLight();
  return (
    <View style={{ flex: 1, backgroundColor: color.ground }}>
      <View style={{ paddingTop: inset.top, backgroundColor: light ? color.white : color.night, borderBottomWidth: light ? 1 : 0, borderBottomColor: color.line }}>
        <View style={{ height: LIGHT_BAR, flexDirection: 'row', alignItems: 'center', gap: 2, paddingLeft: 6, paddingRight: 16 }}>
          <Tap onPress={onBack} label={t('Back')} to={0.88} style={side}>{light ? <Icon name="arrow-left" size={29} one={color.ink} /> : <Icon name="arrow-left" size={29} tone="onDark" />}</Tap>
          <Txt accessibilityRole="header" numberOfLines={1} w="semi" size={18.5} line={1.25} c={light ? undefined : color.white} style={{ flex: 1 }}>{title}</Txt>
        </View>
      </View>
      <View style={{ flex: 1, paddingBottom: inset.bottom }}>{children}</View>
    </View>
  );
}
