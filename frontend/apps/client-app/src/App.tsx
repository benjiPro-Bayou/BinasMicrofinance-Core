import React, { useEffect, useState } from 'react';
import { View } from 'react-native';
import { GestureHandlerRootView } from 'react-native-gesture-handler';
import { SafeAreaProvider } from 'react-native-safe-area-context';
import { DefaultTheme, NavigationContainer, createNavigationContainerRef } from '@react-navigation/native';
import { StatusBar } from 'expo-status-bar';
import * as SplashScreen from 'expo-splash-screen';
import { useFonts } from 'expo-font';
import { GildaDisplay_400Regular } from '@expo-google-fonts/gilda-display/400Regular';
import { Manrope_400Regular } from '@expo-google-fonts/manrope/400Regular';
import { Manrope_500Medium } from '@expo-google-fonts/manrope/500Medium';
import { Manrope_600SemiBold } from '@expo-google-fonts/manrope/600SemiBold';
import { Manrope_700Bold } from '@expo-google-fonts/manrope/700Bold';
import { TextScale, color } from '@binas/ui-mobile';
import { getState, load, useStore } from './data/store';
import { BannerHost } from './navigation/BannerHost';
import { ButtonStrip } from './navigation/ButtonStrip';
import { RootNavigator } from './navigation/RootNavigator';

SplashScreen.preventAutoHideAsync().catch(() => {});
const nav = createNavigationContainerRef();
// Only while developing: lets the screen tests open any page. Not in the APK.
if (__DEV__) (globalThis as { __nav?: typeof nav }).__nav = nav;
const theme = { ...DefaultTheme, colors: { ...DefaultTheme.colors, primary: color.deep, background: color.ground, card: color.white, text: color.ink } };

export default function App() {
  const [fonts, fontError] = useFonts({ GildaDisplay_400Regular, Manrope_400Regular, Manrope_500Medium, Manrope_600SemiBold, Manrope_700Bold });
  const [loaded, setLoaded] = useState(false);
  const larger = useStore((s) => s.settings.larger);
  const ready = loaded && (fonts || !!fontError);
  useEffect(() => { load().finally(() => setLoaded(true)); }, []);
  useEffect(() => { if (ready) SplashScreen.hideAsync().catch(() => {}); }, [ready]);
  if (!ready) return <View style={{ flex: 1, backgroundColor: color.night }} />;
  const s = getState();
  return (
    <GestureHandlerRootView style={{ flex: 1, backgroundColor: color.night }}>
      <SafeAreaProvider>
        <TextScale.Provider value={larger ? 1.15 : 1}>
          <StatusBar style="light" />
          <NavigationContainer ref={nav} theme={theme} documentTitle={{ enabled: false }}>
            <RootNavigator start={!s.languageChosen ? 'Language' : s.signedUp ? 'Pin' : 'Login'} />
          </NavigationContainer>
          <ButtonStrip />
          <BannerHost />
        </TextScale.Provider>
      </SafeAreaProvider>
    </GestureHandlerRootView>
  );
}
