import { useState } from 'react';
import { currentLanguage, t } from '@binas/languages';
import { buzz } from '@binas/ui-mobile';
import { No } from '../data/server';
export * from './amounts';

/** What a no of the server means, in words for a client. */
export function why(e: unknown): string {
  const no = e instanceof No ? e : new No('');
  switch (no.code) {
    case 'no_connection': return t('There is no connection. Look at your internet and try again.');
    case 'later': return t('This does not work at the moment. Your money is safe. Try again in a few minutes.');
    case 'too_many_asked': return t('Too many questions came at once. Wait ten minutes and try again.');
    case 'details_wrong': return t('The account number, the names and the mobile number do not fit together. Write them as your branch has them.');
    case 'account_joint': return t('This account has more than one owner, so it cannot be used in the app.');
    case 'account_company': return t('An account of a company or a group cannot be used in the app.');
    case 'no_mobile': return t('Your branch has no mobile number of you. Please go there with your ID.');
    case 'username_taken': return t('Somebody else has this username. Choose another one.');
    case 'username_form': return t('A username has 4 to 40 small letters, digits, points or lines.');
    case 'password_short': return t('The password needs at least 8 characters.');
    case 'password_common': case 'password_name': return t('This password is too easy to guess. Do not use your name or a word that many people use.');
    case 'sign_in_wrong': return t('The username or password is wrong. After 5 wrong tries it is locked for 30 minutes.');
    case 'too_many_tries': return t('There were too many wrong tries. Wait an hour or go to a branch.');
    case 'try_over': case 'step_wrong': case 'proof_wrong': return t('This took too long. Please start again.');
    case 'code_wrong': return t('This code is wrong or too old. Look at the last SMS.');
    case 'too_many_codes': return t('You asked for too many codes. Wait an hour.');
    case 'sms_away': return t('We cannot send an SMS at the moment. Try again in a few minutes.');
    case 'pin_wrong': return t('This PIN is wrong.');
    case 'pin_locked': return t('The PIN is locked for 30 minutes after 5 wrong tries.');
    case 'pin_must_change': return t('The PIN was locked three times. Choose a new one.');
    case 'pin_easy': return t('This PIN is too easy to guess. Choose another one.');
    case 'papers_wrong': case 'file_type': case 'file_broken': case 'file_large': return t('The pictures are not clear. Take them again.');
    case 'phone_unknown': case 'phone_no_access': return t('This phone is not registered for you. Sign in with your username and password.');
    case 'phone_blocked': return t('This phone is blocked. Please go to a branch with your ID.');
    case 'phone_replaced': return t('You use another phone now. Sign in with your username and password to come back to this one.');
    case 'phone_waits': return t('This phone is not open yet. We still check that it is you.');
    case 'system_changed': return t('The system of this phone was changed, so the app cannot be used on it.');
    case 'app_changed': return t('This app was changed by somebody. Delete it and install it again from the store.');
    case 'app_too_old': return t('This version of the app is too old. Please update it.');
    case 'signed_out': case 'not_signed_in': return t('You were signed out. Enter your PIN again.');
    case 'client_closed': return t('Your account is not active. Please go to your branch.');
    case 'question_over': return t('This question is not open any more.');
    case 'not_found': return t('This is not there any more.');
    case 'days_turned': return t('The first day is after the last day. Change one of them.');
    case 'day_to_come': return t('The last day is after today. Choose an earlier one.');
    case 'day_before_opening': return t('The account was not open on the first day. Choose a later one.');
    case 'period_long': return t('One statement can have 12 months at most. Choose a shorter time.');
    case 'period_full': return t('There are too many payments in this time. Choose a shorter time.');
    case 'password_letters': return t('Use only letters from a to z, digits and signs.');
    case 'sample_outside': return t('This amount or this time is not possible here. Look at the limits.');
    case 'product_closed': return t('This cannot be asked for at the moment.');
    case 'field_missing': return t('Something is not filled in.');
    case 'too_many_requests': return t('Ten of your requests are waiting already. Wait for an answer or take one back.');
    case 'request_over': return t('This request has an answer already.');
    case 'request_taken': case 'loan_decided': return t('Your branch decided already. Please talk to your branch.');
    case 'question_old': return t('This took too long. Go back and ask for the total again.');
    case 'cost_changed': return t('The amount or the fee changed. Go back and look at it again.');
    case 'not_enough_money': return t('There is not enough money on this card. Choose another one.');
    case 'above_limit': case 'above_national': case 'over_limit': return t('This is more than you may pay. Your branch can tell you your limits.');
    case 'client_blocked': case 'account_blocked': return t('Payments are stopped for you at the moment. Please call your branch.');
    case 'account_not_usable': case 'account_not_active': case 'account_dormant': return t('This account cannot be used for that. Choose another one.');
    case 'same_account': return t('The money would go to the same account. Choose another one.');
    case 'other_currency': case 'alias_no_currency': return t('This account has another currency, so it does not work.');
    case 'balance_too_high': case 'level_too_low': return t('The account that gets the money cannot hold so much.');
    case 'too_many_decimals': case 'amount_wrong': return t('This amount is not right. Look at it again.');
    case 'bill_amount': return t('This bill cannot be paid with this amount.');
    case 'bill_paid': return t('This bill is paid already.');
    case 'order_unknown': case 'order_over': return t('This order cannot be paid any more. Start again in the mini app.');
    case 'order_other': return t('This order is for somebody else.');
    case 'mini_app_closed': return t('This mini app is switched off now.');
    case 'bill_late': return t('This bill is too late to be paid here. Please ask the company.');
    case 'bill_number_form': return t('This number does not look right. Write it as it stands on your bill.');
    case 'form_changed': return t('This page changed. Go back and open it again.');
    case 'partner_hours': return t('This does not work at this time of the day. Try again later.');
    case 'partner_amount': case 'partner_client_day': return t('This is more than can be sent there today. Choose a smaller amount.');
    case 'no_partner': case 'partner_off': case 'partner_day_full': case 'partner_money_low': case 'partner_open_full': case 'partner_service_off': case 'partner_not_ready': return t('This cannot be paid at the moment. Nothing was taken. Try again later.');
    case 'loan_payment': return t('This loan cannot be paid in the app now. Please talk to your branch.');
    case 'alias_unknown': case 'account_unknown': return t('Nobody was found. Look at the number or the name again.');
    case 'alias_searches': return t('You searched very often today. Ask for the account number, or try tomorrow.');
    case 'alias_used': case 'alias_rests': return t('Somebody else has or had this. Choose another one.');
    case 'alias_signs': case 'alias_length': return t('Use 5 to 20 small letters, digits and points, and start with a letter.');
    case 'alias_forbidden': return t('This word cannot be in a name. Choose another one.');
    case 'alias_most': return t('You have as many as you can have. Take one away first.');
    case 'alias_today': case 'alias_changes': return t('You changed this too often today. Try again tomorrow.');
    case 'alias_paused': return t('This is paused. Your branch can tell you more.');
    case 'alias_kind_off': case 'alias_not_wide': return t('This is not offered at the moment.');
    case 'phone_form': return t('This is not a phone number.');
    case 'code_not_sent': case 'alias_no_contact': return t('We cannot send an SMS at the moment. Try again in a few minutes.');
    case 'receivers_most': return t('Your list is full. Take somebody out first.');
    case 'card_cannot_pay': return t('This card cannot pay by itself. Choose a savings account that is open.');
    case 'limit_form': return t('This limit is not right. Write an amount above zero.');
    case 'phone_loan_closed': case 'wallet_closed': return t('This is not offered at the moment.');
    case 'wallet_there': return t('You have a wallet in this currency already.');
    case 'loan_terms_changed': return t('The facts of this loan changed. Go back and read them again.');
    case 'phone_loan_refused': case 'phone_loan_no_level': case 'phone_loan_no_new_client': case 'phone_loan_no_income': return t('This loan is not possible for you now. Your branch can tell you more.');
    case 'phone_loan_no_new_phone': return t('This phone is new. You can take a loan with it in a few days.');
    case 'phone_loan_no_late': return t('One of your loans is late. Pay it first.');
    case 'phone_loan_no_running': return t('You have this loan already. Pay it back first.');
    case 'phone_loan_much': case 'phone_loan_little': return t('This amount is not possible here. Look at the limits.');
    case 'days_over': case 'paid_already': return t('This loan cannot be given back any more.');
    case 'nobody_answers': return t('Nobody can take this at the moment. Please call your branch.');
    default: return no.reference ? t('This did not work. If it happens again, tell us this number: {number}', { number: no.reference.slice(0, 8) }) : t('This did not work. Please try again.');
  }
}
export const codeOf = (e: unknown) => (e instanceof No ? e.code : '');

