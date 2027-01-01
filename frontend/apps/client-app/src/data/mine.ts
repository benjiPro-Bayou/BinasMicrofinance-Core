import { useCallback, useEffect, useRef, useState } from 'react';
import { AppState } from 'react-native';
import { useFocusEffect, useIsFocused } from '@react-navigation/native';
import { why } from '../features/say';
import { mine, onLocked } from './session';

// What was read is kept in the memory until the app is locked, so that a page opens at once. It is never written to the phone.
let kept = new Map<string, unknown>();
onLocked(() => { kept = new Map(); });

export type Read<T> = { data?: T; error: string; again: () => Promise<void> };
/** Reads something of the client. It is read again each time the page comes to the front. */
export function useMine<T>(path: string | null): Read<T> {
  const [, draw] = useState(0);
  const [error, setError] = useState('');
  const last = useRef(0);
  const again = useCallback(async () => {
    if (!path) return;
    const turn = ++last.current;
    const into = kept;
    let no = '';
    try { const got = await mine<T>('GET', path); into.set(path, got); } catch (e) { no = why(e); }
    if (turn !== last.current) return;
    setError(no);
    draw((n) => n + 1);
  }, [path]);
  useFocusEffect(useCallback(() => { setError(''); void again(); return () => { last.current++; }; }, [again]));
  const here = useIsFocused();
  useEffect(() => {
    if (!here) return;
    const back = AppState.addEventListener('change', (now) => { if (now === 'active') void again(); });
    return () => back.remove();
  }, [here, again]);
  return { data: path ? kept.get(path) as T | undefined : undefined, error, again };
}
