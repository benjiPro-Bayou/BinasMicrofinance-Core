import React, { useState, type ReactNode } from 'react';
import { ScrollView, TextInput, View, type KeyboardTypeOptions } from 'react-native';
import Animated, { FadeIn, useAnimatedStyle, withTiming, interpolateColor, useDerivedValue } from 'react-native-reanimated';
import { Icon } from './art/Art';
import { Card, Group, Row, Tap, tick } from './parts';
import { Sheet } from './sheet';
import { Txt } from './text';
import { t } from '@binas/languages';
import { color, font, isLight, round } from './theme';

const box = () => ({ minHeight: isLight() ? 48 : 54, borderRadius: round.field, borderWidth: 1, borderColor: color.field, backgroundColor: color.white, paddingHorizontal: 16 });

const Label = ({ children, need }: { children: string; need?: boolean }) => <Txt size={13.5} w="semi">{children}{need ? <Txt size={13.5} w="semi" c={color.red}> *</Txt> : null}</Txt>;

type FieldProps = { label: string; value: string; onChange?: (t: string) => void; need?: boolean; hint?: string; error?: string; secret?: boolean; lines?: number; keys?: KeyboardTypeOptions; placeholder?: string; max?: number; caps?: 'none' | 'words' };
export function Field({ label, value, onChange, need, hint, error, secret, lines, keys, placeholder, max, caps }: FieldProps) {
  const [focus, setFocus] = useState(false);
  const [open, setOpen] = useState(false);
  return (
    <View style={{ gap: 7 }}>
      <Label need={need}>{label}</Label>
      <View style={[box(), { flexDirection: 'row', alignItems: 'center', borderColor: error ? color.red : focus ? color.deep : color.field, borderWidth: focus || error ? 2 : 1, paddingHorizontal: focus || error ? 15 : 16 }]}>
        <TextInput
          value={value} onChangeText={onChange} editable={!!onChange} accessibilityLabel={label} secureTextEntry={secret && !open} multiline={!!lines} keyboardType={keys} placeholder={placeholder} placeholderTextColor="#7D88A3" maxLength={max} autoCapitalize={caps ?? 'none'} autoCorrect={false}
          onFocus={() => setFocus(true)} onBlur={() => setFocus(false)} selectionColor={color.deep}
          style={{ flex: 1, fontFamily: font.regular, fontSize: 16, color: color.ink, paddingVertical: 12, minHeight: lines ? lines * 24 + 24 : isLight() ? 44 : 50, textAlignVertical: lines ? 'top' : 'center', outlineStyle: 'none' } as object}
        />
        {secret ? <Tap onPress={() => setOpen(!open)} label={open ? t('Hide') : t('Show')} style={{ padding: 6 }}><Icon name={open ? 'eye-off' : 'eye'} size={26} /></Tap> : null}
      </View>
      {error ? <Txt size={13} w="medium" c={color.red} accessibilityLiveRegion="polite">{error}</Txt> : hint ? <Txt size={13} c={color.sub}>{hint}</Txt> : null}
    </View>
  );
}

export type Option<T extends string = string> = { id: T; label: string; sub?: string };
export function Select<T extends string>({ label, value, options, onChange, need }: { label: string; value: T; options: Option<T>[]; onChange: (v: T) => void; need?: boolean }) {
  const [open, setOpen] = useState(false);
  const now = options.find((o) => o.id === value);
  return (
    <View style={{ gap: 7 }}>
      <Label need={need}>{label}</Label>
      <Tap onPress={() => setOpen(true)} label={`${label}: ${now?.label ?? t('Choose')}`} to={0.985} style={[box(), { flexDirection: 'row', alignItems: 'center', gap: 10 }]}>
        <Txt size={16} style={{ flex: 1 }} numberOfLines={1}>{now?.label ?? t('Choose')}</Txt><Icon name="chevron-down" size={20} />
      </Tap>
      <Sheet open={open} onClose={() => setOpen(false)} title={label}>
        <Group>{options.map((o) => <Row key={o.id} title={o.label} sub={o.sub} right={<Radio on={o.id === value} />} onPress={() => { tick(); onChange(o.id); setOpen(false); }} />)}</Group>
      </Sheet>
    </View>
  );
}
export const Radio = ({ on }: { on: boolean }) => <View style={{ width: 22, height: 22, borderRadius: 11, borderWidth: on ? 6.5 : 1.5, borderColor: on ? color.deep : color.field, backgroundColor: color.white }} />;

