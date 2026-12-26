/**
 * The keys of a menu (a Svelte action), the same everywhere: it opens with the keyboard in it, arrows go through it, and
 * Escape gives the keyboard back to the button that opened it. It closes when the keyboard goes somewhere else.
 */
export function menuKeys(node: HTMLElement, close: () => void) {
  const opener = document.activeElement as HTMLElement | null;
  const all = (what: string) => [...node.querySelectorAll<HTMLElement>(what)].filter((e) => !e.matches(":disabled"));
  const rows = "button.item, .pick, .choose";
  (node.querySelector<HTMLElement>(".on .pick") ?? all(rows)[0])?.focus({ preventScroll: true });
  const key = (e: KeyboardEvent) => {
    const here = document.activeElement as HTMLElement;
    const step = { ArrowDown: 1, ArrowUp: -1, ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (e.key === "Escape") {
      close();
      opener?.focus();
    } else if (step) {
      // Up and down from row to row, left and right also to what is beside a row.
      const row = here.closest(".item")?.querySelector<HTMLElement>(rows) ?? here;
      const list = /Up|Down/.test(e.key) ? all(rows) : all("button");
      list[(list.indexOf(/Up|Down/.test(e.key) ? row : here) + step + list.length) % list.length]?.focus();
    } else if (e.key === "Home") all(rows)[0]?.focus();
    else if (e.key === "End") all(rows).at(-1)?.focus();
    else return;
    e.preventDefault();
    e.stopPropagation();
  };
  const out = (e: FocusEvent) => { const to = e.relatedTarget as Node | null; if (to && to !== opener && !node.contains(to)) close(); };
  node.addEventListener("keydown", key);
  node.addEventListener("focusout", out);
}
