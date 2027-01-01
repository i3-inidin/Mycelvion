// Times as people write them.

/** Returns the time of the day in a language. */
export function timeOf(date: Date, language: string): string {
  return new Intl.DateTimeFormat(language, { timeStyle: "short" }).format(date);
}

/** Returns the day and the time of the day in a language. */
export function momentOf(date: Date, language: string): string {
  const times = new Intl.DateTimeFormat(language, { dateStyle: "medium", timeStyle: "short" });
  return times.format(date);
}
