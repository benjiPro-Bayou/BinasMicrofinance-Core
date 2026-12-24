import React from 'react';
import { View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { color, isLight } from '@binas/ui-mobile';

/** Phones with three buttons at the bottom: a strip under them, so that they do not lie on top of the page. */
export function ButtonStrip() {
  const { bottom } = useSafeAreaInsets();
  return bottom >= 40 ? <View style={{ position: 'absolute', left: 0, right: 0, bottom: 0, height: bottom, backgroundColor: isLight() ? color.white : color.night, pointerEvents: 'none' }} /> : null;
}
