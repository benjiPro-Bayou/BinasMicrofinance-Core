import React, { type ComponentType } from 'react';
import { createNativeStackNavigator } from '@react-navigation/native-stack';
import { color } from '@binas/ui-mobile';
import { createBottomTabNavigator } from '@react-navigation/bottom-tabs';
import * as accounts from '../features/accounts/pages';
import * as arrange from '../features/accounts/arrange';
import { Statement } from '../features/accounts/statement';
import * as budgets from '../features/budgets/pages';
import * as help from '../features/help/pages';
import * as home from '../features/home/pages';
import * as loans from '../features/loans/pages';
import * as messages from '../features/messages/pages';
import * as alias from '../features/pay/alias';
import * as miniapps from '../features/miniapps/pages';
import * as codes from '../features/pay/codes';
import * as pay from '../features/pay/pages';
import * as wallet from '../features/wallet/pages';
import * as data from '../features/profile/data';
import * as profile from '../features/profile/pages';
import * as requests from '../features/requests/pages';
import * as signin from '../features/signin/pages';
import type { MainPage, Routes, Start } from './routes';
import { TabBar } from './TabBar';

const Tab = createBottomTabNavigator<Record<MainPage, undefined>>();
const mains: Record<MainPage, ComponentType> = { Home: home.Home, Accounts: accounts.Accounts, Apply: requests.Apply, More: home.More };
const Main = () => (
  <Tab.Navigator tabBar={(p) => <TabBar {...p} />} screenOptions={{ headerShown: false, animation: 'shift', sceneStyle: { backgroundColor: color.ground } }}>
    {(Object.keys(mains) as MainPage[]).map((name) => <Tab.Screen key={name} name={name} component={mains[name]} />)}
  </Tab.Navigator>
);

/** Every page needs an entry here, the type tells when one is missing. */
const pages: Record<keyof Routes, ComponentType> = {
  Language: signin.Language, Login: signin.Login, Register: signin.Register, Code: signin.Code, ChoosePin: signin.ChoosePin, ProvePin: signin.ProvePin, ChoosePassword: signin.ChoosePassword, Proof: signin.Proof, Waiting: signin.Waiting,
  Pin: signin.Pin, PinForgot: signin.PinForgot, PasswordForgot: signin.PasswordForgot, PinLocked: signin.PinLocked, Changed: signin.Changed, NoApp: signin.NoApp, Update: signin.Update, AnotherPhone: signin.AnotherPhone,
  Main, Settings: profile.Settings, PinChange: profile.PinChange, Finger: profile.Finger, PasswordChange: profile.PasswordChange, Phones: profile.Phones, PhoneLost: profile.PhoneLost, About: profile.About,
  Account: accounts.AccountPage, Line: accounts.LinePage, Activity: accounts.Activity, Cards: arrange.Cards, CardPage: arrange.CardPage, Pocket: accounts.Pocket, Statement, Loan: loans.Loan, Plan: loans.Plan,
  ProductPage: requests.ProductPage, Requests: requests.Requests, RequestPage: requests.RequestPage, Guarantees: requests.Guarantees, Guarantee: requests.GuaranteePage,
  Send: pay.Send, Bank: pay.Bank, Bills: pay.Bills, Bill: pay.Bill, Repay: pay.Repay, Confirm: pay.Confirm, Receipt: pay.ReceiptPage, Payments: pay.Payments, Receivers: pay.Receivers,
  Wallets: wallet.Wallets, PhoneLoans: wallet.PhoneLoansPage, PhoneLoan: wallet.PhoneLoanPage, PhoneLoanFacts: wallet.PhoneLoanFactsPage, PayLater: wallet.PayLater, GiveBack: wallet.GiveBack,
  MiniApps: miniapps.MiniApps, MiniAppAsks: miniapps.MiniAppAsks, MiniApp: miniapps.MiniApp,
  Scan: codes.Scan, MyQr: codes.MyQr, Aliases: alias.Aliases, AliasNew: alias.AliasNew, AliasPage: alias.AliasPage, Budget: budgets.Budget, BudgetPage: budgets.BudgetPage,
  Inbox: messages.Inbox, Ways: messages.Ways, Help: help.Help, Complaints: help.Complaints, ComplaintPage: help.ComplaintPage, ComplaintNew: help.ComplaintNew, Branches: help.Branches, MyData: data.MyData, DataWrong: data.DataWrong,
};
/** Pages that fade in, all others slide in from the side. */
const FADE: (keyof Routes)[] = ['Pin', 'Login', 'Language', 'PinLocked', 'Main', 'Update', 'AnotherPhone'];

const Stack = createNativeStackNavigator<Routes>();
export const RootNavigator = ({ start }: { start: Start }) => (
  <Stack.Navigator initialRouteName={start} screenOptions={{ headerShown: false, animation: 'slide_from_right', contentStyle: { backgroundColor: color.ground } }}>
    {(Object.keys(pages) as (keyof Routes)[]).map((name) => <Stack.Screen key={name} name={name} component={pages[name]} options={FADE.includes(name) ? { animation: 'fade' } : undefined} />)}
  </Stack.Navigator>
);
