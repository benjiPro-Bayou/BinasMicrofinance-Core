import React, { type ReactNode } from 'react';
import { Pressable, StyleSheet, View, type StyleProp, type ViewStyle } from 'react-native';
import { LinearGradient } from 'expo-linear-gradient';
import * as Haptics from 'expo-haptics';
import Animated, { useAnimatedStyle, useSharedValue, withSpring, withTiming } from 'react-native-reanimated';
import { Icon, Mark, NightSky, Rosette, Waves, type IconName, type IconTone } from './art/Art';
import { color, isLight, LOOKS, round, shadow, type LookName } from './theme';
import { t } from '@binas/languages';
import { Txt } from './text';

export const tick = () => { Haptics.selectionAsync().catch(() => {}); };
export const buzz = (kind: 'success' | 'error') => {
  Haptics.notificationAsync(kind === 'success' ? Haptics.NotificationFeedbackType.Success : Haptics.NotificationFeedbackType.Error).catch(() => {});
};

const AnimatedPressable = Animated.createAnimatedComponent(Pressable);

type TapProps = { onPress?: () => void; style?: StyleProp<ViewStyle>; children: ReactNode; label?: string; role?: 'button' | 'link' | 'tab' | 'checkbox' | 'radio' | 'switch'; state?: { selected?: boolean; checked?: boolean; disabled?: boolean; expanded?: boolean }; to?: number; disabled?: boolean };
/** Everything a finger can press: it gives way a little under the finger. */
export function Tap({ onPress, style, children, label, role = 'button', state, to = 0.97, disabled }: TapProps) {
  const down = useSharedValue(0);
  const a = useAnimatedStyle(() => ({ transform: [{ scale: 1 - down.value * (1 - to) }], opacity: (disabled ? 0.45 : 1) * (1 - down.value * 0.12) }), [disabled, to]);
  return (
    <AnimatedPressable
      onPress={onPress} disabled={disabled || !onPress} accessible accessibilityRole={role} accessibilityLabel={label} aria-disabled={!!disabled} aria-checked={state?.checked} aria-selected={state?.selected} aria-expanded={state?.expanded}
      onPressIn={() => { down.value = withTiming(1, { duration: 80 }); }} onPressOut={() => { down.value = withSpring(0, { damping: 14, stiffness: 260 }); }}
      style={[style, a]}
    >{children}</AnimatedPressable>
  );
}

export function Button({ label, onPress, kind = 'main', icon, disabled }: { label: string; onPress?: () => void; kind?: 'main' | 'plain' | 'danger'; icon?: IconName; disabled?: boolean }) {
  const main = kind === 'main';
  const inner = (
    <>
      {icon ? <Icon name={icon} size={22} tone={main ? 'onDark' : kind === 'danger' ? 'red' : 'blue'} /> : null}
      <Txt w="semi" size={15.5} c={main ? color.white : kind === 'danger' ? color.bad : color.ink} center style={{ flexShrink: 1 }}>{label}</Txt>
    </>
  );
  return (
    <Tap onPress={onPress && (() => { tick(); onPress(); })} disabled={disabled} label={label} style={[{ borderRadius: round.button }, main && !disabled && !isLight() ? { boxShadow: '0 10px 22px -12px rgba(20,58,148,0.8)' } : null]}>
      {main
        ? <LinearGradient colors={isLight() ? [color.deep, color.deep] : ['#2152C4', color.deep]} style={btn()}>{inner}</LinearGradient>
        : <View style={[btn(), { backgroundColor: color.white, borderWidth: 1, borderColor: kind === 'danger' ? '#E6BDB9' : '#CDD6EA' }]}>{inner}</View>}
    </Tap>
  );
}
export const Buttons = ({ children }: { children: ReactNode }) => <View style={{ gap: 10 }}>{children}</View>;

export const Card = ({ children, style, pad = 18 }: { children: ReactNode; style?: StyleProp<ViewStyle>; pad?: number }) => <View style={[card(), { padding: pad }, style]}>{children}</View>;

