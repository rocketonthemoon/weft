// Extracts persistent artifacts, plans, and reports from a thread's entries without changing core schemas.
import type { Entry } from "./agentTypes.ts";
import { fileLink, markdown } from "./markdown.ts";
import { gives } from "./steps.ts";

export interface Artifact {
  id: string;
  title: string;
  kind: "plan" | "report" | "markdown" | "design";
  body: string;
  path?: string; // of a design: its file
  entryId: number;
  requestFeedback: boolean;
  /** Set when a later user message exists or the person clicked Proceed/Revise. */
  superseded: boolean;
}

const FEEDBACK_RE = /\b(?:RequestFeedback\s*:\s*true|request(?:s|ing)?\s+feedback|ready to proceed|would you like me to (?:proceed|continue|start|apply|implement)|approve this plan|confirm before i|proceed or revise)\b/i;
const PLAN_TITLE_RE = /\b(?:plan|roadmap|proposal|spec|rfc|design|architecture)\b/i;
const REPORT_TITLE_RE = /\b(?:summary|report|walkthrough|review|audit|findings|analysis|results)\b/i;

function headingText(raw: string): string {
  const m = raw.match(/^\s*#{1,3}\s+(.+?)\s*$/m);
  return m ? m[1].replace(/[`*_~]/g, "").trim().slice(0, 80) : "";
}

function classify(title: string, body: string, explicit?: string): Artifact["kind"] {
  if (explicit === "plan" || PLAN_TITLE_RE.test(title) || /\bweft-plan\b/i.test(body)) return "plan";
  if (explicit === "report" || REPORT_TITLE_RE.test(title)) return "report";
  return "markdown";
}

export function parseExplicitBlock(lang: string, raw: string): { title: string; body: string; requestFeedback: boolean; kind?: Artifact["kind"] } | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  if (trimmed.startsWith("{")) {
    try {
      const obj = JSON.parse(trimmed) as Record<string, unknown>;
      const body = typeof obj.body === "string" ? obj.body : typeof obj.content === "string" ? obj.content : typeof obj.markdown === "string" ? obj.markdown : "";
      if (!body.trim()) return null;
      const title = (typeof obj.title === "string" && obj.title.trim()) || headingText(body) || (lang === "weft-plan" ? "Plan" : "Artifact");
      const kind = obj.kind === "plan" || lang === "weft-plan" ? "plan" : obj.kind === "report" ? "report" : "markdown";
      return { title, body: body.trim(), requestFeedback: obj.requestFeedback === true || obj.RequestFeedback === true, kind };
    } catch {
      return null;
    }
  }
  const fm = trimmed.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n([\s\S]*)$/);
  if (fm && fm[1].trim().split(/\r?\n/).every((l) => !l.trim() || /^[a-zA-Z_][a-zA-Z0-9_-]*:\s*/.test(l))) {
    const meta = fm[1];
    const body = fm[2].trim();
    if (!body) return null;
    const title = meta.match(/^title:\s*(.+)$/im)?.[1]?.trim().replace(/^["']|["']$/g, "") || headingText(body) || (lang === "weft-plan" ? "Plan" : "Artifact");
    const rf = /^requestFeedback:\s*true\b/im.test(meta);
    return { title, body, requestFeedback: rf, kind: lang === "weft-plan" ? "plan" : undefined };
  }
  return {
    title: headingText(trimmed) || (lang === "weft-plan" ? "Plan" : "Artifact"),
    body: trimmed,
    requestFeedback: lang === "weft-plan" || FEEDBACK_RE.test(trimmed),
    kind: lang === "weft-plan" ? "plan" : undefined,
  };
}

function findArtifactPath(text: string): string | undefined {
  for (const m of text.matchAll(/\[[^\]]+\]\((file:\/\/[^)\s]+)\)/g)) {
    const fl = fileLink(m[1]);
    if (fl && /\.(?:md|markdown)$/i.test(fl.path)) return fl.path;
  }
  return undefined;
}

/** Scans thread entries for explicit artifact/plan blocks, substantial structured markdown documents, or referenced markdown artifact files. */
export function extractArtifacts(entries: Entry[]): Artifact[] {
  const out: Artifact[] = [];
  const lastUserIdx = entries.findLastIndex((e) => e.type === "user");

  entries.forEach((e, idx) => {
    const superseded = idx < lastUserIdx;
    if (e.type === "text" && e.text) {
      const blocks = markdown(e.text);
      const explicit = blocks.filter((b) => b.kind === "code" && /^(?:weft-artifact|weft-plan|artifact)$/i.test(b.lang));
      if (explicit.length) {
        explicit.forEach((b, bi) => {
          if (b.kind !== "code") return;
          const parsed = parseExplicitBlock(b.lang.toLowerCase(), b.text);
          if (!parsed) return;
          out.push({
            id: `e${e.id}-b${bi}`,
            title: parsed.title,
            kind: parsed.kind ?? classify(parsed.title, parsed.body),
            body: parsed.body,
            path: findArtifactPath(e.text ?? ""),
            entryId: e.id,
            requestFeedback: parsed.requestFeedback,
            superseded,
          });
        });
        return;
      }

      const refPath = findArtifactPath(e.text);
      const headings = blocks.filter((b) => b.kind === "heading").length;
      const hasRich = blocks.some((b) => b.kind === "alert" || b.kind === "carousel" || (b.kind === "code" && b.lang.toLowerCase() === "mermaid"));
      const hasTableOrList = blocks.filter((b) => b.kind === "table" || b.kind === "list").length;
      const isDocument = e.text.trim().length >= 160 && ((headings >= 2 && (hasTableOrList >= 1 || hasRich)) || (headings >= 1 && (hasRich || refPath !== undefined)));
      if (isDocument || (refPath && /(?:plan|artifact|report|walkthrough|summary|spec)/i.test(refPath))) {
        const title = headingText(e.text) || (refPath ? /[\\/]plans?[\\/][^\\/]+$/i.test(refPath) ? "Plan" : refPath.split(/[\\/]/).at(-1)!.replace(/\.md$/i, "") : "Document");
        const kind = classify(title, e.text);
        out.push({
          id: `e${e.id}`,
          title,
          kind,
          body: e.text.trim(),
          path: refPath,
          entryId: e.id,
          requestFeedback: FEEDBACK_RE.test(e.text),
          superseded,
        });
      }
      return;
    }

    const drawn = gives(e.tool);
    if (drawn) {
      // Given again after a change, it is the same one.
      const at = out.findIndex((a) => a.kind === "design" && a.path === drawn);
      if (at >= 0) out.splice(at, 1);
      out.push({ id: `d${drawn}`, title: drawn.split("/").at(-1)!.replace(/\.weft$/i, ""), kind: "design", body: "", path: drawn, entryId: e.id, requestFeedback: false, superseded });
      return;
    }

    if (e.tool?.files?.length) {
      const md = e.tool.files.find((f) => /(?:^|\/)(?:artifacts?|brain|plans?)\/.*\.md$/i.test(f.path.replaceAll("\\", "/")));
      if (md && !out.some((a) => a.path === md.path)) {
        const norm = md.path.replaceAll("\\", "/");
        const name = norm.split("/").at(-1)!;
        const base = name.replace(/\.md$/i, "");
        const urlPath = encodeURI(norm.startsWith("/") ? norm : `/${norm}`).replace(/\(/g, "%28").replace(/\)/g, "%29");
        out.push({
          id: `t${e.id}`,
          title: base,
          kind: classify(base, ""),
          body: `Referenced artifact: [${name}](file://${urlPath})`,
          path: md.path,
          entryId: e.id,
          requestFeedback: false,
          superseded,
        });
      }
    }
  });

  return out;
}
