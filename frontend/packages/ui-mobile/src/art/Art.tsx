import React, { memo, useId, useMemo } from 'react';
import { Image, StyleSheet, View, type ImageSourcePropType } from 'react-native';
import Svg, { Circle, ClipPath, Defs, Ellipse, G, Line, LinearGradient, Path, Polyline, RadialGradient, Rect, Stop } from 'react-native-svg';
import { color, isLight } from '../theme';
import { ICONS, type IconName, type SvgNode } from './icons.data';
import { LINE_ICONS } from './line-icons.data';
import { PRODUCTS } from './products.data';

// Made by scripts/draw-lines.cjs
const WAVES_HERO = require('../../assets/waves-hero.png') as ImageSourcePropType;
const WAVES_CARD = require('../../assets/waves-card.png') as ImageSourcePropType;
const ROSETTE = require('../../assets/rosette.png') as ImageSourcePropType;
const SEAL = require('../../assets/seal.png') as ImageSourcePropType;

export type { IconName };
export type IconTone = 'blue' | 'onDark' | 'gold' | 'red' | 'green';

const TONES: Record<IconTone, Record<string, string[]>> = {
  blue: { B: ['#7FA6FF', '#2A5BD0', '#0E2C80'], D: ['#2F55B4', '#0A1E5C'], G: ['#FFE9AE', '#DDAE4C', '#9C6A16'], I: ['#FFFFFF', '#DCE7FF'], K: ['#0A1740'] },
  onDark: { B: ['#FFFFFF', '#E3EBFF', '#AEC1F1'], D: ['#B4C6F3', '#6F8BD6'], G: ['#FFF4D2', '#EBCB82', '#C8953A'], I: ['#2456C8', '#0E2768'], K: ['#0A1740'] },
  gold: { B: ['#FFF6DB', '#EFD08A', '#C8953A'], D: ['#D9AE5C', '#96691F'], G: ['#FFFFFF', '#D5E0FF'], I: ['#1C3F9E', '#0E2768'], K: ['#0A1740'] },
  red: { B: ['#FF9B8C', '#CF332A', '#8A110D'], D: ['#B4241D', '#6E0B08'], G: ['#FFE9AE', '#DDAE4C', '#9C6A16'], I: ['#FFFFFF', '#FFE1DD'], K: ['#4A0705'] },
  green: { B: ['#4CCB9C', '#0F7F5C', '#064A36'], D: ['#0F6D50', '#063D2D'], G: ['#FFE9AE', '#DDAE4C', '#9C6A16'], I: ['#FFFFFF', '#D9F5EA'], K: ['#052E22'] },
};

const TAGS: Record<string, React.ComponentType<any>> = { path: Path, line: Line, polyline: Polyline, circle: Circle, rect: Rect, ellipse: Ellipse, g: G, defs: Defs, linearGradient: LinearGradient, stop: Stop, clipPath: ClipPath };

function draw(nodes: SvgNode[], paint: (v: string) => string): React.ReactNode {
  return nodes.map(([tag, attrs, kids], i) => {
    const Tag = TAGS[tag];
    if (!Tag) return null;
    const p: Record<string, string> = { ...attrs };
    if (p.fill) p.fill = paint(p.fill);
    if (p.stroke) p.stroke = paint(p.stroke);
    return <Tag key={i} {...p}>{kids ? draw(kids, paint) : undefined}</Tag>;
  });
}

/** In a browser a color that is shared by name is lost when the first drawing with it is on a hidden page, so each drawing has its own. */
const useOwnId = () => useId().replace(/[^\w]/g, '');

type IconProps = { name: IconName; size?: number; tone?: IconTone; one?: string; inlay?: string };

const LINE_TONES: Record<IconTone, () => string> = { blue: () => color.deep, onDark: () => color.white, gold: () => color.white, red: () => color.red, green: () => color.good };
/** The icon of the Light look: plain lines in one color. */
function LineIcon({ name, size = 28, tone = 'blue', one }: IconProps) {
  // The small arrows fill their box, the others leave some air around them.
  const air = size < 24 ? 0 : 3;
  return <Svg width={size} height={size} viewBox={`${-air} ${-air} ${24 + 2 * air} ${24 + 2 * air}`} fill="none" stroke={one ?? LINE_TONES[tone]()} strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round">{draw(LINE_ICONS[name], (v) => v)}</Svg>;
}

/** The own icon set: sapphire enamel, gold and pearl. `one` draws it in a single color. */
export const Icon = memo(function Icon(p: IconProps) { return isLight() ? <LineIcon {...p} /> : <FancyIcon {...p} />; });
const FancyIcon = memo(function FancyIcon({ name, size = 28, tone = 'blue', one, inlay }: IconProps) {
  const own = useOwnId();
  const body = useMemo(() => {
    const t = TONES[tone];
    return draw(ICONS[name], (v) => {
      if (v[0] !== '~') return v;
      const k = v[1]!;
      if (one && (k === 'B' || k === 'D')) return one;
      if (k === 'I' && inlay) return inlay;
      return t[k]!.length === 1 ? t[k]![0]! : `url(#${own}${k})`;
    });
  }, [name, tone, one, inlay, own]);
  return (
    <Svg width={size} height={size} viewBox="0 0 48 48" strokeLinecap="round" strokeLinejoin="round">
      <Defs>
        {Object.entries(TONES[tone]).filter(([, c]) => c.length > 1).map(([k, c]) => (
          <LinearGradient key={k} id={own + k} gradientUnits="userSpaceOnUse" x1="12" y1="3" x2="34" y2="46">
            {c.map((x, i) => <Stop key={i} offset={String(i / (c.length - 1))} stopColor={x} />)}
          </LinearGradient>
        ))}
      </Defs>
      {body}
    </Svg>
  );
});

