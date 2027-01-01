import type { components } from '@binas/api-client/src/client.gen';

type S = components['schemas'];
export type Start = S['Start'];
export type Try = S['Try'];
export type Me = S['Me'];
export type Account = S['Account'];
export type Accounts = S['Accounts'];
export type AccountPage = S['AccountPage'];
export type LoanPage = S['LoanPage'];
export type Line = S['Line'];
export type Fee = S['Fee'];
export type Statement = S['Statement'];
export type StatementFile = S['StatementFile'];
export type Product = S['Product'];
export type LoanCost = S['LoanCost'];
export type LoanPayment = S['LoanPayment'];
export type Request = S['Request'];
export type RequestDetails = S['RequestDetails'];
export type Guarantee = S['Guarantee'];
export type Complaint = S['Complaint'];
export type Inbox = S['Inbox'];
export type Ways = S['Ways'];
export type MyData = S['MyData'];
export type MiniApp = S['MiniApp'];
export type MiniApps = S['MiniApps'];
export type MiniAppOpened = S['MiniAppOpened'];
export type WalletChoice = S['WalletChoice'];
export type PhoneLoan = S['PhoneLoan'];
export type PhoneLoans = S['PhoneLoans'];
export type PhoneLoanFacts = S['PhoneLoanFacts'];
export type Card = S['Card'];
export type Cards = S['Cards'];
export type PayPlaces = S['PayPlaces'];
export type PayBiller = S['PayBiller'];
export type PayAsked = S['PayAsked'];
export type PayQuestion = S['PayQuestion'];
export type PayCategory = S['PayCategory'];
export type Receipt = S['Receipt'];
export type Payments = S['Payments'];
export type Receiver = S['Receiver'];
export type SavedReceiver = S['SavedReceiver'];
export type Alias = S['Alias'];
export type AliasCode = S['AliasCode'];
export type Budget = S['Budget'];
export type Budgets = S['Budgets'];
export type Permission = S['Permission'];
export type Branch = S['Branch'];
export type Question = S['Question'];
export type PhoneOfClient = S['PhoneOfClient'];
export type Paper = S['Paper'];
export type ProofKind = S['ProofKind'];
export type SecretKind = S['SecretKind'];
export type Menu = S['Menu'];
export type MenuShown = S['MenuShown'];
export type WebCode = S['WebCode'];
export type CodeApp = S['CodeApp'];
export type RecoveryCodes = S['RecoveryCodes'];
export type Repeat = S['Repeat'];
export type Repeats = S['Repeats'];
export type Survey = S['Survey'];
export type Surveys = S['Surveys'];
export type Statements = S['Statements'];
export type Year = S['Year'];
export type Input = { join: S['JoinInput']; newPhone: S['NewPhoneInput']; forgot: S['ForgotInput']; signIn: S['SignInInput']; settings: S['Settings']; secret: S['SecretInput']; stop: S['StopInput']; request: S['RequestInput']; complaint: S['ComplaintInput']; file: S['StatementFileInput']; cost: S['LoanCostInput']; guarantee: S['GuaranteeReply']; cards: S['CardsInput']; find: S['ReceiverQuestion']; yes: S['PayYes']; loan: S['PhoneLoanYes']; budget: S['BudgetInput']; alias: S['AliasInput']; aliasState: S['AliasState']; receiver: S['SavedReceiverInput']; webJoin: S['WebJoinInput']; webSignIn: S['WebSignInInput']; repeat: S['RepeatInput']; survey: S['SurveyInput']; yearFile: S['YearFileInput'] };

/** A no of the server with its code. `no_connection` is ours: nothing came back. */
export class No extends Error {
  constructor(readonly code: string, readonly reference = '') { super(code); }
}

const WAIT = 25_000;
export type Asks = { method: 'GET' | 'POST' | 'PUT'; token?: string | null; body?: object; /** The browser sends the session that it keeps. */ cookies?: boolean };
/** Asks the program for clients. `at` is where it answers. */
export async function askServer<T>(at: string, { method, token, body, cookies }: Asks): Promise<T> {
  const stop = new AbortController();
  const late = setTimeout(() => stop.abort(), body && 'papers' in body ? 4 * WAIT : WAIT);
  try {
    const answer = await fetch(at, {
      method, signal: stop.signal, credentials: cookies ? 'same-origin' : 'omit', cache: 'no-store',
      headers: { ...(body ? { 'Content-Type': 'application/json' } : null), ...(token ? { Authorization: `Bearer ${token}` } : null) },
      body: body ? JSON.stringify(body) : undefined,
    }).catch(() => { throw new No('no_connection'); });
    const text = await answer.json().catch(() => null) as (T & { code?: string; reference?: string }) | null;
    if (answer.ok && text) return text;
    throw new No(text?.code ?? (answer.status >= 500 ? 'later' : 'not_readable'), text?.reference);
  } finally { clearTimeout(late); }
}
