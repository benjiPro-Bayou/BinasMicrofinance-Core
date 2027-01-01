import type { Schemas } from '@binas/api-client';
import { textOf } from '@binas/staff-web/menus/form-fields';
import { icons } from '@binas/staff-web/menus/icons';

export type Name = Schemas['MenuName'];
export type Item = Schemas['MenuItem'];
export type Shown = Schemas['MenuShown'];
export type Full = Schemas['MenuFull'];
export type Who = Schemas['MenuWho'];
export type Texts = Schemas['MenuTexts'];
export type Language = Schemas['MenuLanguage'];

export const menusHome = '/administration/all-system/menus';
export const formsHome = '/administration/all-system/forms';
export const system = '/administration/all-system';
export const saveMenu = 'menus.menu.save';
export const opens: Record<Item['opens'], string> = { group: 'A group of items', screen: 'A page of ours', form: 'A form of a biller', link: 'A web page outside' };
export const accountKinds: Record<Schemas['AccountKind'], string> = { savings: 'Savings', fixed_deposit: 'Fixed deposit', recurring_deposit: 'Recurring deposit' };
export const portals: Name[] = ['teller', 'supervisor', 'branch-manager', 'back-office', 'accounting', 'administration', 'compliance'];
export const withForms: Name[] = ['teller', 'client-app', 'online-banking', 'ussd'];
/** GraduationCap is read as "Graduation cap". */
export const iconOptions = Object.keys(icons).sort().map((value) => ({ value, name: value.replace(/([a-z])([A-Z0-9])/g, (_, a: string, b: string) => `${a} ${b.toLowerCase()}`) }));
export const nameOf = (x: Item) => textOf(x.names) || 'Without a name';

/** Where an item stands: 2 in the group 0 is [0, 2]. */
export type At = number[];
export const placeOf = (at: At) => `items.${at.join('.items.')}`;
/** The item that a problem such as items.0.items.2.link is about. */
export function itemOf(field?: string): At | undefined {
  const found = field?.match(/^items\.\d+(\.items\.\d+)*/)?.[0];
  return found?.match(/\d+/g)?.map(Number);
}
export const itemAt = (items: Item[], [n, ...rest]: At): Item | undefined => (n === undefined ? undefined : rest.length ? itemAt(items[n]?.items ?? [], rest) : items[n]);

/** The list in which an item stands, changed by `to`. */
function within(items: Item[], group: At, to: (list: Item[]) => Item[]): Item[] {
  const [n, ...rest] = group;
  return n === undefined ? to(items) : items.map((x, i) => (i === n ? { ...x, items: within(x.items ?? [], rest, to) } : x));
}
export const replaceAt = (items: Item[], at: At, next: Item) => within(items, at.slice(0, -1), (list) => list.map((x, i) => (i === at.at(-1) ? next : x)));
export const removeAt = (items: Item[], at: At) => within(items, at.slice(0, -1), (list) => list.filter((_, i) => i !== at.at(-1)));
export const addTo = (items: Item[], group: At, x: Item) => within(items, group, (list) => [...list, x]);
/** Up or down among its neighbors. */
export const swapAt = (items: Item[], at: At, by: 1 | -1) => within(items, at.slice(0, -1), (list) => {
  const [n, other] = [at.at(-1)!, at.at(-1)! + by];
  return other < 0 || other >= list.length ? list : list.map((x, i) => (i === n ? list[other]! : i === other ? list[n]! : x));
});

/** Every item with its place, groups before what is in them. */
export const flat = (items: Item[], above: At = []): { at: At; x: Item }[] => items.flatMap((x, n) => [{ at: [...above, n], x }, ...flat(x.items ?? [], [...above, n])]);

export function newKey(items: Item[], from: string) {
  const plain = from.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 34) || 'item';
  const used = new Set(flat(items).map(({ x }) => x.key));
  let key = plain;
  for (let n = 2; used.has(key); n++) key = `${plain}-${n}`;
  return key;
}

/** An item as the core wants it, without what belongs to another kind. */
export function tidy(x: Item): Item {
  const who = Object.fromEntries(Object.entries(x.who ?? {}).filter(([, v]) => (Array.isArray(v) ? v.length > 0 : v !== undefined && v !== '' && v !== null))) as Who;
  const partner = x.opens !== 'group' && x.opens !== 'form' && x.partner_id ? x.partner_id : undefined;
  const depends = partner !== undefined || x.opens === 'form';
  return {
    key: x.key, opens: x.opens, names: clean(x.names), icon: x.icon, help: x.help && Object.keys(clean(x.help)).length ? clean(x.help) : undefined,
    screen: x.opens === 'screen' ? x.screen : undefined, form_id: x.opens === 'form' ? x.form_id : undefined, link: x.opens === 'link' ? x.link?.trim() : undefined,
    items: x.opens === 'group' ? (x.items ?? []).map(tidy) : undefined,
    partner_id: partner, service: partner ? x.service : undefined,
    when_off: depends ? { hide: x.when_off?.hide ?? false, when_low: x.when_off?.when_low ?? false, texts: x.when_off?.hide ? undefined : clean(x.when_off?.texts ?? {}) } : undefined,
    who: Object.keys(who).length ? who : undefined,
  };
}
export const clean = (texts: Texts): Texts => Object.fromEntries(Object.entries(texts).flatMap(([k, v]) => (v.trim() ? [[k, v.trim()]] : [])));
