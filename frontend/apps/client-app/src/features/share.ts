import { Share } from 'react-native';

/** Opens the share window of the phone. */
export const share = (text: string) => { Share.share({ message: text }).catch(() => {}); };
