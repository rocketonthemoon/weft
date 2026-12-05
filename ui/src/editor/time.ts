// Time formatting for the editor (pure: no DOM or storage, so it is unit-testable in Node).
// The formatters are made once: toLocale*String builds a new one on every call, and the history panel formats
// every step's time after every edit.
const clockFmt = new Intl.DateTimeFormat([], { hour: "2-digit", minute: "2-digit", hour12: false });
const dayFmt = new Intl.DateTimeFormat([], { month: "short", day: "numeric" });
const dayYearFmt = new Intl.DateTimeFormat([], { month: "short", day: "numeric", year: "numeric" });
const fullFmt = new Intl.DateTimeFormat([], { dateStyle: "medium", timeStyle: "medium", hour12: false });
export const clock = (iso: string | number | Date) => { const d = new Date(iso); return Number.isNaN(+d) ? "" : clockFmt.format(d); };
// "14:05" for today, "Nov 27 14:05" for other days (plus the year when it isn't this year).
export const stamp = (iso: string | number | Date, now: Date = new Date()) => {
  const d = new Date(iso);
  if (Number.isNaN(+d)) return "";
  if (d.toDateString() === now.toDateString()) return clockFmt.format(d);
  return `${(d.getFullYear() !== now.getFullYear() ? dayYearFmt : dayFmt).format(d)} ${clockFmt.format(d)}`;
};
// Full local date and time with seconds, for tooltips.
export const fullStamp = (iso: string | number | Date) => { const d = new Date(iso); return Number.isNaN(+d) ? "" : fullFmt.format(d); };
