export const color = {
  night: '#0A1740', deep: '#143A94', gold: '#EBD9B0', ink: '#101B3B', sub: '#56607C', line: '#E4E8F2',
  ground: '#F5F7FB', tint: '#EDF1FB', link: '#1E4DBB', white: '#FFFFFF', onDark: '#D5DEF5', pearlLine: '#E8DCBF',
  good: '#0B5D44', goodBg: '#DFF3EA', bad: '#8E1B14', badBg: '#FBE9E7', warn: '#7A5200', warnBg: '#FFF6DF', warnLine: '#EBD9B0', amber: '#B7791F', red: '#B3261E',
} as const;

export const font = {
  display: 'GildaDisplay_400Regular',
  regular: 'Manrope_400Regular',
  medium: 'Manrope_500Medium',
  semi: 'Manrope_600SemiBold',
  bold: 'Manrope_700Bold',
} as const;

export const shadow = { boxShadow: '0 1px 2px rgba(16,27,59,0.05), 0 12px 28px -12px rgba(16,27,59,0.16)' } as const;

/** Looks a client can give to a card. */
export type LookName = 'Sapphire' | 'Midnight' | 'Pearl' | 'Gold' | 'Emerald' | 'Wine';
export const LOOKS: Record<LookName, { colors: [string, string, string]; at: [number, number, number]; text: string }> = {
  Sapphire: { colors: ['#3A6CE0', '#1F4DB8', '#133585'], at: [0, 0.48, 1], text: '#FFFFFF' },
  Midnight: { colors: ['#1A2C63', '#0D1A45', '#081132'], at: [0, 0.6, 1], text: '#FFFFFF' },
  Pearl: { colors: ['#FFFFFF', '#E6ECF9', '#CBD7F0'], at: [0, 0.55, 1], text: '#101B3B' },
  Gold: { colors: ['#FBEFCB', '#E6C985', '#C09343'], at: [0, 0.52, 1], text: '#101B3B' },
  Emerald: { colors: ['#1F7F63', '#0E5442', '#07372B'], at: [0, 0.52, 1], text: '#FFFFFF' },
  Wine: { colors: ['#A03352', '#6C1B36', '#3D0C1D'], at: [0, 0.52, 1], text: '#FFFFFF' },
};
