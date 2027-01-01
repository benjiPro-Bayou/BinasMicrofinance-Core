import React, { useEffect, useRef, type MutableRefObject } from 'react';
import type { Told } from './say';

export type Props = { address: string; origin: string; name: string; onSay: (text: unknown) => void; tell: MutableRefObject<((x: Told) => void) | undefined> };

/** In a browser the page of the company stands in a frame, which cannot look at ours. */
export function Frame({ address, origin, name, onSay, tell }: Props) {
  const frame = useRef<HTMLIFrameElement>(null);
  const say = useRef(onSay);
  say.current = onSay;
  useEffect(() => {
    tell.current = (x) => frame.current?.contentWindow?.postMessage(JSON.stringify(x), origin);
    const hears = (e: MessageEvent) => { if (e.origin === origin && e.source === frame.current?.contentWindow) say.current(e.data); };
    window.addEventListener('message', hears);
    return () => { window.removeEventListener('message', hears); tell.current = undefined; };
  }, [origin, tell]);
  return <iframe ref={frame} src={address} title={name} sandbox="allow-scripts allow-forms allow-same-origin" referrerPolicy="no-referrer" style={{ border: 0, width: '100%', height: '100%', display: 'block', background: '#FFFFFF' }} />;
}
