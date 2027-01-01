import React, { useEffect, useState, type ReactNode } from 'react';
import { Modal, Pressable, StyleSheet, View, useWindowDimensions, KeyboardAvoidingView } from 'react-native';
import { Gesture, GestureDetector, GestureHandlerRootView, ScrollView } from 'react-native-gesture-handler';
import Animated, { useAnimatedStyle, useSharedValue, withTiming, Easing } from 'react-native-reanimated';
import { scheduleOnRN } from 'react-native-worklets';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { color, isLight } from './theme';
import { t } from '@binas/languages';
import { Txt } from './text';

/** A sheet that slides up. It closes with a drag down, a tap beside it, or the back button of the phone. */
export function Sheet({ open, onClose, title, sub, children, dark }: { open: boolean; onClose: () => void; title?: string; sub?: string; children: ReactNode; dark?: boolean }) {
  const [live, setLive] = useState(open);
  const { height } = useWindowDimensions();
  const { bottom, top } = useSafeAreaInsets();
  const y = useSharedValue(height);
  useEffect(() => {
    if (open) {
      setLive(true);
      y.value = withTiming(0, { duration: 320, easing: Easing.out(Easing.cubic) });
    } else {
      y.value = withTiming(height, { duration: 240, easing: Easing.in(Easing.cubic) }, (done) => { if (done) scheduleOnRN(setLive, false); });
    }
  }, [open, height, y]);
  const drag = Gesture.Pan()
    .onUpdate((e) => { y.value = Math.max(0, e.translationY); })
    .onEnd((e) => { if (e.translationY > 110 || e.velocityY > 900) scheduleOnRN(onClose); else y.value = withTiming(0, { duration: 180 }); });
  const move = useAnimatedStyle(() => ({ transform: [{ translateY: y.value }] }));
  const shade = useAnimatedStyle(() => ({ opacity: 1 - Math.min(1, y.value / (height * 0.7)) }));
  if (!live && !open) return null;
  return (
    <Modal transparent visible statusBarTranslucent navigationBarTranslucent animationType="none" onRequestClose={onClose}>
      <GestureHandlerRootView style={{ flex: 1 }}>
        <Animated.View style={[StyleSheet.absoluteFill, { backgroundColor: 'rgba(7,15,42,0.62)' }, shade]}><Pressable style={{ flex: 1 }} onPress={onClose} accessibilityRole="button" accessibilityLabel={t('Close')} /></Animated.View>
        <KeyboardAvoidingView behavior="padding" style={{ flex: 1, justifyContent: 'flex-end', pointerEvents: 'box-none' }}>
          <Animated.View style={[{ maxHeight: height - top - 24, borderTopLeftRadius: isLight() ? 18 : 28, borderTopRightRadius: isLight() ? 18 : 28, overflow: 'hidden', backgroundColor: dark ? color.night : color.ground }, move]}>
            <GestureDetector gesture={drag}>
              <View style={{ alignItems: 'center', paddingTop: 10, paddingBottom: 8 }}><View style={{ width: 44, height: 5, borderRadius: 3, backgroundColor: dark ? color.goldLine : '#C3CCE0' }} /></View>
            </GestureDetector>
            <ScrollView bounces={false} keyboardShouldPersistTaps="handled" contentContainerStyle={{ paddingHorizontal: 18, paddingBottom: bottom + 18, gap: 14 }}>
              {title ? <View style={{ gap: 2 }}><Txt w="display" size={24} c={dark ? color.white : color.ink}>{title}</Txt>{sub ? <Txt size={14} nums c={dark ? color.onDark : color.sub}>{sub}</Txt> : null}</View> : null}
              {children}
            </ScrollView>
          </Animated.View>
        </KeyboardAvoidingView>
      </GestureHandlerRootView>
    </Modal>
  );
}
