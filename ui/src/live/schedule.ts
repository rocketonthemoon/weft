// When a scheduled task runs, in words.
import type { Schedule } from "./agentTypes.ts";
import { clock } from "./usage.ts";

export const days = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const two = (n: number) => String(n).padStart(2, "0");
/** "09:05" as the person's system writes it. */
const said = (at: string, as?: string) => clock(new Date(2000, 0, 1, Number(at.slice(0, 2)), Number(at.slice(3))), as);
export const dateOf = (d: Date) => `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;

export function often(x: Pick<Schedule, "every" | "at" | "day" | "date" | "cron">, as?: string): string {
  if (x.every === "cron") return `Cron: ${x.cron?.trim() || "(not set)"}`;
  const at = said(x.at, as);
  if (x.every === "hour") return x.at.slice(3) === "00" ? "Every hour, on the hour" : `Every hour, at ${Number(x.at.slice(3))} minutes past`;
  if (x.every === "day") return `Every day at ${at}`;
  if (x.every === "weekdays") return `Monday to Friday at ${at}`;
  if (x.every === "week") return `Every ${days[x.day]} at ${at}`;
  const d = new Date(`${x.date}T00:00`);
  return `Once, on ${d.toLocaleDateString("en-GB", { day: "numeric", month: "long", year: "numeric" })} at ${at}`;
}

/** "today at 09:00", "on Monday at 09:00", "on 3 March at 09:00" */
export function moment(ms: number, now = new Date(), as?: string): string {
  const d = new Date(ms);
  const midnight = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const away = Math.round((midnight(d) - midnight(now)) / 86_400_000);
  const day = away === 0 ? "today" : away === 1 ? "tomorrow" : away === -1 ? "yesterday" : Math.abs(away) < 7 ? `on ${days[d.getDay()]}` : `on ${d.toLocaleDateString("en-GB", { day: "numeric", month: "long" })}`;
  return `${day} at ${clock(d, as)}`;
}

/** A new one: tomorrow morning is a good guess, whatever the time is now. */
export function begun(text: string, agent: string, now = new Date()): Schedule {
  const next = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
  return { id: 0, text, agent, every: "weekdays", at: "09:00", day: 1, date: dateOf(next), on: true, last: 0, runs: [] };
}
