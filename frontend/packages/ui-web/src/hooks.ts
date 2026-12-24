import { useEffect, useRef, useState, type KeyboardEvent as Key } from 'react';

/** Closes something when the person taps beside it, moves on with Tab, or presses Escape. */
export function useDismiss<T extends HTMLElement>(close: () => void) {
  const box = useRef<T>(null);
  const latest = useRef(close);
  useEffect(() => { latest.current = close; });
  useEffect(() => {
    const away = (e: Event) => { if (box.current && !box.current.contains(e.target as Node)) latest.current(); };
    const escape = (e: KeyboardEvent) => { if (e.key === 'Escape') latest.current(); };
    document.addEventListener('pointerdown', away);
    document.addEventListener('focusin', away);
    document.addEventListener('keydown', escape);
    return () => {
      document.removeEventListener('pointerdown', away);
      document.removeEventListener('focusin', away);
      document.removeEventListener('keydown', escape);
    };
  }, []);
  return box;
}

/** Up, down and Enter in a list of proposals. */
export function usePick(count: number, choose: (index: number) => void) {
  const [at, setAt] = useState(-1);
  return {
    at,
    reset: () => setAt(-1),
    onKeyDown: (e: Key) => {
      if (count === 0) return;
      if (e.key === 'ArrowDown') setAt((at + 1) % count);
      else if (e.key === 'ArrowUp') setAt(at <= 0 ? count - 1 : at - 1);
      else if (e.key === 'Enter') choose(Math.max(at, 0));
      else return;
      e.preventDefault();
    },
  };
}
