/** Calendar date of an ISO timestamp in the UI language, in UTC like the API. */
export function formatDate(iso, locale) {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeZone: 'UTC' }).format(new Date(iso))
}

/** `YYYY-MM-DD` of a date in UTC, the format of `<input type=date>` and the API. */
export const isoDay = (date) => date.toISOString().slice(0, 10)

/** The day `days` after (or before, when negative) a `YYYY-MM-DD` day. */
export function shiftDay(day, days) {
  const date = new Date(`${day}T00:00:00Z`)
  date.setUTCDate(date.getUTCDate() + days)
  return isoDay(date)
}

/** `YYYY-MM` of the month before `now`, in UTC: the payout period due next. */
export function previousMonth(now = new Date()) {
  return isoDay(new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() - 1, 1))).slice(0, 7)
}
