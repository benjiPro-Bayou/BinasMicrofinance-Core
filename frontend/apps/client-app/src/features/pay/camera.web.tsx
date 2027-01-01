import type { ComponentType } from 'react';

/** A browser does not look through the camera. There the client writes what stands in the code. */
export const Camera: ComponentType<{ onCode: (text: string) => void }> | null = null;
