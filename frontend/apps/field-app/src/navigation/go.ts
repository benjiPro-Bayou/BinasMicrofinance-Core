import { CommonActions, StackActions, useNavigation, useRoute } from '@react-navigation/native';
import { useMemo } from 'react';
import type { MainPage, Routes, Start } from './routes';

type Args<K extends keyof Routes> = undefined extends Routes[K] ? [params?: Routes[K]] : [params: Routes[K]];

/** Moves between pages. */
export function useGo() {
  const nav = useNavigation();
  return useMemo(() => ({
    to: <K extends keyof Routes>(name: K, ...[params]: Args<K>) => nav.dispatch(StackActions.push(name, params as object)),
    /** Takes the place of this page, so that "back" does not return to it. */
    swap: <K extends keyof Routes>(name: K, ...[params]: Args<K>) => nav.dispatch(StackActions.replace(name, params as object)),
    back: () => { if (nav.canGoBack()) nav.goBack(); },
    /** One of the pages with the bar at the bottom. */
    main: (screen: MainPage) => nav.dispatch(CommonActions.reset({ index: 0, routes: [{ name: 'Main', params: { screen } }] })),
    /** Starts again from a page, with nothing behind it. */
    start: (name: Start) => nav.dispatch(CommonActions.reset({ index: 0, routes: [{ name }] })),
  }), [nav]);
}
export type Go = ReturnType<typeof useGo>;

export const useParams = <K extends keyof Routes>(_: K) => (useRoute().params ?? {}) as NonNullable<Routes[K]>;
