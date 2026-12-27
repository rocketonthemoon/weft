// How time, tokens and what is left of a plan are said.
import type { Meter, Pool, Used } from "./agentTypes.ts";

export function took(ms: number): string {
  if (ms < 60_000) return `${ms < 9_950 ? Number((Math.max(ms, ms > 0 ? 100 : 0) / 1000).toFixed(1)) : Math.min(59, Math.round(ms / 1000))} s`;
  const s = Math.round(ms / 1000);
  return s < 3600 ? `${Math.floor(s / 60)} min${s % 60 ? ` ${s % 60} s` : ""}` : `${Math.floor(s / 3600)} h${Math.floor((s % 3600) / 60) ? ` ${Math.floor((s % 3600) / 60)} min` : ""}`;
}

const compact = new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 1 });
export const many = (n: number) => compact.format(n);

/** The kinds of tokens that there are: "1K in, 200 out, 5K from the cache". */
export const kinds = (u: Pick<Used, "input" | "output" | "read" | "written">) => [`${many(u.input)} in`, `${many(u.output)} out`, u.read && `${many(u.read)} from the cache`, u.written && `${many(u.written)} to the cache`].filter(Boolean).join(", ");

function amount(n: number, unit = ""): string {
  if (/^[A-Z]{3}$/.test(unit)) try { return new Intl.NumberFormat("en", { style: "currency", currency: unit }).format(n); } catch { /* no currency */ }
  return `${n.toLocaleString("en", { maximumFractionDigits: 2 })} ${unit}`.trim();
}

/** What the provider told of a measure, and nothing that it did not tell. */
export function left(m: Meter): string {
  if (m.used !== undefined && m.limit !== undefined) return `${amount(m.used, m.unit)} of ${amount(m.limit, m.unit)}`;
  if (m.usedPercent !== undefined) return `${Math.round(m.usedPercent)}% used`;
  if (m.remaining !== undefined) return `${amount(m.remaining, m.unit)} left`;
  if (m.used !== undefined) return `${amount(m.used, m.unit)} used`;
  return m.status === "exceeded" ? "Reached" : m.limit !== undefined ? `Limit ${amount(m.limit, m.unit)}` : "";
}

export const stands = (p: Pool) => (p.state === "exhausted" ? "Used up" : p.state === "unavailable" ? "Not available" : "");

/** The time as the person's system writes it. */
export const clock = (d: Date, as?: string) => d.toLocaleTimeString(as, { hour: "numeric", minute: "2-digit" });

/** "Resets 18:00", with the day if it is not today. */
export function resets(at: string | undefined, now = new Date(), as?: string): string {
  const d = new Date(at ?? "");
  if (Number.isNaN(d.getTime()) || d <= now) return "";
  const time = clock(d, as);
  if (d.toDateString() === now.toDateString()) return `Resets at ${time}`;
  const far = d.getTime() - now.getTime() > 6 * 86_400_000;
  return `Resets ${d.toLocaleDateString(as ?? "en", far ? { day: "numeric", month: "long" } : { weekday: "long" })}, ${time}`;
}
