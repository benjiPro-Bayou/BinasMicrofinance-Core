import type { Schemas } from '@binas/api-client';

/** What a person reads for each code of the core. A code without a text here shows the general one. */
const texts: Record<string, string> = {
  not_signed_in: 'Sign in first. Sign in comes with users (piece 1F).',
  changed_meanwhile: 'Somebody else changed this meanwhile. Open it again and repeat your change.',
  not_found: 'This record does not exist.',
  busy: 'The system is busy. Try again.',
  request_number_time: 'The clock of this computer is wrong. Correct it and open the page again.',
  field_missing: 'Fill in this field.',
  field_wrong: 'This does not fit here.',
  name_used: 'This name is used already.',
  code_used: 'This code is used already. The code of a closed office is not used again.',
  code_form: 'Use letters, digits and dashes.',
  parent_level: 'Choose an open office of a higher level.',
  one_at_the_top: 'There is one office at the top.',
  country_not_active: 'This country is not active yet.',
  country_in_use: 'This country has offices, so it stays active.',
  date_too_late: 'This date is too late.',
  date_too_early: 'Choose a date after the business date.',
  use_move: 'Use "Move an office" for this.',
  not_active: 'Choose somebody who is active.',
  office_not_open: 'Choose an open office.',
  office_closed: 'This office is closed and stays as it is.',
  offices_below: 'Move or close the offices below it first.',
  staff_left: 'Move its staff to another office first.',
  top_stays: 'The top office stays where it is.',
  is_manager: 'Choose another manager for the office first.',
  phone_form: 'This is not a complete phone number.',
  map_form: 'Write degrees, for example 8.9950.',
  hours_wrong: 'Write the hours, the opening first.',
  position_wrong: 'A new level comes below the top.',
  top_has_no_clients: 'The top level cannot hold clients.',
  currency_not_active: 'This currency is not active yet.',
  currency_in_use: 'This currency was in use, so its decimals and rounding stay.',
  currency_is_base: 'This is a base or group currency, so it stays active.',
  currency_wrong: 'A currency has a code of three letters.',
  base_currency_stays: 'The base currency of a country with offices stays.',
  amount_wrong: 'Write amounts above zero that fit the decimals.',
  time_zone_unknown: 'Choose a time zone from the list.',
  day_wrong: 'Write month and day, for example 07-08.',
  phone_code_wrong: 'Write the digits only, for example 251.',
  phone_length_wrong: 'With its code, a phone number has at most 15 digits.',
  language_code_wrong: 'Each language has its own code, for example am.',
  one_default: 'One language is the default.',
  no_working_day: 'A week has at least one working day.',
  percent_wrong: 'Write a percentage from 0 to 100.',
  bands_wrong: 'The bands start at 0 and go up.',
  days_wrong: 'The last day is the first day or up to 60 days later.',
  chosen_date_wrong: 'Choose a day after the holiday.',
};

export type Problem = { code: string; text: string; field?: string };

export function problemOf(error: unknown): Problem {
  const p = error as Partial<Schemas['Problem']> | undefined;
  if (!p?.code) return { code: 'no_answer', text: 'No answer from the system. Check the connection and try again.' };
  return { code: p.code, field: p.field, text: texts[p.code] ?? `This did not work. Tell your administrator this number: ${p.reference ?? p.code}` };
}
