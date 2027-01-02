import type { Entry } from '../data/line';
import type { S } from '../data/server';

/** Every page of the app and what it needs to open. */
export type Routes = {
  Language: { from?: 'settings' } | undefined; SignIn: undefined; Code: undefined; Setup: undefined; Waiting: undefined; ChoosePin: undefined; Pin: undefined;
  Main: { screen?: MainPage } | undefined;
  Sheet: { group: string; name: string } | undefined; Take: { client: string; name: string; loan?: string; account?: string; number?: string; due?: string; received?: string }; Receipt: { id: string }; Cash: undefined; Withdraw: { client: string; name: string };
  VisitNew: { client?: string; name?: string } | undefined; Visit: { visit: S['FieldVisit'] };
  Client: { id: string; name: string }; ClientNew: undefined; ClientEdit: { id: string }; NoteNew: { id: string; name: string }; PaperNew: { id: string; name: string };
  Groups: undefined; Group: { id: string; name: string }; GroupNew: undefined; Meeting: { id: string; name: string; day: string };
  Loan: { id: string; number: string }; LoanNew: { client: string; name: string; needs?: string }; SavingsNew: { client: string; name: string; needs?: string }; Late: undefined; Contact: { id: string; name: string };
  Waits: undefined; EntryPage: { id: string }; Inbox: undefined; Ask: { id: string }; Work: undefined; Settings: undefined; PinChange: undefined; About: undefined;
};
export type { Entry };
/** The pages with the bar at the bottom. */
export type MainPage = 'Today' | 'Collect' | 'Clients' | 'More';
/** Where the app can begin again, with nothing behind it. */
export type Start = 'Language' | 'SignIn' | 'Code' | 'Setup' | 'Waiting' | 'ChoosePin' | 'Pin' | 'Main';
