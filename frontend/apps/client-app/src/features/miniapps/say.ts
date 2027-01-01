export { originOf, wants, type Told } from '@binas/client-parts';

// The page of the payment tells the page of the company, which is still open behind it.
type Result = { order: string; id: string };
let listens: ((x: Result) => void) | undefined;
export const onPaid = (f: (x: Result) => void) => { listens = f; return () => { if (listens === f) listens = undefined; }; };
export const paid = (x: Result) => listens?.(x);
