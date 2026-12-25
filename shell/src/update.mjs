// Says when there is a newer weft. It only looks: the person downloads it, because weft can't replace itself safely
// before its installers are signed.
export const page = "https://github.com/rocketonthemoon/weft/releases/latest";
const list = "https://api.github.com/repos/rocketonthemoon/weft/releases/latest";

const parts = (v) => /^v?(\d{1,6})\.(\d{1,6})\.(\d{1,6})(-[\w.]+)?$/.exec(v);

/** Whether version a comes after b. A test version comes before the version it is for. */
export function after(a, b) {
  const [x, y] = [parts(a), parts(b)];
  if (!x || !y) return false;
  for (const i of [1, 2, 3]) if (x[i] !== y[i]) return Number(x[i]) > Number(y[i]);
  return !x[4] && !!y[4];
}

/** The newer version, or "". No answer is no news. */
export async function newer(current, fetch) {
  try {
    const r = await fetch(list, { credentials: "omit", headers: { Accept: "application/vnd.github+json" }, signal: AbortSignal.timeout(10_000) });
    const tag = r.ok ? (await r.json()).tag_name : "";
    return typeof tag === "string" && after(tag, current) ? tag.replace(/^v/, "") : "";
  } catch {
    return "";
  }
}
