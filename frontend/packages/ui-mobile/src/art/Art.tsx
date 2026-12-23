import React, { memo, useMemo } from 'react';
import { StyleSheet, View } from 'react-native';
import Svg, { Circle, ClipPath, Defs, Ellipse, G, LinearGradient, Path, RadialGradient, Rect, Stop } from 'react-native-svg';
import { color } from '../theme';
import { ICONS, type IconName, type SvgNode } from './icons.data';
import { PRODUCTS } from './products.data';

export type { IconName };
export type IconTone = 'blue' | 'onDark' | 'gold' | 'red' | 'green';

const TONES: Record<IconTone, Record<string, string[]>> = {
  blue: { B: ['#7FA6FF', '#2A5BD0', '#0E2C80'], D: ['#2F55B4', '#0A1E5C'], G: ['#FFE9AE', '#DDAE4C', '#9C6A16'], I: ['#FFFFFF', '#DCE7FF'], K: ['#0A1740'] },
  onDark: { B: ['#FFFFFF', '#E3EBFF', '#AEC1F1'], D: ['#B4C6F3', '#6F8BD6'], G: ['#FFF4D2', '#EBCB82', '#C8953A'], I: ['#2456C8', '#0E2768'], K: ['#0A1740'] },
  gold: { B: ['#FFF6DB', '#EFD08A', '#C8953A'], D: ['#D9AE5C', '#96691F'], G: ['#FFFFFF', '#D5E0FF'], I: ['#1C3F9E', '#0E2768'], K: ['#0A1740'] },
  red: { B: ['#FF9B8C', '#CF332A', '#8A110D'], D: ['#B4241D', '#6E0B08'], G: ['#FFE9AE', '#DDAE4C', '#9C6A16'], I: ['#FFFFFF', '#FFE1DD'], K: ['#4A0705'] },
  green: { B: ['#4CCB9C', '#0F7F5C', '#064A36'], D: ['#0F6D50', '#063D2D'], G: ['#FFE9AE', '#DDAE4C', '#9C6A16'], I: ['#FFFFFF', '#D9F5EA'], K: ['#052E22'] },
};

const TAGS: Record<string, React.ComponentType<any>> = { path: Path, circle: Circle, rect: Rect, ellipse: Ellipse, g: G, defs: Defs, linearGradient: LinearGradient, stop: Stop, clipPath: ClipPath };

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

type IconProps = { name: IconName; size?: number; tone?: IconTone; one?: string; inlay?: string };

/** The own icon set: sapphire enamel, gold and pearl. `one` draws it in a single color. */
export const Icon = memo(function Icon({ name, size = 28, tone = 'blue', one, inlay }: IconProps) {
  const body = useMemo(() => {
    const t = TONES[tone];
    return draw(ICONS[name], (v) => {
      if (v[0] !== '~') return v;
      const k = v[1]!;
      if (one && (k === 'B' || k === 'D')) return one;
      if (k === 'I' && inlay) return inlay;
      return t[k]!.length === 1 ? t[k]![0]! : `url(#${tone}${k})`;
    });
  }, [name, tone, one, inlay]);
  return (
    <Svg width={size} height={size} viewBox="0 0 48 48" strokeLinecap="round" strokeLinejoin="round">
      <Defs>
        {Object.entries(TONES[tone]).filter(([, c]) => c.length > 1).map(([k, c]) => (
          <LinearGradient key={k} id={tone + k} gradientUnits="userSpaceOnUse" x1="12" y1="3" x2="34" y2="46">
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

function wavePaths(w: number, h: number, a0: number, a1: number, T: number, n = 13, st = 8) {
  const cy = h * 0.44;
  const out: string[] = [];
  for (let q = 0; q < n; q++) {
    const ph = (q * Math.PI) / n;
    let d = '';
    for (let x = 0; x <= w; x += st) {
      const A = a0 + (a1 - a0) * (0.5 - 0.5 * Math.cos(Math.PI * Math.min(1, (x / w) * 1.05)));
      const y = cy + A * Math.sin((2 * Math.PI * x) / T + ph) * Math.cos(ph * 0.9);
      d += `${x ? 'L' : 'M'}${x} ${y.toFixed(1)}`;
    }
    out.push(d);
  }
  return out.join('');
}

/** Woven fine lines, like on a banknote. Fills its parent. */
export const Waves = memo(function Waves({ line = color.gold, opacity = 0.34, hero = false }: { line?: string; opacity?: number; hero?: boolean }) {
  const [w, h] = hero ? [390, 250] : [272, 160];
  const d = useMemo(() => (hero ? wavePaths(w, h, 1, 80, 300) : wavePaths(w, h, 6, 58, 210)), [hero, w, h]);
  return (
    <View style={[StyleSheet.absoluteFill, { pointerEvents: 'none', opacity }]}>
      <Svg width="100%" height="100%" viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="xMaxYMid slice">
        <Defs>
          <LinearGradient id={`w${line}${hero}`} gradientUnits="userSpaceOnUse" x1="0" y1="0" x2={w} y2="0">
            <Stop offset="0.12" stopColor={line} stopOpacity={0} /><Stop offset="0.72" stopColor={line} stopOpacity={1} />
          </LinearGradient>
        </Defs>
        <Path d={d} fill="none" stroke={`url(#w${line}${hero})`} strokeWidth={0.7} />
      </Svg>
    </View>
  );
});

function rosettePath(m: number, n: number) {
  let o = '';
  for (let q = 0; q < n; q++) {
    const f = (q * 2 * Math.PI) / m / n;
    for (let i = 0; i <= 144; i++) {
      const t = (i * 2 * Math.PI) / 144;
      const r = 100 * (0.74 + 0.25 * Math.cos(m * t + f * m));
      o += `${i ? 'L' : 'M'}${(100 + r * Math.cos(t)).toFixed(1)} ${(100 + r * Math.sin(t)).toFixed(1)}`;
    }
    o += 'Z';
  }
  return o;
}
export const Rosette = memo(function Rosette({ size, line = color.gold, opacity = 0.4, points = 9, turns = 7 }: { size: number; line?: string; opacity?: number; points?: number; turns?: number }) {
  const d = useMemo(() => rosettePath(points, turns), [points, turns]);
  return <Svg width={size} height={size} viewBox="0 0 200 200" opacity={opacity}><Path d={d} fill="none" stroke={line} strokeWidth={0.5} /></Svg>;
});

/** The blue of the header, with light from the top right. Fills its parent. */
export const NightSky = memo(function NightSky() {
  return (
    <View style={[StyleSheet.absoluteFill, { pointerEvents: 'none' }]}>
      <Svg width="100%" height="100%" preserveAspectRatio="none">
        <Defs>
          <RadialGradient id="sky" cx="0.88" cy="-0.1" r="1.25" fx="0.88" fy="-0.1">
            <Stop offset="0" stopColor="#2459CC" /><Stop offset="0.34" stopColor="#163F9F" /><Stop offset="0.66" stopColor="#0E2768" /><Stop offset="1" stopColor={color.night} />
          </RadialGradient>
        </Defs>
        <Rect width="100%" height="100%" fill="url(#sky)" />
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
