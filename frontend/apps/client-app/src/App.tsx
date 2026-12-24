import React, { useEffect, useState } from 'react';
import { View } from 'react-native';
import { GestureHandlerRootView } from 'react-native-gesture-handler';
import { SafeAreaProvider } from 'react-native-safe-area-context';
import { DefaultTheme, NavigationContainer, createNavigationContainerRef } from '@react-navigation/native';
import { StatusBar } from 'expo-status-bar';
import * as SplashScreen from 'expo-splash-screen';
import { useFonts } from 'expo-font';
import { GildaDisplay_400Regular } from '@expo-google-fonts/gilda-display/400Regular';
import { IBMPlexSans_400Regular } from '@expo-google-fonts/ibm-plex-sans/400Regular';
import { IBMPlexSans_500Medium } from '@expo-google-fonts/ibm-plex-sans/500Medium';
import { IBMPlexSans_600SemiBold } from '@expo-google-fonts/ibm-plex-sans/600SemiBold';
import { IBMPlexSans_700Bold } from '@expo-google-fonts/ibm-plex-sans/700Bold';
import { Manrope_400Regular } from '@expo-google-fonts/manrope/400Regular';
import { Manrope_500Medium } from '@expo-google-fonts/manrope/500Medium';
import { Manrope_600SemiBold } from '@expo-google-fonts/manrope/600SemiBold';
import { Manrope_700Bold } from '@expo-google-fonts/manrope/700Bold';
import { TextScale, color, isLight, setAppLook } from '@binas/ui-mobile';
import { getState, load, useStore } from './data/store';
import { BannerHost } from './navigation/BannerHost';
import { ButtonStrip } from './navigation/ButtonStrip';
import { RootNavigator } from './navigation/RootNavigator';
import type { Routes } from './navigation/routes';

SplashScreen.preventAutoHideAsync().catch(() => {});
const nav = createNavigationContainerRef<Routes>();
// Only while developing: lets the screen tests open any page. Not in the APK.
if (__DEV__) (globalThis as { __nav?: typeof nav }).__nav = nav;
const theme = () => ({ ...DefaultTheme, colors: { ...DefaultTheme.colors, primary: color.deep, background: color.ground, card: color.white, text: color.ink } });
/** Pages with blue behind the clock of the phone, in the Light look. All others are white there. */
const BLUE_TOP = ['Home', 'Pin', 'PinNew', 'SetPin', 'PinChange', 'Language', 'Login', 'Register', 'Otp', 'Recover', 'UploadId', 'Checking'];

export default function App() {
  const [fonts, fontError] = useFonts({ GildaDisplay_400Regular, Manrope_400Regular, Manrope_500Medium, Manrope_600SemiBold, Manrope_700Bold, IBMPlexSans_400Regular, IBMPlexSans_500Medium, IBMPlexSans_600SemiBold, IBMPlexSans_700Bold });
  const [loaded, setLoaded] = useState(false);
  const larger = useStore((s) => s.settings.larger);
  const look = useStore((s) => s.appLook);
  const [page, setPage] = useState<string>();
  const ready = loaded && (fonts || !!fontError);
  useEffect(() => { load().finally(() => setLoaded(true)); }, []);
  useEffect(() => { if (ready) SplashScreen.hideAsync().catch(() => {}); }, [ready]);
  if (!ready) return <View style={{ flex: 1, backgroundColor: color.night }} />;
  const s = getState();
  // The parts read their colors while they draw. A new look draws the whole app again, on the page where the client is.
  setAppLook(look);
  return (
    <GestureHandlerRootView style={{ flex: 1, backgroundColor: color.night }}>
      <SafeAreaProvider>
        <TextScale.Provider value={larger ? 1.15 : 1}>
          <StatusBar style={isLight() && page && !BLUE_TOP.includes(page) ? 'dark' : 'light'} />
          <NavigationContainer key={look} ref={nav} theme={theme()} initialState={nav.isReady() ? nav.getRootState() : undefined} onReady={() => setPage(nav.getCurrentRoute()?.name)} onStateChange={() => setPage(nav.getCurrentRoute()?.name)} documentTitle={{ enabled: false }}>
            <RootNavigator start={!s.languageChosen ? 'Language' : s.signedUp ? 'Pin' : 'Login'} />
          </NavigationContainer>
          <ButtonStrip />
          <BannerHost />
        </TextScale.Provider>
      </SafeAreaProvider>
    </GestureHandlerRootView>
  );
}
