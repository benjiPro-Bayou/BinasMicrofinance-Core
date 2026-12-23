import type { AccountId, BillKind, CategoryId } from '../data/sample';
import type { Intent, Receipt } from '../data/store';

/** Every page of the app and what it needs to open. */
export type Routes = {
  // before the app opens
  Language: { from?: 'settings' } | undefined; Login: undefined; Register: undefined; Otp: { next: 'SetPin' | 'NewPin' }; SetPin: undefined; UploadId: undefined; Checking: undefined;
  Recover: undefined; Pin: undefined; PinForgot: undefined; PinNew: undefined; PinDone: undefined; PinLocked: undefined; PinChange: undefined;
  NewPhone: undefined; NewPin: undefined; NewProof: undefined; NoApp: undefined;
  // the five main pages
  Main: { screen?: MainPage } | undefined;
  // accounts and cards
  Account: { id: AccountId }; Cards: undefined; Card: { id: AccountId }; Deposit: { id: 'dep' | 'sch' }; Shares: undefined; Pocket: undefined; Statement: { id?: AccountId } | undefined; Activity: undefined; Line: { id: string };
  // payments
  Send: { person?: string; tab?: 'person' | 'own'; amount?: number; from?: AccountId } | undefined; Bank: { mode?: 'alias' | 'number' } | undefined; Bills: undefined; Bill: { kind: BillKind; number?: string };
  Confirm: { intent: Intent; choose?: boolean }; Receipt: { receipt: Receipt }; Stopped: { asked?: number; view?: 'limit' | 'out' | 'closed' } | undefined; Scan: undefined; Qr: undefined; Exchange: undefined; Charges: undefined;
  People: undefined; PersonDetail: { id: string }; PersonNew: { id?: string; scanned?: boolean } | undefined;
  // loans and applications
  Loan: undefined; Repay: undefined; Schedule: undefined; LoanSummary: undefined; LoanNew: undefined; LoanOffer: undefined; LoanChange: undefined; Calculator: undefined; Guarantors: undefined; GuaranteeAsk: undefined;
  Apply: undefined; SavingsNew: undefined; DepositNew: undefined; SharesNew: undefined; Applications: undefined; Salary: undefined; Payslip: { month: string }; Advance: undefined;
  // budgets
  Budget: undefined; BudgetCategory: { id: CategoryId }; BudgetNew: { id?: CategoryId } | undefined; BudgetAlerts: undefined;
  // mini apps and the shop
  MiniApp: { name: string }; MiniNew: undefined; Shop: undefined; ShopItem: { id: string }; Cart: undefined; Orders: undefined;
  // profile and help
  Profile: undefined; Details: undefined; DetailsAsk: undefined; Alias: undefined; Phones: undefined; Phone: { tab?: 'this' | 'other' | 'lost' } | undefined; MyData: undefined; Settings: { tab?: 'app' | 'safe' | 'preview' } | undefined;
  Notifications: undefined; Help: undefined; Report: undefined; ReportView: undefined; Branches: undefined; About: undefined; Text: { kind: 'terms' | 'privacy' };
};
export type MainPage = 'Home' | 'Accounts' | 'Pay' | 'MiniApps' | 'More';
