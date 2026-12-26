// What agents used: sums, the bars of the days, and how numbers are said.
import type { Used } from "./agentTypes.ts";

/** What was used on a day, with one agent and model in one project. told: turns of which the agent told the tokens. */
export interface Usage { day: string; project: number; name: string; agent: string; model: string; turns: number; ms: number; waited: number; told: number; total: number; input: number; output: number; read: number; written: number; cost: number; currency: string }
export type Measure = "turns" | "ms" | "total" | "cost";
export interface Sum { turns: number; ms: number; told: number; total: number; input: number; output: number; read: number; written: number; costs: Record<string, number> }

export function sum(list: Usage[]): Sum {
  const s: Sum = { turns: 0, ms: 0, told: 0, total: 0, input: 0, output: 0, read: 0, written: 0, costs: {} };
  for (const u of list) {
    for (const k of ["turns", "ms", "told", "total", "input", "output", "read", "written"] as const) s[k] += u[k];
    if (u.cost > 0) s.costs[u.currency] = (s.costs[u.currency] ?? 0) + u.cost;
  }
  return s;
}

/** The list in groups, the one with the most work first. */
export function groups(list: Usage[], by: (u: Usage) => string): [string, Sum][] {
  const all = new Map<string, Usage[]>();
  for (const u of list) all.set(by(u), [...(all.get(by(u)) ?? []), u]);
  return [...all].map(([k, l]) => [k, sum(l)] as [string, Sum]).sort((a, b) => b[1].ms - a[1].ms);
}

/** A day as weft's core writes it. */
export const dayOf = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;

export interface Slot { key: string; name: string; short: string }
/** The days until today, or the months of a year. */
export function slots(range: 7 | 30 | 365, today: Date): Slot[] {
  const say = (d: Date, how: Intl.DateTimeFormatOptions) => d.toLocaleDateString("en-GB", how);
  const out: Slot[] = [];
  if (range === 365) for (let i = 11; i >= 0; i--) {
    const d = new Date(today.getFullYear(), today.getMonth() - i, 1);
    out.push({ key: dayOf(d).slice(0, 7), name: say(d, { month: "long", year: "numeric" }), short: say(d, { month: "short" }) });
  } else for (let i = range - 1; i >= 0; i--) {
    const d = new Date(today.getFullYear(), today.getMonth(), today.getDate() - i);
    out.push({ key: dayOf(d), name: say(d, { weekday: "short", day: "numeric", month: "short" }), short: range === 7 ? say(d, { weekday: "short" }) : i % 7 === 0 ? say(d, { day: "numeric", month: "short" }) : "" });
  }
  return out;
}

export function took(ms: number): string {
  if (ms < 60_000) return `${ms < 9_950 ? Number((Math.max(ms, ms > 0 ? 100 : 0) / 1000).toFixed(1)) : Math.min(59, Math.round(ms / 1000))} s`;
  const s = Math.round(ms / 1000);
  return s < 3600 ? `${Math.floor(s / 60)} min${s % 60 ? ` ${s % 60} s` : ""}` : `${Math.floor(s / 3600)} h${Math.floor((s % 3600) / 60) ? ` ${Math.floor((s % 3600) / 60)} min` : ""}`;
}

const compact = new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 1 });
export const many = (n: number) => compact.format(n);

export function money(amount: number, currency: string): string {
  const digits = amount > 0 && amount < 0.1 ? 4 : 2;
  try {
    return new Intl.NumberFormat("en", { style: "currency", currency, minimumFractionDigits: 2, maximumFractionDigits: digits }).format(amount);
  } catch { return `${amount.toFixed(digits)} ${currency}`.trim(); }
}
export const costs = (c: Record<string, number>) => Object.entries(c).map(([currency, n]) => money(n, currency)).join(" and ");

/** The kinds of tokens that there are: "1K in, 200 out, 5K from the cache". */
export const kinds = (u: Pick<Used, "input" | "output" | "read" | "written">) => [`${many(u.input)} in`, `${many(u.output)} out`, u.read && `${many(u.read)} from the cache`, u.written && `${many(u.written)} to the cache`].filter(Boolean).join(", ");
