import { CommonActions, StackActions, useNavigation, useRoute } from '@react-navigation/native';
import { useMemo } from 'react';
import type { MainPage, Routes } from './routes';

type Args<K extends keyof Routes> = undefined extends Routes[K] ? [params?: Routes[K]] : [params: Routes[K]];

/** Moves between pages. */
export function useGo() {
  const nav = useNavigation();
  return useMemo(() => ({
    to: <K extends keyof Routes>(name: K, ...[params]: Args<K>) => nav.dispatch(StackActions.push(name, params as object)),
    /** Takes the place of this page, so that "back" does not return to it. */
    swap: <K extends keyof Routes>(name: K, ...[params]: Args<K>) => nav.dispatch(StackActions.replace(name, params as object)),
    back: () => { if (nav.canGoBack()) nav.goBack(); else nav.dispatch(CommonActions.reset({ index: 0, routes: [{ name: 'Main' }] })); },
    main: (screen: MainPage = 'Home') => nav.dispatch(CommonActions.reset({ index: 0, routes: [{ name: 'Main', params: { screen } }] })),
    /** Opens a page with only the main pages behind it. */
    fresh: <K extends keyof Routes>(name: K, ...[params]: Args<K>) => nav.dispatch(CommonActions.reset({ index: 1, routes: [{ name: 'Main' }, { name, params: params as object }] })),
    /** Starts again from a page of the sign in, with nothing behind it. */
    start: (name: 'Language' | 'Login' | 'Pin') => nav.dispatch(CommonActions.reset({ index: 0, routes: [{ name }] })),
  }), [nav]);
}
export type Go = ReturnType<typeof useGo>;

export const useParams = <K extends keyof Routes>(_: K) => (useRoute().params ?? {}) as NonNullable<Routes[K]>;