export function Check({ label, value, onChange }: { label: string; value: boolean; onChange: (v: boolean) => void }) {
  return (
    <Tap onPress={() => { tick(); onChange(!value); }} role="checkbox" state={{ checked: value }} label={label} to={0.985} style={{ flexDirection: 'row', alignItems: 'center', gap: 12, minHeight: 48 }}>
      <View style={{ width: 23, height: 23, borderRadius: 6, borderWidth: value ? 0 : 1.5, borderColor: color.field, backgroundColor: value ? color.deep : color.white, alignItems: 'center', justifyContent: 'center' }}>{value ? <Icon name="check" size={15} one="#FFFFFF" /> : null}</View>
      <Txt size={15} style={{ flex: 1 }}>{label}</Txt>
    </Tap>
  );
}
const OFF = '#C3CCE0';
export function Switch({ value, onChange, label }: { value: boolean; onChange: (v: boolean) => void; label: string }) {
  const p = useDerivedValue(() => withTiming(value ? 1 : 0, { duration: 170 }), [value]);
  const on = color.deep;
  const track = useAnimatedStyle(() => ({ backgroundColor: interpolateColor(p.value, [0, 1], [OFF, on]) }), [on]);
  const knob = useAnimatedStyle(() => ({ transform: [{ translateX: p.value * 20 }] }));
  return (
    <Tap onPress={() => { tick(); onChange(!value); }} role="switch" state={{ checked: value }} label={label} to={0.95}>
      <Animated.View style={[{ width: 52, height: 32, borderRadius: 16, padding: 3 }, track]}><Animated.View style={[{ width: 26, height: 26, borderRadius: 13, backgroundColor: color.white, boxShadow: '0 1px 3px rgba(10,23,64,0.35)' }, knob]} /></Animated.View>
    </Tap>
  );
}

/** Pills. The page shows the part that belongs to the chosen one. */
export function Tabs<T extends string>({ items, value, onChange }: { items: [T, string][]; value: T; onChange: (v: T) => void }) {
  return (
    <ScrollView horizontal showsHorizontalScrollIndicator={false} style={{ marginHorizontal: -18, flexGrow: 0 }} contentContainerStyle={{ paddingHorizontal: 18, gap: 8 }} accessibilityRole="tablist">
      {items.map(([id, label]) => {
        const on = id === value;
        return (
          <Tap key={id} onPress={() => { tick(); onChange(id); }} role="tab" state={{ selected: on }} label={label} style={{ minHeight: 44, justifyContent: 'center', borderRadius: 99, borderWidth: 1, borderColor: on ? color.night : color.pill, backgroundColor: on ? color.night : color.white, paddingHorizontal: 18 }}>
            <Txt size={14.5} w="semi" c={on ? color.white : color.ink}>{label}</Txt>
          </Tap>
        );
      })}
    </ScrollView>
  );
}
/** Fades the content in when `id` changes. */
export const Panel = ({ id, children }: { id: string; children: ReactNode }) => <Animated.View key={id} entering={FadeIn.duration(220)} style={{ gap: 18 }}>{children}</Animated.View>;

export const StepPills = ({ names, at }: { names: string[]; at: number }) => (
  <View style={{ flexDirection: 'row', gap: 8 }} accessible accessibilityLabel={t('Step {at} of {all}, {name}', { at: at + 1, all: names.length, name: names[at]! })}>
    {names.map((n, i) => (
      <View key={n} style={{ flexDirection: 'row', alignItems: 'center', gap: 8, borderRadius: 99, borderWidth: 1, borderColor: i === at ? color.deep : color.pill, backgroundColor: color.white, padding: 5, paddingRight: i === at ? 14 : 5 }}>
        <View style={{ width: 28, height: 28, borderRadius: 14, backgroundColor: i <= at ? color.deep : color.tint, alignItems: 'center', justifyContent: 'center' }}>{i < at ? <Icon name="check" size={15} one="#FFFFFF" /> : <Txt size={13} w="semi" c={i === at ? color.white : color.deep}>{String(i + 1)}</Txt>}</View>
        {i === at ? <Txt size={14} w="semi">{n}</Txt> : null}
      </View>
    ))}
  </View>
);

export const Search = ({ value, onChange, placeholder }: { value: string; onChange: (t: string) => void; placeholder: string }) => (
  <View style={[box(), { borderRadius: isLight() ? round.field : 99, borderColor: isLight() ? color.field : '#A9B5CF', flexDirection: 'row', alignItems: 'center', gap: 10 }]}>
    <Icon name="search" size={24} />
    <TextInput value={value} onChangeText={onChange} placeholder={placeholder} accessibilityLabel={placeholder} placeholderTextColor="#7D88A3" autoCorrect={false} style={{ flex: 1, fontFamily: font.regular, fontSize: 16, color: color.ink, minHeight: isLight() ? 44 : 50, padding: 0, outlineStyle: 'none' } as object} />
    {value ? <Tap onPress={() => onChange('')} label={t('Clear')} style={{ padding: 8 }}><Icon name="delete" size={22} /></Tap> : null}
  </View>
);

/** A place for a picture. The app says how it is taken. */
export function PhotoBox({ label, done, onPress }: { label: string; done: boolean; onPress: () => void }) {
  return (
    <View style={{ gap: 7 }}>
      <Label>{label}</Label>
      <Tap onPress={() => { tick(); onPress(); }} label={done ? t('{what}: taken, tap to take it again', { what: label }) : t('{what}: take a picture', { what: label })} to={0.985} style={[box(), { borderStyle: done ? 'solid' : 'dashed', borderColor: done ? color.good : color.field, flexDirection: 'row', alignItems: 'center', gap: 10 }]}>
        <Icon name={done ? 'check' : 'upload'} size={done ? 20 : 26} one={done ? color.good : undefined} /><Txt size={15} c={done ? color.good : color.sub} w={done ? 'semi' : 'regular'}>{done ? t('Picture taken') : t('Take a picture')}</Txt>
      </Tap>
    </View>
  );
}
export const FormCard = ({ children }: { children: ReactNode }) => <Card style={{ gap: 16 }}>{children}</Card>;
