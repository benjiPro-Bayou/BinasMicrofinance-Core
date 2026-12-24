import { useEffect, useState } from 'react';
import type { Schemas } from '@binas/api-client';
import { core } from '../core';

export type Look = Pick<Schemas['Theme'], 'name' | 'logo'> & { color?: string };
/** Tells the frame that the look was changed. */
export const newLook = 'binas-new-look';

/** Name, color and logo of the institution. Until somebody chooses a color, each part of the portal keeps its own blue. */
export function useLook(): Look {
  const [look, setLook] = useState<Look>({ name: 'Binas Core' });
  useEffect(() => {
    let stop = false;
    const read = () => void core.GET('/theme').then(({ data }) => { if (!stop && data) setLook({ name: data.name, logo: data.logo, color: data.version > 0 ? data.color : undefined }); }, () => undefined);
    read();
    addEventListener(newLook, read);
    return () => { stop = true; removeEventListener(newLook, read); };
  }, []);
  return look;
}