/** Runs one thing at a time and keeps what went wrong. */
export function useWork() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const run = async (what: () => Promise<unknown>, otherwise?: (code: string) => boolean | void) => {
    if (busy) return;
    setBusy(true);
    setError('');
    try { await what(); } catch (e) {
      if (!otherwise?.(codeOf(e))) { setError(why(e)); buzz('error'); }
    } finally { setBusy(false); }
  };
  return { busy, error, setError, run };
}

const MONTHS = () => [t('January'), t('February'), t('March'), t('April'), t('May'), t('June'), t('July'), t('August'), t('September'), t('October'), t('November'), t('December')];
const two = (n: number) => String(n).padStart(2, '0');
/** A month such as 2026-12. */
export const monthText = (month: string) => `${MONTHS()[Number(month.slice(5)) - 1]} ${month.slice(0, 4)}`;
/** A day such as 2026-12-23, or a moment, in words. */
export const dayText = (at: string) => {
  const d = at.length === 10 ? new Date(`${at}T12:00:00`) : new Date(at);
  return currentLanguage() === 'en' ? `${d.getDate()} ${MONTHS()[d.getMonth()]} ${d.getFullYear()}` : t('{day} {month} {year}', { day: d.getDate(), month: MONTHS()[d.getMonth()]!, year: d.getFullYear() });
};
export const momentText = (at: string) => { const d = new Date(at); return `${dayText(at)}, ${two(d.getHours())}:${two(d.getMinutes())}`; };
