// Times of the day as people write them.

/** Returns the time of the day in a language. */
export function timeOf(date: Date, language: string): string {
  return new Intl.DateTimeFormat(language, { timeStyle: "short" }).format(date);
}