export type Tone = 'good' | 'wait' | 'bad' | 'info';
const chipColors = (tone: Tone): [string, string] => ({ good: [color.goodBg, color.good], wait: [color.waitBg, color.warn], bad: [color.badBg, color.bad], info: [color.infoBg, color.deep] } as Record<Tone, [string, string]>)[tone];
export const Chip = ({ tone = 'info', children }: { tone?: Tone; children: string }) => (
  <View style={{ alignSelf: 'center', backgroundColor: chipColors(tone)[0], borderRadius: isLight() ? 99 : 7, paddingHorizontal: 8, paddingVertical: 2 }}><Txt size={12.5} w="semi" c={chipColors(tone)[1]}>{children}</Txt></View>
);
export const DefaultTag = () => (
  <View style={{ borderRadius: 99, borderWidth: 1, borderColor: isLight() ? color.tint : color.gold, backgroundColor: isLight() ? color.tint : color.night, paddingHorizontal: 9, paddingVertical: 1 }}><Txt size={11.5} w="semi" c={isLight() ? '#0A4FAE' : color.gold}>{t('Default')}</Txt></View>
);

/** Shows or hides an amount. */
export const Eye = ({ on, of, onPress, tone, size = 25, box = 44 }: { on: boolean; of: string; onPress: () => void; tone?: IconTone; size?: number; box?: number }) => (
  <Tap onPress={() => { tick(); onPress(); }} label={on ? t('Hide {what}', { what: of }) : t('Show {what}', { what: of })} to={0.88} style={{ width: box, height: box, alignItems: 'center', justifyContent: 'center' }}><Icon name={on ? 'eye' : 'eye-off'} size={size} tone={tone} /></Tap>
);

export const H = ({ children, more, onMore, eye }: { children: string; more?: string; onMore?: () => void; eye?: ReactNode }) => (
  <View style={{ flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginTop: 6, marginBottom: -6, minHeight: more || eye ? 44 : 30 }}>
    <Txt w="display" size={21} accessibilityRole="header" aria-level={2} style={{ flex: 1 }}>{children}</Txt>
    {eye}
    {more ? <Tap onPress={onMore} label={`${more}, ${children}`} style={{ flexDirection: 'row', alignItems: 'center', gap: 3, minHeight: 44 }}><Txt w="semi" size={14.5} c={color.deep}>{more}</Txt><Icon name="chevron-right" size={16} /></Tap> : null}
  </View>
);

/** A round pearl button with an icon or two letters. */
export const Bead = ({ icon, letters, size = 44, tone }: { icon?: IconName; letters?: string; size?: number; tone?: IconTone }) => isLight() ? (
  <View style={{ width: size, height: size, borderRadius: size / 4, backgroundColor: color.tint, alignItems: 'center', justifyContent: 'center' }}>{icon ? <Icon name={icon} size={size * 0.6} tone={tone} /> : <Txt size={14} w="semi" c={color.deep}>{letters}</Txt>}</View>
) : (
  <LinearGradient colors={['#FFFFFF', '#FFFFFF', color.tint]} style={{ width: size, height: size, borderRadius: size / 2, borderWidth: 1, borderColor: color.pearlLine, alignItems: 'center', justifyContent: 'center' }}>
    {icon ? <Icon name={icon} size={size * 0.56} tone={tone} /> : <Txt size={14} w="semi" c={color.deep}>{letters}</Txt>}
  </LinearGradient>
);
export const Ring = ({ children, size = 58, dark }: { children: ReactNode; size?: number; dark?: boolean }) => (
  <View style={{ width: size, height: size, borderRadius: size / 2, borderWidth: 1, borderColor: dark ? color.gold : isLight() ? color.tint : '#C9D4EC', backgroundColor: isLight() ? (dark ? color.white : color.tint) : dark ? 'rgba(255,255,255,0.06)' : color.white, alignItems: 'center', justifyContent: 'center' }}>
    {typeof children === 'string' ? <Txt w={isLight() ? 'semi' : 'medium'} size={Math.max(14, size * 0.33)} c={dark && !isLight() ? color.white : color.deep}>{children}</Txt> : children}
  </View>
);

