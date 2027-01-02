// What an agent says that a command is for, "Count the files", told as it runs and once it has: "Counting the files", "Counted the files".
const odd: Record<string, [does: string, did: string]> = {
  run: ["running", "ran"], read: ["reading", "read"], write: ["writing", "wrote"], find: ["finding", "found"], get: ["getting", "got"], set: ["setting", "set"], put: ["putting", "put"],
  make: ["making", "made"], take: ["taking", "took"], build: ["building", "built"], rebuild: ["rebuilding", "rebuilt"], see: ["seeing", "saw"], send: ["sending", "sent"], cut: ["cutting", "cut"],
  show: ["showing", "showed"], begin: ["beginning", "began"], rerun: ["rerunning", "reran"], rewrite: ["rewriting", "rewrote"], undo: ["undoing", "undid"], split: ["splitting", "split"],
  bring: ["bringing", "brought"], keep: ["keeping", "kept"], give: ["giving", "gave"], go: ["going", "went"], reset: ["resetting", "reset"], draw: ["drawing", "drew"], spin: ["spinning", "spun"],
};
const twice = new Set("stop commit tag grep scan plan drop map trim skip strip swap submit ship zip unzip".split(" ")); // the last letter doubles
const plain = new Set(("add analyze apply ask assemble attach back bump call capture change check clean clear clone close collect compare compile compress compute confirm configure connect convert copy count crawl create debug define delete deploy describe detect determine diff " +
  "discover display download dump edit enable ensure examine execute explore export extract fetch fill filter fix force format gather generate group import increase index initialize insert inspect install investigate join kill launch lint list load locate log look measure " +
  "merge migrate monitor move open order parse patch peek perform pick poll preview print probe profile publish pull push query record refactor reinstall release reload remove rename render replace report request resolve restart restore retry return revert review " +
  "save search select serve simulate sort square stage start stash summarize switch sync tail test time touch trace try turn type typecheck uninstall unpack update upgrade upload use validate verify view wait warm watch").split(" "));

function told(verb: string, how: 0 | 1): string {
  const w = verb.toLowerCase();
  let out = odd[w]?.[how];
  if (!out && twice.has(w)) out = w + w.at(-1) + ["ing", "ed"][how];
  else if (!out && plain.has(w)) out = how === 0 ? (/[^eoy]e$/.test(w) ? w.slice(0, -1) : w) + "ing" : /e$/.test(w) ? `${w}d` : /[^aeiou]y$/.test(w) ? `${w.slice(0, -1)}ied` : `${w}ed`;
  if (!out) return verb;
  return /^[A-Z]/.test(verb) ? out[0].toUpperCase() + out.slice(1) : out;
}

/** how: as it runs, or once it has. Words that begin with no known verb stay as they are; so does a later word that could be a noun. */
export function tense(s: string, how: "does" | "did"): string {
  const n = how === "does" ? 0 : 1;
  return s.replace(/^[A-Za-z]+(?![\w'-])/, (w) => told(w, n))
    .replace(/(, (?:and |then )?| and (?:then )?| then )([a-z]+)(?= (?:the|a|an|it|its|them|their|all|each|every|again|at|for|whether|if|that|what|which|how)\b)/g, (all, before: string, w: string) => before + told(w, n));
}
