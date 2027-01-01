import { askServer } from '@binas/client-parts';
export * from '@binas/client-parts/server';

// Where the program for clients answers. It is fixed when the app is built. In a browser it is the address of the page.
const SERVER = process.env.EXPO_PUBLIC_SERVER ?? '';
export const ask = <T>(method: 'GET' | 'POST' | 'PUT', path: string, token?: string | null, body?: object) => askServer<T>(`${SERVER}/app/v1${path}`, { method, token, body });
