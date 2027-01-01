import { requireNativeModule } from 'expo';
import type { PhoneKey } from './types';

export type { PhoneFacts, PhoneKey } from './types';
export const phoneKey = requireNativeModule<PhoneKey>('PhoneKey');