export type RowProps = { icon?: IconName; letters?: string; lead?: ReactNode; title: string; sub?: string; value?: string; /** An amount below the title, with room for millions. */ amount?: string; valueColor?: string; under?: string; chip?: [Tone, string]; tag?: boolean; onPress?: () => void; right?: ReactNode; /** A button of its own beside the row. It lies outside of the row that can be pressed, for screen readers. */ button?: ReactNode; iconTone?: IconTone };
export function Row({ icon, letters, lead, title, sub, amount, value, valueColor, under, chip, tag, onPress, right, button, iconTone }: RowProps) {
  const body = (
    <View style={{ flexDirection: 'row', alignItems: 'center', gap: 14, minHeight: 70, paddingVertical: 12 }}>
      {lead ?? (icon || letters ? <Bead icon={icon} letters={letters} tone={iconTone} /> : null)}
      <View style={{ flex: 1, gap: 2 }}>
        <View style={{ flexDirection: 'row', alignItems: 'center', flexWrap: 'wrap', columnGap: 8, rowGap: 2 }}><Txt w="semi" size={15.5} line={1.3}>{title}</Txt>{tag ? <DefaultTag /> : null}</View>
        {sub ? <Txt size={13.5} c={color.sub}>{sub}</Txt> : null}
        {amount ? <Txt w="semi" size={16} nums>{amount}</Txt> : null}
      </View>
      {value || under || chip ? (
        <View style={{ alignItems: 'flex-end', gap: 3 }}>
          {value ? <Txt w="semi" size={15} nums c={valueColor}>{value}</Txt> : null}
          {under ? <Txt size={13} nums c={color.sub}>{under}</Txt> : null}
          {chip ? <Chip tone={chip[0]}>{chip[1]}</Chip> : null}
        </View>
      ) : null}
      {right !== undefined ? right : onPress && !value && !button ? <Icon name="chevron-right" size={18} /> : null}
    </View>
  );
  const row = onPress ? <Tap onPress={onPress} to={0.985} style={button ? { flex: 1 } : undefined}>{body}</Tap> : body;
  return button ? <View style={{ flexDirection: 'row', alignItems: 'center' }}>{onPress ? row : <View style={{ flex: 1 }}>{row}</View>}{button}</View> : row;
}
/** White card with rows and a fine line between them. */
export function Group({ children, style }: { children: ReactNode; style?: StyleProp<ViewStyle> }) {
  const kids = React.Children.toArray(children).filter(Boolean);
  if (!kids.length) return null;
  return <View style={[card(), { paddingHorizontal: 16, paddingVertical: 2 }, style]}>{kids.map((k, i) => <View key={i} style={i ? { borderTopWidth: 1, borderTopColor: color.line } : null}>{k}</View>)}</View>;
}

/** Label on the left, value on the right. */
export function Facts({ rows, total, bare }: { rows: [string, string][]; total?: [string, string]; bare?: boolean }) {
  const all = total ? [...rows, total] : rows;
  const list = all.map(([a, b], i) => {
    const last = !!total && i === all.length - 1;
    return (
      <View key={a} style={{ flexDirection: 'row', justifyContent: 'space-between', alignItems: 'baseline', gap: 18, paddingVertical: 12, borderTopWidth: i ? 1 : 0, borderTopColor: last ? color.ink : color.line }}>
        <Txt size={14.5} c={last ? color.ink : color.sub} w={last ? 'semi' : 'regular'} style={{ flexShrink: 1 }}>{a}</Txt>
        <Txt size={15} w={last ? 'bold' : 'semi'} nums right style={{ flexShrink: 1 }}>{b}</Txt>
      </View>
    );
  });
  return bare ? <View>{list}</View> : <View style={[card(), { paddingHorizontal: 18, paddingVertical: 4 }]}>{list}</View>;
}
/** Small facts in two columns. */
export const Pairs = ({ rows, bare }: { rows: [string, string][]; bare?: boolean }) => {
  const g = (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', rowGap: 14 }}>
      {rows.map(([a, b]) => <View key={a} style={{ width: '50%', paddingRight: 10, gap: 2 }}><Txt size={13} c={color.sub}>{a}</Txt><Txt size={15} w="semi" nums>{b}</Txt></View>)}
    </View>
  );
  return bare ? g : <Card>{g}</Card>;
};

export const P = ({ children, c = color.sub, center, size = 14.5 }: { children: ReactNode; c?: string; center?: boolean; size?: number }) => <Txt size={size} c={c} center={center} line={1.5}>{children}</Txt>;
export const TextLink = ({ children, onPress }: { children: string; onPress: () => void }) => (
  <Tap onPress={onPress} role="link" label={children} style={{ alignSelf: 'flex-start', minHeight: 44, justifyContent: 'center' }}><Txt size={14.5} w="semi" c={color.link} style={{ textDecorationLine: 'underline' }}>{children}</Txt></Tap>
);

