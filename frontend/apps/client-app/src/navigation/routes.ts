import type { Account, Line, MiniApp, PayBiller, PayCategory, PayQuestion, PhoneLoan, PhoneLoanFacts, Product, ProofKind, Request } from '../data/server';
import type { Keep } from '../features/pay/pages';

/** Every page of the app and what it needs to open. */
export type Routes = {
  // before the app opens
  Language: { from?: 'settings' } | undefined; Login: undefined; Register: undefined; Code: undefined; ChoosePin: undefined; ProvePin: undefined; ChoosePassword: undefined; Proof: { kind?: ProofKind } | undefined; Waiting: undefined;
  Pin: undefined; PinForgot: undefined; PasswordForgot: undefined; PinLocked: { often?: boolean } | undefined; Changed: { what: 'pin' | 'password' }; NoApp: undefined; Update: undefined; AnotherPhone: undefined;
  // signed in
  Main: { screen?: MainPage } | undefined; Settings: undefined; PinChange: undefined; Finger: undefined; PasswordChange: undefined; Phones: undefined; PhoneLost: { registration: string }; About: undefined;
  Account: { id: string }; Loan: { id: string }; Plan: { id: string }; Line: { line: Line; of: Account }; Statement: { id?: string } | undefined; Activity: undefined; Cards: undefined; CardPage: { id: string }; Pocket: undefined;
  ProductPage: { of: Product; instead?: Request }; Requests: undefined; RequestPage: { id: string }; Guarantees: undefined; Guarantee: { id: string };
  Inbox: undefined; Ways: undefined; Help: undefined; Complaints: undefined; ComplaintPage: { id: string }; ComplaintNew: { said?: string; call?: boolean } | undefined; Branches: undefined;
  Send: { to?: string; amount?: string; tab?: 'person' | 'own' } | undefined; Bank: { bank?: string; number?: string } | undefined; Bills: undefined; Bill: { biller: PayBiller }; Repay: { id: string };
  MiniApps: undefined; MiniAppAsks: { app: MiniApp; change?: boolean }; MiniApp: { app: MiniApp; shares?: MiniApp['shares'] };
  Confirm: { q: PayQuestion; keep?: Keep; category?: PayCategory; order?: string }; Receipt: { id: string; keep?: Keep }; Payments: undefined; Receivers: undefined; Scan: undefined; MyQr: undefined; Aliases: undefined; AliasNew: undefined; AliasPage: { id: string };
  Wallets: undefined; PhoneLoans: undefined; PhoneLoan: { of: PhoneLoan }; PhoneLoanFacts: { of: PhoneLoan; ask: { account_id: string; amount: string; count: number; language: string }; facts: PhoneLoanFacts }; GiveBack: { id: string };
  PayLater: { q: PayQuestion; of: PhoneLoan; keep?: Keep; category?: PayCategory; order?: string };
  Budget: undefined; BudgetPage: { id: PayCategory };
  MyData: undefined; DataWrong: undefined;
};
/** The pages with the bar at the bottom. */
export type MainPage = 'Home' | 'Accounts' | 'Apply' | 'More';
/** Where the app can begin again, with nothing behind it. */
export type Start = 'Language' | 'Login' | 'Pin' | 'Code' | 'ChoosePin' | 'ProvePin' | 'ChoosePassword' | 'Proof' | 'Waiting' | 'Update' | 'Main';
