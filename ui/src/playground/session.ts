// Controller connecting Weft dashboard, website layers, and the Pure Vector (=svg) Playground Studio.
import { api, toast } from "../editor/core.ts";
import { ed } from "../editor/state.ts";
import { render } from "../editor/render.ts";
import { store } from "../lib/storage.ts";
import { playground } from "./engine.ts";
import { VECTOR_CANVAS_KITS } from "./types.ts";

export type PlaygroundTargetLayer = {
  nodeId: string;
  parentId: string;
  name: string;
  width: number;
  height: number;
};

export type PlaygroundAgentActivity = {
  agentId: string;
  agentName: string;
  agentColor: string;
  illustrationId: string;
  illustrationName: string;
  tool: string;
  action: string;
  nodeIds: string[];
  at: number;
};

type Listener = () => void;

class PlaygroundSession {
  active = false;
  loading = false;
  targetLayer: PlaygroundTargetLayer | null = null;
  followAgent = store.get("weft:pg-follow-agent") === "1";
  agentActivity: PlaygroundAgentActivity | null = null;
  touchedNodeIds: string[] = [];
  private listeners = new Set<Listener>();
  private viewportSizeProvider: (() => { width: number; height: number } | null) | null = null;
  private clearTouchTimer: ReturnType<typeof setTimeout> | undefined;
  private clearAgentTimer: ReturnType<typeof setTimeout> | undefined;

  onChange(fn: Listener): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  registerViewportProvider(fn: (() => { width: number; height: number } | null) | null) {
    this.viewportSizeProvider = fn;
  }

  private emit() {
    for (const fn of this.listeners) fn();
  }

  setFollowAgent(on: boolean, notify = false) {
    this.followAgent = Boolean(on);
    store.set("weft:pg-follow-agent", this.followAgent ? "1" : "0");
    if (notify) {
      toast(this.followAgent ? "Following agent in Vector Studio · Esc to stop" : "Stopped following agent");
    }
    if (this.followAgent && this.agentActivity?.illustrationId) {
      const targetId = this.agentActivity.illustrationId;
      if (!this.active) {
        void this.openStored(targetId);
      } else if (playground.id !== targetId) {
        void this.followToIllustration(targetId, this.agentActivity.nodeIds, false);
      } else {
        this.focusTouchedNodes(this.agentActivity.nodeIds);
      }
    }
    this.emit();
  }

  private focusTouchedNodes(nodeIds: string[]) {
    if (!this.followAgent || !nodeIds.length || !playground.artStruct) return;
    const all = [...(playground.artStruct.layout.groups || []), ...(playground.artStruct.layout.actors || [])];
    const target = all.find((n) => nodeIds.includes(n.id));
    if (!target) return;
    const vp = this.viewportSizeProvider?.();
    if (vp) playground.focusNormalizedBounds(target.bounds, vp.width, vp.height);
  }

  private async followToIllustration(id: string, nodeIds: string[], preserveViewport: boolean) {
    const ok = await playground.loadFromStore(id, { preserveViewMode: preserveViewport, preserveViewport });
    if (ok && nodeIds.length) {
      this.focusTouchedNodes(nodeIds);
    }
  }