export function Note({ children, kind = 'info', action, onAction }: { children: string; kind?: 'info' | 'warn' | 'bad' | 'bell'; action?: string; onAction?: () => void }) {
  const [bg, fg, line, icon] = { info: [color.noteBg, color.noteInk, color.noteBg, 'info'], warn: [color.warnBg, color.warnInk, color.warnLine, 'alert-triangle'], bad: [color.badBg, color.bad, isLight() ? color.badBg : '#EFC6C1', 'alert-triangle'], bell: [color.warnBg, color.warnInk, color.warnLine, 'bell'] }[kind] as [string, string, string, IconName];
  return (
    <View style={{ flexDirection: 'row', gap: 12, padding: 14, borderRadius: isLight() ? 12 : 16, backgroundColor: bg, borderWidth: 1, borderColor: line }}>
      <Icon name={icon} size={24} one={isLight() ? fg : undefined} />
      <View style={{ flex: 1 }}>
        <Txt size={14} c={fg} line={1.5}>{children}</Txt>
        {action ? <Tap onPress={onAction} role="link" label={action} style={{ alignSelf: 'flex-start', paddingVertical: 6 }}><Txt size={14} w="bold" c={fg} style={{ textDecorationLine: 'underline' }}>{action}</Txt></Tap> : null}
      </View>
    </View>
  );
}

export type Step = [title: string, sub: string, waits?: boolean];
export const Steps = ({ rows }: { rows: Step[] }) => (
  <View>
    {rows.map(([a, b, wait], i) => {
      const last = i === rows.length - 1;
      return (
        <View key={a} style={{ flexDirection: 'row', gap: 13 }}>
          <View style={{ alignItems: 'center' }}>
            <View style={{ width: 14, height: 14, marginTop: 4, borderRadius: 7, borderWidth: 2, borderColor: wait ? '#8FA3C6' : color.deep, backgroundColor: wait ? color.white : color.deep }} />
            {last ? null : <View style={{ flex: 1, width: 2, marginTop: 4, backgroundColor: wait || rows[i + 1]![2] ? color.line : color.deep }} />}
          </View>
          <View style={{ flex: 1, gap: 2, paddingBottom: last ? 0 : 16 }}><Txt w="semi">{a}</Txt><Txt size={13.5} c={color.sub}>{b}</Txt></View>
        </View>
      );
    })}
  </View>
);

/** `more` is the part that this payment adds, in gold. Both are shares from 0 to 1. */
export function Bar({ value, more = 0, tint = color.deep, dark, height = 7 }: { value: number; more?: number; tint?: string; dark?: boolean; height?: number }) {
  const a = Math.min(1, Math.max(0, value));
  const b = Math.min(1 - a, Math.max(0, more));
  const w = useAnimatedStyle(() => ({ width: withTiming(`${a * 100}%`, { duration: 700 }) }), [a]);
  return (
    <View style={{ height, borderRadius: height, backgroundColor: dark ? 'rgba(255,255,255,0.22)' : '#E1E8F6', overflow: 'hidden', flexDirection: 'row' }}>
      <Animated.View style={[{ backgroundColor: tint }, w]} />
      {b > 0 ? <LinearGradient colors={isLight() ? [color.more, color.more] : ['#E6C985', '#C09343']} start={{ x: 0, y: 0 }} end={{ x: 1, y: 0 }} style={{ width: `${b * 100}%` }} /> : null}
    </View>
  );
}

