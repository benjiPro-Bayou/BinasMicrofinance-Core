import React, { useRef, useState } from 'react';
import { PanResponder, View } from 'react-native';
import Svg, { Path } from 'react-native-svg';
import { t } from '@binas/languages';
import { Button, Txt, color } from '@binas/ui-mobile';
import { signaturePng, type Point } from './png';

/** The client signs with a finger. `onDone` gets a picture in base64, or nothing when it was wiped. */
export function SignBox({ label, onDone }: { label: string; onDone: (png: string) => void }) {
  const [strokes, setStrokes] = useState<Point[][]>([]);
  const now = useRef<Point[][]>([]);
  const size = useRef({ w: 1, h: 1 });
  const [box, setBox] = useState({ w: 1, h: 1 });
  const put = (next: Point[][]) => { now.current = next; setStrokes(next); };
  const at = (e: { nativeEvent: { locationX: number; locationY: number } }): Point => [Math.min(1, Math.max(0, e.nativeEvent.locationX / size.current.w)), Math.min(1, Math.max(0, e.nativeEvent.locationY / size.current.h))];
  const [pan] = useState(() => PanResponder.create({
    onStartShouldSetPanResponder: () => true, onMoveShouldSetPanResponder: () => true, onPanResponderTerminationRequest: () => false,
    onPanResponderGrant: (e) => put([...now.current, [at(e)]]),
    onPanResponderMove: (e) => { const last = now.current.at(-1); if (last) put([...now.current.slice(0, -1), [...last, at(e)]]); },
    onPanResponderRelease: () => onDoneRef.current(signaturePng(now.current)),
  }));
  const onDoneRef = useRef(onDone);
  onDoneRef.current = onDone;
  return (
    <View style={{ gap: 8 }}>
      <Txt size={13.5} w="semi">{label}</Txt>
      <View {...pan.panHandlers} accessible accessibilityRole="image" accessibilityLabel={label} testID="signature" onLayout={(e) => { const { width: w, height: h } = e.nativeEvent.layout; size.current = { w, h }; setBox({ w, h }); }} style={{ height: 150, borderRadius: 14, borderWidth: 1, borderColor: color.field, backgroundColor: color.white, overflow: 'hidden', touchAction: 'none', cursor: 'auto' } as object}>
        <View style={{ pointerEvents: 'none' }}><Svg width={box.w} height={box.h}>{strokes.map((s, i) => <Path key={i} d={s.map(([x, y], k) => `${k ? 'L' : 'M'}${(x * box.w).toFixed(1)} ${(y * box.h).toFixed(1)}`).join(' ') + (s.length === 1 ? ' l0.1 0' : '')} stroke={color.ink} strokeWidth={2.6} strokeLinecap="round" strokeLinejoin="round" fill="none" />)}</Svg></View>
      </View>
      {strokes.length ? <Button kind="plain" label={t('Wipe the signature')} onPress={() => { put([]); onDone(''); }} /> : null}
    </View>
  );
}
