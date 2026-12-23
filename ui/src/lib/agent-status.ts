// The words for what connected agents are doing, shared by the editor's footer chip and the dashboard's profile line.
type Working = { name: string, mode?: string };

/** `active` are the agents at work now; `nodes` counts layers being edited when no agent is named. */
export function agentStatusText(active: Working[], nodes = 0, enabled = true): string {
  if (!enabled) return "Agent access off";
  if (active.length > 1) return `${active.length} agents working`;
  if (active.length === 1) {
    const { name, mode } = active[0];
    // Without a mode all we know is that it called recently, which may have been only to read.
    return `${name || "Agent"} is ${mode === "look" ? "looking" : mode ? "editing" : "active"}`;
  }
  return nodes ? "Agent is editing" : "Ready for agents";
}
