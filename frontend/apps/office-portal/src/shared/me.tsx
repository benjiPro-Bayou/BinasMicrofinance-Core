'use client';

import { usePathname, useRouter } from 'next/navigation';
import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react';
import type { Schemas } from '@binas/api-client';
import { core, newNotice, signedOut } from '../core';
import { problemOf, type Problem } from './problems';

export type Me = Schemas['Me'];
const Context = createContext<{ me?: Me; again: () => void }>({ again: () => undefined });
export const MeProvider = Context.Provider;
export const useMe = () => useContext(Context);

/** What the roles of this person allow. It only hides what would be refused: the core decides at each request. */
export function useRights() {
  const { me } = useMe();
  return {
    sees: (action: string) => me?.rights[action] !== undefined,
    makes: (action: string) => ['make', 'both'].includes(me?.rights[action] ?? ''),
  };
}

/** Shows a button only to those who may use it. */
export function Can({ make, children }: { make: string; children: ReactNode }) {
  return useRights().makes(make) ? <>{children}</> : null;
}

/** Who is signed in. Without somebody, every page leads to the sign in and back. */
export function useSignedIn(needed: boolean) {
  const [me, setMe] = useState<Me>();
  const [problem, setProblem] = useState<Problem>();
  const path = usePathname();
  const router = useRouter();
  const place = useRef(path);
  useEffect(() => { place.current = path; });
  const leave = useCallback(() => {
    setMe(undefined);
    router.replace(`/sign-in?to=${encodeURIComponent(place.current)}`);
  }, [router]);
  const again = useCallback(() => {
    core.GET('/me').then(({ data, error }) => {
      if (data?.step === 'open') { setMe(data); setProblem(undefined); }
      else if (data) leave();
      else if (problemOf(error).code !== 'not_signed_in') setProblem(problemOf(error));
    }, () => setProblem(problemOf({})));
  }, [leave]);

  useEffect(() => {
    if (!needed) { setMe(undefined); return; }
    addEventListener(signedOut, leave);
    return () => removeEventListener(signedOut, leave);
  }, [needed, leave]);
  const here = me !== undefined;
  useEffect(() => { if (needed && !here) again(); }, [needed, here, again]);
  useLive(needed && here, again);
  useIdle(needed ? me?.idle_minutes : undefined);
  return { me: needed ? me : undefined, problem: me ? undefined : problem, again };
}

/** Hears from the core what is new. When the connection ends it is made again, a little later each time. */
function useLive(on: boolean, again: () => void) {
  useEffect(() => {
    if (!on) return;
    let socket: WebSocket | undefined;
    let wait: ReturnType<typeof setTimeout> | undefined;
    let stop = false;
    let tries = 0;
    const open = () => {
      socket = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/v1/live`);
      socket.onopen = () => { tries = 0; };
      socket.onmessage = ({ data }) => {
        const tell = () => { if (!stop) { dispatchEvent(new Event(newNotice)); again(); } };
        // "all" goes to every open page of the institution, so they do not all ask in the same second.
        if ((JSON.parse(String(data)) as { what: string }).what === 'all') setTimeout(tell, Math.random() * 30_000);
        else tell();
      };
      socket.onclose = () => { if (!stop) wait = setTimeout(open, Math.min(60_000, 1000 * 2 ** tries++) * (0.5 + Math.random())); };
    };
    open();
    return () => { stop = true; clearTimeout(wait); socket?.close(); };
  }, [on, again]);
}

/** Signs out when nobody touched this browser for a while. As long as somebody types a long form, the session stays. */
function useIdle(minutes?: number) {
  useEffect(() => {
    if (!minutes) return;
    const key = 'binas-last-use'; // shared by all open pages
    let told = Date.now();
    const use = () => localStorage.setItem(key, String(Date.now()));
    use();
    const events = ['pointerdown', 'keydown', 'wheel'] as const;
    events.forEach((e) => addEventListener(e, use, { passive: true }));
    const every = setInterval(() => {
      const last = Number(localStorage.getItem(key));
      if (Date.now() - last > minutes * 60_000) void core.POST('/me/sign-out').finally(() => dispatchEvent(new Event(signedOut)));
      else if (last > told && Date.now() - told > minutes * 15_000) { told = Date.now(); void core.GET('/me/notices'); }
    }, 10_000);
    return () => { clearInterval(every); events.forEach((e) => removeEventListener(e, use)); };
  }, [minutes]);
}