export type Cell = { icon: IconName; label: string; onPress: () => void; app?: string };
/** Icons in rows of four. With `app` a cell gets the logo color of a mini app. */
export const IconGrid = ({ cells, box = true, cols = 4 }: { cells: Cell[]; box?: boolean; cols?: number }) => {
  const g = (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', rowGap: 8 }}>
      {cells.map((x) => (
        <Tap key={x.label} onPress={x.onPress} label={x.label} to={0.92} style={{ width: `${100 / cols}%`, minHeight: 92, alignItems: 'center', gap: 9, paddingTop: 8, paddingHorizontal: 2 }}>
          {x.app ? <AppLogo icon={x.icon} tint={x.app} /> : <LinearGradient colors={isLight() ? [color.tint, color.tint] : ['#FFFFFF', '#FFFFFF', color.tint]} style={{ width: 54, height: 54, borderRadius: round.tile, borderWidth: isLight() ? 0 : 1, borderColor: color.pearlLine, alignItems: 'center', justifyContent: 'center' }}><Icon name={x.icon} size={33} /></LinearGradient>}
          <Txt size={13} w="medium" center line={1.25}>{x.label}</Txt>
        </Tap>
      ))}
    </View>
  );
  return box ? <Card pad={8} style={{ paddingBottom: 12 }}>{g}</Card> : g;
};
export const AppLogo = ({ icon, tint, size = 54, radius = size / 3, off }: { icon: IconName; tint: string; size?: number; radius?: number; off?: boolean }) => (
  <View style={{ width: size, height: size, borderRadius: radius, backgroundColor: tint, borderWidth: isLight() ? 0 : 1, borderColor: 'rgba(235,217,176,0.6)', overflow: 'hidden', alignItems: 'center', justifyContent: 'center', opacity: off ? 0.5 : 1 }}>
    {isLight() ? null : <LinearGradient colors={['rgba(255,255,255,0.34)', 'rgba(255,255,255,0)']} end={{ x: 0.7, y: 0.75 }} style={StyleSheet.absoluteFill} />}
    <Icon name={icon} size={size * 0.6} tone="onDark" inlay={tint} />
  </View>
);

/** The face of an account card. */
export function AccountCard({ look, name, value, eye, number, note, isDefault, width = 272, height = 160 }: { look: LookName; name: string; value: ReactNode | string; eye?: ReactNode; number: string; note: string; isDefault?: boolean; width?: number | `${number}%`; height?: number }) {
  const l = LOOKS[look];
  const light = l.text !== '#FFFFFF';
  return (
    <LinearGradient colors={l.colors} locations={l.at} start={{ x: 0, y: 0 }} end={{ x: 1, y: 1 }} style={{ width, height, borderRadius: round.account, borderWidth: 1, borderColor: isLight() ? (light ? color.line : 'rgba(255,255,255,0.5)') : light ? 'rgba(255,255,255,0.8)' : 'rgba(235,217,176,0.55)', paddingHorizontal: 20, paddingTop: 18, paddingBottom: 16, justifyContent: 'space-between', overflow: 'hidden' }}>
      <Waves line={light ? (look === 'Gold' ? '#7A5A1C' : '#23489E') : color.gold} opacity={light ? 0.45 : 0.42} />
      <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
        <Txt w="medium" size={15} c={l.text} numberOfLines={1} style={{ flexShrink: 1 }}>{name}</Txt>{isDefault ? <DefaultTag /> : null}<View style={{ flex: 1 }} /><Mark size={26} stroke={light ? color.ink : color.gold} />
      </View>
      <View style={{ gap: 7 }}>
        <View style={{ flexDirection: 'row', alignItems: 'center' }}><View style={{ flex: 1 }}>{typeof value === 'string' ? <Txt w="display" size={28} c={l.text}>{value}</Txt> : value}</View>{eye ? <View style={{ marginVertical: -8, marginRight: -11 }}>{eye}</View> : null}</View>
        <View style={{ flexDirection: 'row', justifyContent: 'space-between', gap: 10 }}><Txt size={13} nums c={l.text}>{number}</Txt><Txt size={13} nums c={l.text} numberOfLines={1} style={{ flexShrink: 1 }}>{note}</Txt></View>
      </View>
    </LinearGradient>
  );
}
export const CardThumb = ({ look, size = 56, plus }: { look: LookName; size?: number; plus?: boolean }) => (
  <LinearGradient colors={LOOKS[look].colors} locations={LOOKS[look].at} start={{ x: 0, y: 0 }} end={{ x: 1, y: 1 }} style={{ width: size, height: size * 0.68, borderRadius: 9, borderWidth: 1, borderColor: isLight() ? color.line : color.gold, alignItems: 'center', justifyContent: 'center' }}>
    {plus ? <Icon name="plus" size={18} /> : <Mark size={20} stroke={LOOKS[look].text} />}
  </LinearGradient>
);

/** Night blue box with light on it, for the main figure inside a page. */
export const NightBox = ({ children }: { children: ReactNode }) => <View style={{ borderRadius: round.card, overflow: 'hidden', padding: 18, backgroundColor: color.night }}><NightSky /><Waves hero opacity={0.3} />{children}</View>;

