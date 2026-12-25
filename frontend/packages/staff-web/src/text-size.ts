import { useEffect, useSyncExternalStore } from 'react';

/** How large the letters are. This browser keeps it, for both portals and for everybody who uses it. */
export const textSizes = { 100: 'Normal', 125: 'Large', 150: 'Very large' } as const;
export type TextSize = keyof typeof textSizes;

const key = 'binas-text-size';
const changed = 'binas-text-size';
const read = (): TextSize => { const n = Number(localStorage.getItem(key)); return n in textSizes ? n as TextSize : 100; };
const listen = (tell: () => void) => {
  addEventListener(changed, tell);
  addEventListener('storage', tell); // another tab
  return () => { removeEventListener(changed, tell); removeEventListener('storage', tell); };
};

export const useTextSize = () => useSyncExternalStore(listen, read, () => 100 as TextSize);
export function setTextSize(size: TextSize) {
  localStorage.setItem(key, String(size));
  dispatchEvent(new Event(changed));
}

/** Every size in the styles counts from the one of the page, and that one from the setting of the browser. */
export function useLargeText() {
  const size = useTextSize();
  useEffect(() => { document.documentElement.style.fontSize = size === 100 ? '' : `${size}%`; }, [size]);
}
