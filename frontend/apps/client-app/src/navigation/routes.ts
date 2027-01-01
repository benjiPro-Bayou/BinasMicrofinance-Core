import type { Account, Line, Product, ProofKind, Request } from '../data/server';

/** Every page of the app and what it needs to open. */
export type Routes = {
  // before the app opens
  Language: { from?: 'settings' } | undefined; Login: undefined; Register: undefined; Code: undefined; ChoosePin: undefined; ProvePin: undefined; ChoosePassword: undefined; Proof: { kind?: ProofKind } | undefined; Waiting: undefined;
  Pin: undefined; PinForgot: undefined; PasswordForgot: undefined; PinLocked: { often?: boolean } | undefined; Changed: { what: 'pin' | 'password' }; NoApp: undefined; Update: undefined; AnotherPhone: undefined;
  // signed in
  Main: { screen?: MainPage } | undefined; Settings: undefined; PinChange: undefined; Finger: undefined; PasswordChange: undefined; Phones: undefined; PhoneLost: { registration: string }; About: undefined;
  Account: { id: string }; Loan: { id: string }; Plan: { id: string }; Line: { line: Line; of: Account }; Statement: { id?: string } | undefined; Activity: undefined; HomeCards: undefined; Pocket: undefined;
  ProductPage: { of: Product; instead?: Request }; Requests: undefined; RequestPage: { id: string }; Guarantees: undefined; Guarantee: { id: string };
  Inbox: undefined; Ways: undefined; Help: undefined; Complaints: undefined; ComplaintPage: { id: string }; ComplaintNew: { said?: string; call?: boolean } | undefined; Branches: undefined;
  MyData: undefined; DataWrong: undefined;
};
/** The pages with the bar at the bottom. */
export type MainPage = 'Home' | 'Accounts' | 'Apply' | 'More';
/** Where the app can begin again, with nothing behind it. */
export type Start = 'Language' | 'Login' | 'Pin' | 'Code' | 'ChoosePin' | 'ProvePin' | 'ChoosePassword' | 'Proof' | 'Waiting' | 'Update' | 'Main';