/** The large figure of a header, with up to two small facts below. */
export const Figure = ({ label, value, eye, facts = [] }: { label: string; value: ReactNode | string; eye?: ReactNode; facts?: [string, string][] }) => isLight() ? (
  <View style={{ gap: 16 }}>
    <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10 }}>
      <View style={{ flex: 1, gap: 3 }}><Txt size={14} c={color.onDark}>{label}</Txt>{typeof value === 'string' ? <Txt w="display" size={36} c={color.white} adjustsFontSizeToFit numberOfLines={1}>{value}</Txt> : value}</View>
      {eye ? <View style={{ borderRadius: 22, backgroundColor: 'rgba(255,255,255,0.16)' }}>{eye}</View> : null}
    </View>
    {facts.length ? <View style={{ flexDirection: 'row', gap: 8 }}>{facts.map(([a, b]) => <View key={a} style={{ flexGrow: 1, flexShrink: 1, gap: 2, paddingLeft: 9, borderLeftWidth: 1, borderLeftColor: 'rgba(255,255,255,0.45)' }}><Txt size={13} c={color.onDark}>{a}</Txt><Txt size={facts.length > 2 ? 14 : 15} w="semi" nums c={color.white} adjustsFontSizeToFit numberOfLines={1}>{b}</Txt></View>)}</View> : null}
  </View>
) : (
  <View style={{ gap: 20, paddingTop: 8 }}>
    <View style={{ alignItems: 'center', gap: 4 }}><View style={{ flexDirection: 'row', alignItems: 'center', marginVertical: eye ? -8 : 0 }}>{eye ? <View style={{ width: 44 }} /> : null}<Txt size={14} c={color.onDark} center>{label}</Txt>{eye}</View>{typeof value === 'string' ? <Txt w="display" size={42} c={color.white} center adjustsFontSizeToFit numberOfLines={1}>{value}</Txt> : value}</View>
    {facts.length ? <View style={{ flexDirection: 'row' }}>{facts.map(([a, b], i) => <View key={a} style={{ flex: 1, alignItems: 'center', gap: 3, borderLeftWidth: i ? 1 : 0, borderLeftColor: isLight() ? 'rgba(255,255,255,0.38)' : 'rgba(235,217,176,0.38)' }}><Txt size={13} c={color.onDark} center>{a}</Txt><Txt size={16} w="medium" nums c={color.white} center>{b}</Txt></View>)}</View> : null}
  </View>
);

/** The seal of a finished payment: it turns and grows into place. */
export function Seal({ kind = 'good' }: { kind?: 'good' | 'wait' | 'bad' }) {
  const t = useSharedValue(0);
  React.useEffect(() => { t.value = withSpring(1, { damping: 11, stiffness: 90 }); }, [t]);
  const turn = useAnimatedStyle(() => ({ transform: [{ scale: 0.4 + 0.6 * t.value }, { rotate: `${(1 - t.value) * -140}deg` }], opacity: Math.min(1, t.value * 2) }));
  const pop = useAnimatedStyle(() => ({ transform: [{ scale: Math.max(0, t.value * 1.4 - 0.4) }] }));
  const c = { good: color.good, wait: color.amber, bad: color.red }[kind];
  return (
    <View style={{ width: 96, height: 96, alignItems: 'center', justifyContent: 'center', marginBottom: 6 }}>
      <Animated.View style={[StyleSheet.absoluteFill, turn]}><Rosette size={96} line={c} opacity={0.6} seal /></Animated.View>
      <Animated.View style={[{ width: 46, height: 46, borderRadius: 23, backgroundColor: color.white, alignItems: 'center', justifyContent: 'center' }, pop]}>
        {kind === 'good' ? <Icon name="check" size={28} one={c} /> : <Icon name={kind === 'wait' ? 'rotate-ccw-clock' : 'alert-triangle'} size={32} />}
      </Animated.View>
    </View>
  );
}
export const Big = ({ value, children }: { value: string; children?: ReactNode }) => (
  <View style={{ alignItems: 'center', gap: 7, paddingVertical: 8 }}><Txt w="display" size={value.length < 13 ? 38 : 28} center>{value}</Txt>{children}</View>
);

const btn = (): ViewStyle => ({ minHeight: isLight() ? 50 : 54, borderRadius: round.button, flexDirection: 'row', alignItems: 'center', justifyContent: 'center', gap: 10, paddingHorizontal: 18, paddingVertical: 12 });
const card = (): ViewStyle => ({ backgroundColor: color.white, borderRadius: round.card, ...shadow });
