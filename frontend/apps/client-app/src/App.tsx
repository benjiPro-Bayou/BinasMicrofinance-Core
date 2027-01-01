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
import { Manrope_400Regular } from '@expo-google-fonts/manrope/400Regular';
import { Manrope_500Medium } from '@expo-google-fonts/manrope/500Medium';
import { Manrope_600SemiBold } from '@expo-google-fonts/manrope/600SemiBold';
import { Manrope_700Bold } from '@expo-google-fonts/manrope/700Bold';
import { TextScale, color, isLight, setAppLook } from '@binas/ui-mobile';
import { begin, idle, lock, onLocked, questions, tooOld, touched } from './data/session';
import { getState, load, useStore, type State } from './data/store';
import { clearShared } from './features/file';
import { pageOf } from './features/signin/way';
import { BannerHost } from './navigation/BannerHost';
import { ButtonStrip } from './navigation/ButtonStrip';
import { RootNavigator } from './navigation/RootNavigator';
import type { Routes, Start } from './navigation/routes';

SplashScreen.preventAutoHideAsync().catch(() => {});
const nav = createNavigationContainerRef<Routes>();
const theme = () => ({ ...DefaultTheme, colors: { ...DefaultTheme.colors, primary: color.deep, background: color.ground, card: color.white, text: color.ink } });
/** Pages with blue behind the clock of the phone, in the Light look. All others are white there. */
const BLUE_TOP: string[] = ['Home', 'Pin', 'ChoosePin', 'ProvePin', 'PinChange', 'Finger', 'Language', 'Login', 'Register', 'Code', 'ChoosePassword', 'PasswordForgot', 'Waiting'];

/** Where the app begins: a way in goes on where it was left. */
const first = (s: State): Start => (tooOld(s.start) ? 'Update' : !s.languageChosen ? 'Language' : s.way ? pageOf(s.way) : s.user ? 'Pin' : 'Login');

/** Asks whether another phone wants to come in. That needs no PIN, because it must be seen at once. */
const lookForQuestions = () => { if (getState().user) questions().then((list) => { if (list.length && nav.isReady() && nav.getCurrentRoute()?.name !== 'AnotherPhone') nav.navigate('AnotherPhone'); }).catch(() => {}); };

export default function App() {
  const [fonts, fontError] = useFonts({ GildaDisplay_400Regular, Manrope_400Regular, Manrope_500Medium, Manrope_600SemiBold, Manrope_700Bold, IBMPlexSans_400Regular, IBMPlexSans_500Medium, IBMPlexSans_600SemiBold, IBMPlexSans_700Bold });
  const [loaded, setLoaded] = useState(false);
  const larger = useStore((s) => s.larger);
  const look = useStore((s) => s.look);
  const language = useStore((s) => s.language);
  const [page, setPage] = useState<string>();
  const ready = loaded && (fonts || !!fontError);
  useEffect(() => { clearShared(); load().then(begin).catch(() => {}).finally(() => setLoaded(true)); }, []);
  useEffect(() => {
    if (!ready) return;
    SplashScreen.hideAsync().catch(() => {});
    lookForQuestions();
    const restart = (name: Start) => { if (nav.isReady()) nav.dispatch(CommonActions.reset({ index: 0, routes: [{ name }] })); };
    const off = onLocked(() => restart(getState().user ? 'Pin' : 'Login'));
    const clock = setInterval(() => { if (idle()) lock(); }, 5_000);
    const back = AppState.addEventListener('change', (now) => {
      if (now !== 'active') return;
      if (idle()) lock();
      begin().then((start) => { if (tooOld(start)) restart('Update'); }).catch(() => {});
      lookForQuestions();
    });
    return () => { off(); clearInterval(clock); back.remove(); };
  }, [ready]);
  if (!ready) return <View style={{ flex: 1, backgroundColor: color.night }} />;
  // The parts read their colors and texts while they draw. Another look or language draws the whole app again, on the page where the client is.
  setAppLook(look);
  return (
    <GestureHandlerRootView style={{ flex: 1, backgroundColor: color.night }}>
      <SafeAreaProvider>
        <View style={{ flex: 1 }} onStartShouldSetResponderCapture={() => { touched(); return false; }}>
          <TextScale.Provider value={larger ? 1.15 : 1}>
            <StatusBar style={isLight() && page && !BLUE_TOP.includes(page) ? 'dark' : 'light'} />
            <NavigationContainer key={`${look} ${language}`} ref={nav} theme={theme()} initialState={nav.isReady() ? nav.getRootState() : undefined} onReady={() => setPage(nav.getCurrentRoute()?.name)} onStateChange={() => setPage(nav.getCurrentRoute()?.name)} documentTitle={{ enabled: false }}>
              <RootNavigator start={first(getState())} />
            </NavigationContainer>
            <ButtonStrip />
            <BannerHost />
          </TextScale.Provider>
        </View>
      </SafeAreaProvider>
    </GestureHandlerRootView>
  );
}
