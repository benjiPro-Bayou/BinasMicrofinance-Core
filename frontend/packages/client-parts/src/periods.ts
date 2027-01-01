import { addMonths, addMonthsToDay, dayFromNumber, dayNumber, daysInMonth, type Day } from '@binas/format';
import { t } from '@binas/languages';

const later = (a: Day, b: Day) => (a > b ? a : b);
/** The choices above the calendar. None of them begins before the account was opened. */
export function periods(today: Day, opened: Day): { id: string; name: string; from: Day; until: Day }[] {
  const month = today.slice(0, 7);
  const before = addMonths(month, -1);
  return [
    { id: 'month', name: t('This month'), from: `${month}-01`, until: today }, { id: 'week', name: t('7 days'), from: dayFromNumber(dayNumber(today) - 6), until: today },
    { id: 'before', name: t('Last month'), from: `${before}-01`, until: `${before}-${daysInMonth(before)}` }, { id: 'three', name: t('3 months'), from: addMonthsToDay(today, -3), until: today }, { id: 'year', name: t('This year'), from: `${today.slice(0, 4)}-01-01`, until: today },
  ].filter((p) => p.until >= opened).map((p) => ({ ...p, from: later(p.from, opened) }));
}
