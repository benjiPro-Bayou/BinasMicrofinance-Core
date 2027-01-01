export type PhoneFacts = { model: string; system: 'android' | 'ios'; system_version: string; hint: string; changed_system: boolean };
/** The key of the phone. Everything is text in base64; `sign` makes ECDSA with P-256 and SHA-256, in ASN.1. */
export type PhoneKey = {
  publicKey(): Promise<string | null>;
  make(): Promise<string>;
  sign(text: string): Promise<string>;
  facts(): PhoneFacts;
};
