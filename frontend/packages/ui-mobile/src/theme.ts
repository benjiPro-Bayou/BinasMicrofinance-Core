/** The two looks of the app: Fancy (sapphire, gold and woven lines) and Light (flat blue and white). */
export type AppLook = 'fancy' | 'light';

const FANCY = {
  color: {
    night: '#0A1740', deep: '#143A94', gold: '#EBD9B0', ink: '#101B3B', sub: '#56607C', line: '#E4E8F2',
    ground: '#F5F7FB', tint: '#EDF1FB', link: '#1E4DBB', white: '#FFFFFF', onDark: '#D5DEF5', pearlLine: '#E8DCBF',
    good: '#0B5D44', goodBg: '#DFF3EA', bad: '#8E1B14', badBg: '#FBE9E7', warn: '#7A5200', warnBg: '#FFF6DF', warnLine: '#EBD9B0', amber: '#B7791F', red: '#B3261E',
    waitBg: '#FCEFD0', infoBg: '#E3EAFB', noteBg: '#E8EFFD', noteInk: '#2B4377', warnInk: '#6B4A05',
    /** The part that a payment adds to a budget. */
    more: '#D3A95C', field: '#8C9ABB', pill: '#D5DDEE', tile: '#F1F4FC', goldLine: 'rgba(235,217,176,0.55)',
  },
  font: { display: 'GildaDisplay_400Regular', regular: 'Manrope_400Regular', medium: 'Manrope_500Medium', semi: 'Manrope_600SemiBold', bold: 'Manrope_700Bold' },
  /** Corners. */
  round: { card: 22, button: 16, field: 16, tile: 18, account: 20 },
  /** The letters for figures and titles are wider in the Light look, so they are drawn smaller. */
  displayScale: 1,
  shadow: { boxShadow: '0 1px 2px rgba(16,27,59,0.05), 0 12px 28px -12px rgba(16,27,59,0.16)' } as { boxShadow?: string; borderWidth?: number; borderColor?: string },
};
type Tokens = typeof FANCY;
const LIGHT: Tokens = {
  color: {
    night: '#0B62D6', deep: '#0B62D6', gold: '#FFFFFF', ink: '#0B1F44', sub: '#4A5B7C', line: '#D9E2F2',
    ground: '#F2F6FD', tint: '#E6EEFD', link: '#0B62D6', white: '#FFFFFF', onDark: '#FFFFFF', pearlLine: '#D9E2F2',
    good: '#0B5D44', goodBg: '#DDF3EA', bad: '#A01F18', badBg: '#FCE5E2', warn: '#854600', warnBg: '#FDEED3', warnLine: '#FDEED3', amber: '#946200', red: '#B3261E',
    waitBg: '#FDEED3', infoBg: '#E6EEFD', noteBg: '#E6EEFD', noteInk: '#0B1F44', warnInk: '#6B3900',
    more: '#4C93F0', field: '#8FA3C6', pill: '#D9E2F2', tile: '#F2F6FD', goldLine: 'rgba(255,255,255,0.45)',
  },
  font: { display: 'IBMPlexSans_600SemiBold', regular: 'IBMPlexSans_400Regular', medium: 'IBMPlexSans_500Medium', semi: 'IBMPlexSans_600SemiBold', bold: 'IBMPlexSans_700Bold' },
  round: { card: 14, button: 8, field: 8, tile: 15, account: 16 },
  displayScale: 0.86,
  shadow: { borderWidth: 1, borderColor: '#D9E2F2' },
};

/** Looks a client can give to a card. */
export type LookName = 'Sapphire' | 'Midnight' | 'Pearl' | 'Gold' | 'Emerald' | 'Wine';
type CardLook = { colors: [string, string, string]; at: [number, number, number]; text: string };
const CARDS: Record<LookName, CardLook> = {
  Sapphire: { colors: ['#3A6CE0', '#1F4DB8', '#133585'], at: [0, 0.48, 1], text: '#FFFFFF' },
  Midnight: { colors: ['#1A2C63', '#0D1A45', '#081132'], at: [0, 0.6, 1], text: '#FFFFFF' },
  Pearl: { colors: ['#FFFFFF', '#E6ECF9', '#CBD7F0'], at: [0, 0.55, 1], text: '#101B3B' },
  Gold: { colors: ['#FBEFCB', '#E6C985', '#C09343'], at: [0, 0.52, 1], text: '#101B3B' },
  Emerald: { colors: ['#1F7F63', '#0E5442', '#07372B'], at: [0, 0.52, 1], text: '#FFFFFF' },
  Wine: { colors: ['#A03352', '#6C1B36', '#3D0C1D'], at: [0, 0.52, 1], text: '#FFFFFF' },
};
const flat = (c: string, text = '#FFFFFF'): CardLook => ({ colors: [c, c, c], at: [0, 0.5, 1], text });
const FLAT_CARDS: Record<LookName, CardLook> = {
  Sapphire: flat('#0A4FAE'), Midnight: flat('#0B1F44'), Pearl: flat('#FFFFFF', '#0B1F44'), Gold: flat('#F3CE6B', '#0B1F44'), Emerald: flat('#0B6E5B'), Wine: flat('#9B1C3B'),
};

// One set of values that every part reads while it draws. `setAppLook` fills in the other look, and the app then draws itself again.
export const color = { ...FANCY.color };
export const font = { ...FANCY.font };
export const round = { ...FANCY.round };
export const shadow = { ...FANCY.shadow };
export const LOOKS = { ...CARDS };
let look: AppLook = 'fancy';
let scale = FANCY.displayScale;
export const isLight = () => look === 'light';
export const displayScale = () => scale;
export function setAppLook(to: AppLook) {
  if (to === look) return;
  look = to;
  const t = to === 'light' ? LIGHT : FANCY;
  Object.assign(color, t.color);
  Object.assign(font, t.font);
  Object.assign(round, t.round);
  for (const k of Object.keys(shadow) as (keyof typeof shadow)[]) delete shadow[k];
  Object.assign(shadow, t.shadow);
  Object.assign(LOOKS, to === 'light' ? FLAT_CARDS : CARDS);
  scale = t.displayScale;
}
