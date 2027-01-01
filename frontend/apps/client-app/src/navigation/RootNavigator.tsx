import React, { type ComponentType } from 'react';
import { createNativeStackNavigator } from '@react-navigation/native-stack';
import { color } from '@binas/ui-mobile';
import { Home } from '../features/home/pages';
import * as profile from '../features/profile/pages';
import * as signin from '../features/signin/pages';
import type { Routes, Start } from './routes';

/** Every page needs an entry here, the type tells when one is missing. */
const pages: Record<keyof Routes, ComponentType> = {
  Language: signin.Language, Login: signin.Login, Register: signin.Register, Code: signin.Code, ChoosePin: signin.ChoosePin, ProvePin: signin.ProvePin, ChoosePassword: signin.ChoosePassword, Proof: signin.Proof, Waiting: signin.Waiting,
  Pin: signin.Pin, PinForgot: signin.PinForgot, PasswordForgot: signin.PasswordForgot, PinLocked: signin.PinLocked, Changed: signin.Changed, NoApp: signin.NoApp, Update: signin.Update, AnotherPhone: signin.AnotherPhone,
  Home, Settings: profile.Settings, PinChange: profile.PinChange, Finger: profile.Finger, PasswordChange: profile.PasswordChange, Phones: profile.Phones, PhoneLost: profile.PhoneLost, About: profile.About,
};
/** Pages that fade in, all others slide in from the side. */
const FADE: (keyof Routes)[] = ['Pin', 'Login', 'Language', 'PinLocked', 'Home', 'Update', 'AnotherPhone'];

const Stack = createNativeStackNavigator<Routes>();
export const RootNavigator = ({ start }: { start: Start }) => (
  <Stack.Navigator initialRouteName={start} screenOptions={{ headerShown: false, animation: 'slide_from_right', contentStyle: { backgroundColor: color.ground } }}>
    {(Object.keys(pages) as (keyof Routes)[]).map((name) => <Stack.Screen key={name} name={name} component={pages[name]} options={FADE.includes(name) ? { animation: 'fade' } : undefined} />)}
  </Stack.Navigator>
);
