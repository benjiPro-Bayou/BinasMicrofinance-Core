import type { Schemas } from '@binas/api-client';

type Who = Schemas['ApprovalWho'];
export const kindsOfCheckers: Record<Who['kind'], string> = { right: 'Anybody with the right to check', higher: 'Somebody at a higher office', role: 'A role', user: 'A named person' };
export const checkersText = (who: Who[]) => who.map((w) => w.name ?? kindsOfCheckers[w.kind]).join(', and ');
