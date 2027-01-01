import React, { createContext, useContext, useEffect, useRef, useState } from 'react';
import { Text, type TextProps, type TextStyle } from 'react-native';
import { money } from '@binas/format';
import { t } from '@binas/languages';
import { color, displayScale, font } from './theme';

/** 1 is the normal size. "Larger text" in Settings makes it bigger. */
export const TextScale = createContext(1);

/** A hidden amount. Always the same length, so that it tells nothing about the amount. */
export const DOTS = '••••••';

type Weight = 'regular' | 'medium' | 'semi' | 'bold' | 'display';
type Props = TextProps & { size?: number; w?: Weight; c?: string; center?: boolean; right?: boolean; line?: number; nums?: boolean };

export function Txt({ size = 15.5, w = 'regular', c = color.ink, center, right, line, nums, style, ...rest }: Props) {
  const k = useContext(TextScale) * (w === 'display' ? displayScale() : 1);
  const s: TextStyle = {
    fontFamily: font[w], fontSize: size * k, lineHeight: size * k * (line ?? (w === 'display' ? 1.22 : 1.4)), color: c, includeFontPadding: false,
    textAlign: center ? 'center' : right ? 'right' : undefined,
    fontVariant: nums || w === 'display' ? ['lining-nums', 'tabular-nums'] : undefined,
  };
  return <Text accessibilityLabel={rest.children === DOTS ? t('Hidden') : undefined} {...rest} maxFontSizeMultiplier={1.3} style={[s, style]} />;
}

/** An amount that runs to its new value when it changes. */
export function MoneyTxt({ value, prefix = '', hidden, ...rest }: Props & { value: number; prefix?: string; hidden?: boolean }) {
  const [shown, setShown] = useState(value);
  const from = useRef(value);
  useEffect(() => {
    const a = from.current;
    if (a === value) return;
    const t0 = Date.now();
    let id = requestAnimationFrame(function step() {
      const p = Math.min(1, (Date.now() - t0) / 900);
      const now = Math.round(a + (value - a) * (1 - Math.pow(1 - p, 3)));
      from.current = now;
      setShown(now);
      if (p < 1) id = requestAnimationFrame(step);
    });
    return () => cancelAnimationFrame(id);
  }, [value]);
  return <Txt nums {...rest}>{hidden ? DOTS : prefix + money(shown)}</Txt>;
}
