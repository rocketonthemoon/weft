// Gives a picture, a film or another file on to the phone: to another app, or into its own files.
import type { View } from "../live/given.ts";

/** Whether the phone can give files from a page to another app. Only some browsers can, and only over a safe connection. */
export function sharesFiles(): boolean {
  try { return !!navigator.canShare?.({ files: [new File(["x"], "x.png", { type: "image/png" })] }); } catch { return false; }
}

export function keep(v: View) {
  const a = document.createElement("a");
  a.href = v.save!;
  a.download = v.file ?? "";
  a.click();
}

let had: { url: string; file: File } | undefined;
/** The phone allows this only for a moment after one has pressed. If the file took longer to come, it is kept for the next press. */
export async function shareFile(v: View): Promise<"" | "again"> {
  if (had?.url !== v.save) {
    const r = await fetch(v.save!);
    if (!r.ok) throw new Error((await r.json().catch(() => null))?.error ?? "The file could not be read.");
    const b = await r.blob();
    had = { url: v.save!, file: new File([b], /\.[a-z\d]+$/i.test(v.file ?? "") ? v.file! : `${v.file ?? "file"}.${b.type.split("/")[1] || "bin"}`, { type: b.type }) };
  }
  const { file } = had!;
  if (!navigator.canShare({ files: [file] })) { keep(v); return ""; }
  try {
    await navigator.share({ files: [file] });
    had = undefined;
  } catch (e) {
    if ((e as Error).name === "NotAllowedError") return "again";
    if ((e as Error).name !== "AbortError") throw new Error("It could not be shared. Download it instead.");
  }
  return "";
}
