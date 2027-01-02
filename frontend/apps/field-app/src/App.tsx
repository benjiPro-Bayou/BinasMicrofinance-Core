import React, { useEffect, useState } from 'react';
import { AppState, View } from 'react-native';
import { GestureHandlerRootView } from 'react-native-gesture-handler';
import { SafeAreaProvider } from 'react-native-safe-area-context';
import { CommonActions, DefaultTheme, NavigationContainer, createNavigationContainerRef } from '@react-navigation/native';
import { StatusBar } from 'expo-status-bar';
import * as SplashScreen from 'expo-splash-screen';
import { useFonts } from 'expo-font';
import { GildaDisplay_400Regular } from '@expo-google-fonts/gilda-display/400Regular';
import { IBMPlexSans_400Regular } from '@expo-google-fonts/ibm-plex-sans/400Regular';
import { IBMPlexSans_500Medium } from '@expo-google-fonts/ibm-plex-sans/500Medium';
import { IBMPlexSans_600SemiBold } from '@expo-google-fonts/ibm-plex-sans/600SemiBold';
import { IBMPlexSans_700Bold } from '@expo-google-fonts/ibm-plex-sans/700Bold';
import { TextScale, color, setAppLook } from '@binas/ui-mobile';
import { sync } from './data/queue';
import { idle, lock, mustSignIn, onLocked, touched } from './data/session';
import { getState, load, useStore } from './data/store';
import { ButtonStrip } from './navigation/ButtonStrip';
import { RootNavigator } from './navigation/RootNavigator';
import type { Routes, Start } from './navigation/routes';

SplashScreen.preventAutoHideAsync().catch(() => {});
const nav = createNavigationContainerRef<Routes>();
const theme = { ...DefaultTheme, colors: { ...DefaultTheme.colors, primary: color.deep, background: color.ground, card: color.white, text: color.ink } };
const BLUE_TOP: string[] = ['Language', 'SignIn', 'Waiting', 'ChoosePin', 'Pin', 'PinChange'];
// The app of the staff has one look, the plain one: it is read outside in the sun.
setAppLook('light');
const door = async (): Promise<Start> => (await mustSignIn() ? 'SignIn' : 'Pin');

export default function App() {
  const [fonts, fontError] = useFonts({ GildaDisplay_400Regular, IBMPlexSans_400Regular, IBMPlexSans_500Medium, IBMPlexSans_600SemiBold, IBMPlexSans_700Bold });
  const [start, setStart] = useState<Start>();
  const larger = useStore((s) => s.larger);
  const language = useStore((s) => s.language);
  const [page, setPage] = useState<string>();
  const ready = !!start && (fonts || !!fontError);
  useEffect(() => { load().then(async () => setStart(getState().languageChosen ? await door() : 'Language')).catch(() => setStart('Language')); }, []);
  useEffect(() => {
    if (!ready) return;
    SplashScreen.hideAsync().catch(() => {});
    const off = onLocked(() => { void door().then((name) => { if (nav.isReady()) nav.dispatch(CommonActions.reset({ index: 0, routes: [{ name }] })); }); });
    const clock = setInterval(() => { if (idle()) lock(); }, 5_000);
    // What waits goes as soon as there is a connection again.
    const turn = setInterval(() => { const s = getState(); if (s.open && !s.sending && (!s.online || s.line.some((e) => e.state === 'waits'))) void sync(); }, 20_000);
    const back = AppState.addEventListener('change', (now) => { if (now !== 'active') return; if (idle()) lock(); else if (getState().open) void sync(); });
    return () => { off(); clearInterval(clock); clearInterval(turn); back.remove(); };
  }, [ready]);
  if (!ready) return <View style={{ flex: 1, backgroundColor: color.night }} />;
  return (
    <GestureHandlerRootView style={{ flex: 1, backgroundColor: color.night }}>
      <SafeAreaProvider>
        <View style={{ flex: 1 }} onStartShouldSetResponderCapture={() => { touched(); return false; }}>
          <TextScale.Provider value={larger ? 1.15 : 1}>
            <StatusBar style={page && !BLUE_TOP.includes(page) ? 'dark' : 'light'} />
            <NavigationContainer key={language} ref={nav} theme={theme} initialState={nav.isReady() ? nav.getRootState() : undefined} onReady={() => setPage(nav.getCurrentRoute()?.name)} onStateChange={() => { touched(); setPage(nav.getCurrentRoute()?.name); }} documentTitle={{ enabled: false }}>
              <RootNavigator start={start} />
            </NavigationContainer>
            <ButtonStrip />
          </TextScale.Provider>
        </View>
      </SafeAreaProvider>
    </GestureHandlerRootView>
  );
}
