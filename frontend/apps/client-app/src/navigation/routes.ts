import type { ProofKind } from '../data/server';

/** Every page of the app and what it needs to open. */
export type Routes = {
  // before the app opens
  Language: { from?: 'settings' } | undefined; Login: undefined; Register: undefined; Code: undefined; ChoosePin: undefined; ProvePin: undefined; ChoosePassword: undefined; Proof: { kind?: ProofKind } | undefined; Waiting: undefined;
  Pin: undefined; PinForgot: undefined; PasswordForgot: undefined; PinLocked: { often?: boolean } | undefined; Changed: { what: 'pin' | 'password' }; NoApp: undefined; Update: undefined; AnotherPhone: undefined;
  // signed in
  Home: undefined; Settings: undefined; PinChange: undefined; Finger: undefined; PasswordChange: undefined; Phones: undefined; PhoneLost: { registration: string }; About: undefined;
};
/** Where the app can begin again, with nothing behind it. */
export type Start = 'Language' | 'Login' | 'Pin' | 'Code' | 'ChoosePin' | 'ProvePin' | 'ChoosePassword' | 'Proof' | 'Waiting' | 'Update' | 'Home';
