import React, { useEffect } from 'react';
import { View } from 'react-native';
import Animated, { SlideInUp, SlideOutUp } from 'react-native-reanimated';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { Icon, Tap, Txt, color } from '@binas/ui-mobile';
import { hideBanner, useBanner } from '../data/store';

/** The message that slides in from the top, as a push message does. */
export function BannerHost() {
  const banner = useBanner();
  const inset = useSafeAreaInsets();
  const id = banner?.id;
  useEffect(() => { if (!id) return; const t = setTimeout(hideBanner, 3800); return () => clearTimeout(t); }, [id]);
  if (!banner) return null;
  return (
    <Animated.View key={banner.id} entering={SlideInUp.springify().damping(18)} exiting={SlideOutUp.duration(220)} style={{ position: 'absolute', left: 12, right: 12, top: inset.top + 8 }} accessibilityLiveRegion="polite">
      <Tap onPress={hideBanner} label={`${banner.title}. ${banner.text}`} style={{ flexDirection: 'row', gap: 12, alignItems: 'center', backgroundColor: color.night, borderRadius: 20, borderWidth: 1, borderColor: 'rgba(235,217,176,0.55)', padding: 14, boxShadow: '0 14px 34px -8px rgba(10,23,64,0.55)' }}>
        <Icon name={banner.icon} size={32} tone="onDark" />
        <View style={{ flex: 1 }}><Txt size={14.5} w="semi" c={color.white}>{banner.title}</Txt><Txt size={13.5} c={color.onDark}>{banner.text}</Txt></View>
      </Tap>
    </Animated.View>
  );
}
