'use client';

import { useSyncExternalStore } from 'react';

let running = 0;
const watchers = new Set<() => void>();
const count = (by: number) => { running += by; watchers.forEach((tell) => tell()); };

/** Counts a file for as long as it is on its way. */
export async function uploading<T>(work: () => Promise<T>): Promise<T> {
  count(1);
  try { return await work(); } finally { count(-1); }
}

/** Files are still on their way, so a form that goes out now would miss them. */
export const useUploading = () => useSyncExternalStore((tell) => { watchers.add(tell); return () => { watchers.delete(tell); }; }, () => running > 0, () => false);