export const Product = memo(function Product({ id, size = 104 }: { id: string; size?: number }) {
  return <Svg width={size} height={size} viewBox="0 0 120 120" fill="none">{draw(PRODUCTS[id] ?? [], (v) => v)}</Svg>;
});

/** The mark of Binas Core: three waves. */
export const Mark = memo(function Mark({ size = 26, stroke = color.gold }: { size?: number; stroke?: string }) {
  return (
    <Svg width={size} height={size} viewBox="0 0 30 30" fill="none" stroke={stroke} strokeWidth={1.7} strokeLinecap="round">
      <Path d="M4 9c3.7-3.6 7.3-3.6 11 0s7.3 3.6 11 0M4 15.5c3.7-3.6 7.3-3.6 11 0s7.3 3.6 11 0M4 22c3.7-3.6 7.3-3.6 11 0s7.3 3.6 11 0" />
    </Svg>
  );
});

/** Woven fine lines, like on a banknote. Fills its parent. */
export const Waves = memo(function Waves({ line = color.gold, opacity = 0.34, hero = false }: { line?: string; opacity?: number; hero?: boolean }) {
  if (isLight()) return null;
  return (
    <View style={[StyleSheet.absoluteFill, { opacity, pointerEvents: 'none' }]}>
      <Image source={hero ? WAVES_HERO : WAVES_CARD} fadeDuration={0} resizeMode="stretch" tintColor={line} accessible={false} style={{ width: '100%', height: '100%' }} />
    </View>
  );
});
export const Rosette = memo(function Rosette({ size, line = color.gold, opacity = 0.4, seal = false }: { size: number; line?: string; opacity?: number; seal?: boolean }) {
  if (isLight()) return seal ? <View style={{ width: size, height: size, borderRadius: size / 2, backgroundColor: line, opacity: 0.14 }} /> : null;
  return <Image source={seal ? SEAL : ROSETTE} fadeDuration={0} tintColor={line} accessible={false} style={{ width: size, height: size, opacity }} />;
});

/** The blue of the header, with light from the top right. Fills its parent. */
export const NightSky = memo(function NightSky() {
  const own = useOwnId();
  if (isLight()) return <View style={[StyleSheet.absoluteFill, { backgroundColor: color.night, pointerEvents: 'none' }]} />;
  return (
    <View style={[StyleSheet.absoluteFill, { pointerEvents: 'none' }]}>
      <Svg width="100%" height="100%" preserveAspectRatio="none">
        <Defs>
          <RadialGradient id={`${own}sky`} cx="0.88" cy="-0.1" r="1.25" fx="0.88" fy="-0.1">
            <Stop offset="0" stopColor="#2459CC" /><Stop offset="0.34" stopColor="#163F9F" /><Stop offset="0.66" stopColor="#0E2768" /><Stop offset="1" stopColor={color.night} />
          </RadialGradient>
        </Defs>
        <Rect width="100%" height="100%" fill={`url(#${own}sky)`} />
      </Svg>
    </View>
  );
});

/** A picture that looks like a QR code. It is a sample and holds no data. */
export const SampleQr = memo(function SampleQr({ size = 210 }: { size?: number }) {
  const d = useMemo(() => {
    let seed = 7;
    const rnd = () => ((seed = (seed * 48271) % 2147483647) / 2147483647);
    let o = '';
    for (let y = 0; y < 25; y++) for (let x = 0; x < 25; x++) {
      const eye = (x < 8 && y < 8) || (x > 16 && y < 8) || (x < 8 && y > 16);
      if (rnd() < 0.48 && !eye) o += `M${x} ${y}h1v1h-1z`;
    }
    return o;
  }, []);
  return (
    <Svg width={size} height={size} viewBox="-2 -2 29 29">
      <Path d={d} fill={color.ink} />
      {[[0, 0], [18, 0], [0, 18]].map(([x, y]) => (
        <G key={`${x}${y}`}><Rect x={x} y={y} width={7} height={7} fill={color.ink} /><Rect x={x! + 1} y={y! + 1} width={5} height={5} fill="#fff" /><Rect x={x! + 2} y={y! + 2} width={3} height={3} fill={color.ink} /></G>
      ))}
    </Svg>
  );
});

/** Sketch of a town, not a real map. */
export const SampleMap = memo(function SampleMap() {
  return (
    <Svg width="100%" height="100%" viewBox="0 0 360 260" preserveAspectRatio="xMidYMid slice">
      <Rect width="360" height="260" fill="#D5E2F7" />
      <G stroke="#FFFFFF" fill="none">
        <Path d="M0 60H360" strokeWidth={12} /><Path d="M0 150C120 130 220 190 360 160" strokeWidth={14} /><Path d="M90 0V260" strokeWidth={10} /><Path d="M240 0C230 90 270 160 250 260" strokeWidth={12} /><Path d="M0 220H360" strokeWidth={8} />
      </G>
    </Svg>
  );
});
