<script lang="ts">
  // The dashboard sidebar's footer (#dash-me): displays your name and whether agents may connect or are working;
  // only the Settings gear button (#dash-settings) opens the Settings tab.
  import { weft } from "../../lib/bridge.svelte.ts";
  import { agentStatusText } from "../../lib/agent-status.ts";
  import { userInitials, userName } from "../../lib/profile.ts";

  let name = $state(userName());
  let initials = $state(userInitials());
  let mcpOn = $state<boolean | null>(null);
  let working = $state<{ name: string }[]>([]);
  const RECENT_MS = 60_000; // an agent that called within the last minute counts as working

  async function loadMcp() {
    try {
      const res = await fetch("/api/mcp", { headers: { accept: "application/json" } });
      if (!res.ok) return;
      const status = await res.json();
      mcpOn = Boolean(status.enabled);
      working = (status.agents || []).filter((a: { seenAt?: number }) => Date.now() - (a.seenAt || 0) < RECENT_MS);
    } catch {
      // Offline: keep what we had.
    }
  }

  weft.events.addEventListener("profile", () => {
    name = userName();
    initials = userInitials();
  });
  weft.events.addEventListener("mcp-access", loadMcp);
  weft.events.addEventListener("dashboard", loadMcp);
  setInterval(() => { if (!document.hidden && !document.getElementById("dashboard")?.hidden) void loadMcp(); }, 15_000);
  void loadMcp();
</script>

<div class="dash-me-btn dash-me-static" id="dash-profile">
  <span class="dash-me-av" aria-hidden="true">{initials}</span>
  <span class="dash-me-txt">
    <span class="dash-me-nm" class:unset={!name}>{name || "Add your name"}</span>
    <span class="dash-me-sub"><i class:off={!mcpOn || !working.length}></i>{agentStatusText(working, 0, mcpOn !== false)}</span>
  </span>
</div>
<button
  type="button"
  class="dash-me-gear"
  id="dash-settings"
  title="Open Settings tab (Ctrl+,)"
  aria-label="Settings"
  onclick={() => weft.openSettings(true, mcpOn === false ? "mcp" : undefined)}
>
  <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/>
    <circle cx="12" cy="12" r="3"/>
  </svg>
</button>

<style>
  .dash-me-static {
    cursor: default;
  }
  .dash-me-static:hover {
    background: none;
  }
</style>
