<script lang="ts">
  // The dashboard sidebar's footer (#dash-me): who you are and whether agents can connect, with the way into
  // Settings. Replaces the old workspace and MCP cards.
  import { weft } from "../../lib/bridge.svelte.ts";
  import { userInitials, userName } from "../../lib/profile.ts";

  let name = $state(userName());
  let initials = $state(userInitials());
  let mcpOn = $state<boolean | null>(null);

  async function loadMcp() {
    try {
      const res = await fetch("/api/mcp", { headers: { accept: "application/json" } });
      if (res.ok) mcpOn = Boolean((await res.json()).enabled);
    } catch {
      // Offline: keep what we had.
    }
  }

  weft.events.addEventListener("profile", () => { name = userName(); initials = userInitials(); });
  weft.events.addEventListener("mcp-access", loadMcp);
  weft.events.addEventListener("dashboard", () => { if (mcpOn === null) void loadMcp(); });
  void loadMcp();
</script>

<button type="button" class="dash-me-btn" id="dash-profile" title="Profile settings" onclick={() => weft.openSettings(true, "profile")}>
  <span class="dash-me-av" aria-hidden="true">{initials}</span>
  <span class="dash-me-txt">
    <span class="dash-me-nm" class:unset={!name}>{name || "Add your name"}</span>
    <span class="dash-me-sub"><i class:off={mcpOn === false}></i>{mcpOn === false ? "Agent access off" : "MCP connected"}</span>
  </span>
</button>
<button type="button" class="dash-me-gear" id="dash-settings" title="Settings (Ctrl+,)" aria-label="Settings" onclick={() => weft.openSettings(true, mcpOn === false ? "mcp" : undefined)}>
  <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="8" cy="8" r="2.1" stroke="currentColor" stroke-width="1.4"/><path d="M6.9 1.9h2.2l.35 1.6 1.2.7 1.55-.5 1.1 1.9-1.2 1.1v1.4l1.2 1.1-1.1 1.9-1.55-.5-1.2.7-.35 1.6H6.9l-.35-1.6-1.2-.7-1.55.5-1.1-1.9 1.2-1.1V7.3l-1.2-1.1 1.1-1.9 1.55.5 1.2-.7.35-1.6z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/></svg>
</button>
