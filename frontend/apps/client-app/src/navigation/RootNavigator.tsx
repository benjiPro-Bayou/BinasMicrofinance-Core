import React, { type ComponentType } from 'react';
import { createBottomTabNavigator } from '@react-navigation/bottom-tabs';
import { createNativeStackNavigator } from '@react-navigation/native-stack';
import { color } from '@binas/ui-mobile';
import * as accounts from '../features/accounts/pages';
import * as budgets from '../features/budgets/pages';
import * as home from '../features/home/pages';
import * as loans from '../features/loans/pages';
import * as miniapps from '../features/miniapps/pages';
import * as payments from '../features/payments/pages';
import { Receipt } from '../features/payments/Receipt';
import * as profile from '../features/profile/pages';
import * as signin from '../features/signin/pages';
import type { MainPage, Routes } from './routes';
import { TabBar } from './TabBar';

const Tab = createBottomTabNavigator<Record<MainPage, undefined>>();
const Main = () => (
  <Tab.Navigator tabBar={(p) => <TabBar {...p} />} screenOptions={{ headerShown: false, animation: 'shift', sceneStyle: { backgroundColor: color.ground } }}>
    <Tab.Screen name="Home" component={home.Home} />
    <Tab.Screen name="Accounts" component={home.Accounts} />
    <Tab.Screen name="Pay" component={home.Pay} />
    <Tab.Screen name="MiniApps" component={miniapps.MiniApps} />
    <Tab.Screen name="More" component={home.More} />
  </Tab.Navigator>
);

/** Every page needs an entry here, the type tells when one is missing. */
const pages: Record<Exclude<keyof Routes, 'Main'>, ComponentType> = {
  Language: signin.Language, Login: signin.Login, Register: signin.Register, Otp: signin.Otp, SetPin: signin.SetPin, UploadId: signin.UploadId, Checking: signin.Checking,
  Recover: signin.Recover, Pin: signin.Pin, PinForgot: signin.PinForgot, PinNew: signin.PinNew, PinDone: signin.PinDone, PinLocked: signin.PinLocked, PinChange: signin.PinChange,
  NewPhone: signin.NewPhone, NewPin: signin.NewPin, NewProof: signin.NewProof, NoApp: signin.NoApp,
  Account: accounts.Account, Cards: accounts.Cards, Card: accounts.CardPage, Deposit: accounts.Deposit, Shares: accounts.Shares, Pocket: accounts.Pocket, Statement: accounts.Statement, Activity: accounts.Activity, Line: accounts.LinePage,
  Send: payments.Send, Bank: payments.Bank, Bills: payments.Bills, Bill: payments.Bill, Confirm: payments.Confirm, Receipt, Stopped: payments.Stopped, Scan: payments.Scan, Qr: payments.Qr, Exchange: payments.Exchange, Charges: payments.Charges,
  People: payments.People, PersonDetail: payments.PersonDetail, PersonNew: payments.PersonNew,
  Loan: loans.Loan, Repay: loans.Repay, Schedule: loans.Schedule, LoanSummary: loans.LoanSummary, LoanNew: loans.LoanNew, LoanOffer: loans.LoanOffer, LoanChange: loans.LoanChange, Calculator: loans.Calculator, Guarantors: loans.Guarantors, GuaranteeAsk: loans.GuaranteeAsk,
  Apply: loans.Apply, SavingsNew: loans.SavingsNew, DepositNew: loans.DepositNew, SharesNew: loans.SharesNew, Applications: loans.Applications, Salary: loans.Salary, Payslip: loans.Payslip, Advance: loans.Advance,
  Budget: budgets.Budget, BudgetCategory: budgets.BudgetCategory, BudgetNew: budgets.BudgetNew, BudgetAlerts: budgets.BudgetAlerts,
  MiniApp: miniapps.MiniApp, MiniNew: miniapps.MiniNew, Shop: miniapps.Shop, ShopItem: miniapps.ShopItem, Cart: miniapps.Cart, Orders: miniapps.Orders,
  Profile: profile.Profile, Details: profile.Details, DetailsAsk: profile.DetailsAsk, Alias: profile.Alias, Phones: profile.Phones, Phone: profile.Phone, MyData: profile.MyData, Settings: profile.Settings,
  Notifications: profile.Notifications, Help: profile.Help, Report: profile.Report, ReportView: profile.ReportView, Branches: profile.Branches, About: profile.About, Text: profile.Text,
};
/** Pages that come up from below or fade, all others slide in from the side. */
const FADE: (keyof Routes)[] = ['Pin', 'Login', 'Language', 'PinLocked'];
const UP: (keyof Routes)[] = ['Scan', 'Receipt', 'Qr'];

const Stack = createNativeStackNavigator<Routes>();
export const RootNavigator = ({ start }: { start: 'Language' | 'Login' | 'Pin' }) => (
  <Stack.Navigator initialRouteName={start} screenOptions={{ headerShown: false, animation: 'slide_from_right', contentStyle: { backgroundColor: color.ground } }}>
    <Stack.Screen name="Main" component={Main} options={{ animation: 'fade' }} />
    {(Object.keys(pages) as (keyof typeof pages)[]).map((name) => <Stack.Screen key={name} name={name} component={pages[name]} options={FADE.includes(name) ? { animation: 'fade' } : UP.includes(name) ? { animation: 'slide_from_bottom', gestureEnabled: name !== 'Receipt' } : undefined} />)}
  </Stack.Navigator>
);