  async handleIllustrationEvent(raw: Record<string, unknown>) {
    const id = typeof raw.id === "string" ? raw.id : "";
    const name = typeof raw.name === "string" ? raw.name : "";
    const action = typeof raw.action === "string" ? raw.action : "";
    const source = typeof raw.source === "string" ? raw.source : "";
    const tool = typeof raw.tool === "string" ? raw.tool : "art_struct";
    const rev = typeof raw.rev === "number" ? raw.rev : 0;
    const nodeIds = Array.isArray(raw.nodeIds) ? raw.nodeIds.filter((v): v is string => typeof v === "string") : [];

    if (source === "agent" && id) {
      const agentName = typeof raw.agentName === "string" && raw.agentName ? raw.agentName : "Agent";
      const agentColor = typeof raw.agentColor === "string" && raw.agentColor ? raw.agentColor : "#7c3aed";
      this.agentActivity = {
        agentId: typeof raw.agentId === "string" ? raw.agentId : "default",
        agentName,
        agentColor,
        illustrationId: id,
        illustrationName: name || id,
        tool,
        action,
        nodeIds,
        at: Date.now(),
      };
      this.touchedNodeIds = nodeIds;
      clearTimeout(this.clearTouchTimer);
      clearTimeout(this.clearAgentTimer);
      if (nodeIds.length) {
        this.clearTouchTimer = setTimeout(() => {
          this.touchedNodeIds = [];
          this.emit();
        }, 4200);
      }
      this.clearAgentTimer = setTimeout(() => {
        if (this.agentActivity && Date.now() - this.agentActivity.at >= 44000) {
          this.agentActivity = null;
          this.emit();
        }
      }, 45000);
      this.emit();
    }

    if (!id) return;

    if (this.followAgent && source === "agent") {
      if (!this.active && action !== "inspect") {
        await this.openStored(id);
        this.focusTouchedNodes(nodeIds);
        return;
      }
      if (this.active && playground.id !== id) {
        toast(`Following ${this.agentActivity?.agentName || "Agent"} → "${name || id}"`, { agent: true });
        await this.followToIllustration(id, nodeIds, false);
        return;
      }
      if (this.active && playground.id === id) {
        if (action !== "inspect") {
          await this.followToIllustration(id, nodeIds, true);
        } else {
          this.focusTouchedNodes(nodeIds);
        }
        return;
      }
    }

    if (this.active && playground.id === id && !playground.saving && action !== "inspect") {
      if (source === "agent" || !playground.artStruct || (rev && rev !== playground.artStruct.rev)) {
        await playground.loadFromStore(id, { preserveViewMode: true, preserveViewport: true });
      }
    }
  }

  openBlank(kitId = "editorial-portrait") {
    this.targetLayer = null;
    const kit = VECTOR_CANVAS_KITS.find((k) => k.id === kitId) || VECTOR_CANVAS_KITS[0];
    playground.initBlank(kit.id);
    this.active = true;
    this.emit();
  }

  async openStored(illustrationId: string): Promise<boolean> {
    this.targetLayer = null;
    this.loading = true;
    this.emit();
    try {
      const ok = await playground.loadFromStore(illustrationId);
      if (!ok) {
        toast("Could not open illustration");
        return false;
      }
      this.active = true;
      return true;
    } catch (err) {
      toast(err instanceof Error ? err.message : "Could not open illustration");
      return false;
    } finally {
      this.loading = false;
      this.emit();
    }
  }

  async openForWebsiteLayer(target: PlaygroundTargetLayer) {
    this.targetLayer = target;
    playground.initBlank("spot");
    playground.width = Math.max(64, Math.min(4096, Math.round(target.width || 600)));
    playground.height = Math.max(64, Math.min(4096, Math.round(target.height || 600)));
    playground.bg = "transparent";
    playground.name = target.name || "Vector Illustration";
    this.active = true;
    this.emit();
  }

  close() {
    this.active = false;
    this.targetLayer = null;
    this.emit();
  }

  async applyToWebsiteLayer(): Promise<boolean> {
    if (!this.targetLayer) return false;
    const saved = await playground.saveToStore();
    if (!saved?.id) return false;
    await api("POST", `/api/illustrations/${encodeURIComponent(saved.id)}/insert`, {
      projectId: ed.S?.id,
      parentId: this.targetLayer.parentId || ed.S?.rootId,
      maxWidth: this.targetLayer.width || playground.width,
    });
    render();
    toast("Inserted SVG illustration into website");
    this.close();
    return true;
  }
}

export const playgroundSession = new PlaygroundSession();
