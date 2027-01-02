import React, { type ComponentType } from 'react';
import { createBottomTabNavigator } from '@react-navigation/bottom-tabs';
import { createNativeStackNavigator } from '@react-navigation/native-stack';
import { color } from '@binas/ui-mobile';
import * as cash from '../features/cash';
import * as clients from '../features/clients';
import * as day from '../features/day';
import * as door from '../features/door';
import * as groups from '../features/groups';
import * as line from '../features/line';
import * as loans from '../features/loans';
import type { MainPage, Routes, Start } from './routes';
import { TabBar } from './TabBar';

const Tab = createBottomTabNavigator<Record<MainPage, undefined>>();
const mains: Record<MainPage, ComponentType> = { Today: day.Today, Collect: cash.Collect, Clients: clients.Clients, More: day.More };
const Main = () => (
  <Tab.Navigator tabBar={(p) => <TabBar {...p} />} screenOptions={{ headerShown: false, animation: 'shift', sceneStyle: { backgroundColor: color.ground } }}>
    {(Object.keys(mains) as MainPage[]).map((name) => <Tab.Screen key={name} name={name} component={mains[name]} />)}
  </Tab.Navigator>
);
/** Every page needs an entry here, the type tells when one is missing. */
const pages: Record<keyof Routes, ComponentType> = {
  Language: door.Language, SignIn: door.SignIn, Code: door.Code, Setup: door.Setup, Waiting: door.Waiting, ChoosePin: door.ChoosePin, Pin: door.Pin, PinChange: door.PinChange, Settings: door.Settings, About: door.About,
  Main, VisitNew: day.VisitNew, Visit: day.Visit, Work: day.Work,
  Sheet: cash.Sheet, Take: cash.Take, Receipt: cash.Receipt, Cash: cash.Cash, Withdraw: cash.Withdraw,
  Client: clients.Client, ClientNew: clients.ClientNew, ClientEdit: clients.ClientEdit, NoteNew: clients.NoteNew, PaperNew: clients.PaperNew,
  Groups: groups.Groups, Group: groups.Group, GroupNew: groups.GroupNew, Meeting: groups.Meeting,
  Loan: loans.Loan, LoanNew: loans.LoanNew, SavingsNew: loans.SavingsNew, Late: loans.Late, Contact: loans.Contact,
  Waits: line.Waits, EntryPage: line.EntryPage, Inbox: line.Inbox, Ask: line.Ask,
};
const FADE: (keyof Routes)[] = ['Pin', 'SignIn', 'Language', 'Main'];
const Stack = createNativeStackNavigator<Routes>();
export const RootNavigator = ({ start }: { start: Start }) => (
  <Stack.Navigator initialRouteName={start} screenOptions={{ headerShown: false, animation: 'slide_from_right', contentStyle: { backgroundColor: color.ground } }}>
    {(Object.keys(pages) as (keyof Routes)[]).map((name) => <Stack.Screen key={name} name={name} component={pages[name]} options={FADE.includes(name) ? { animation: 'fade' } : undefined} />)}
  </Stack.Navigator>
);
