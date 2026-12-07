// Controller connecting Weft dashboard, website layers, and the dedicated Playground Studio canvas.
import { api, toast, uploadAsset } from "../editor/core.ts";
import { ed } from "../editor/state.ts";
import { render } from "../editor/render.ts";
import { playground } from "./engine.ts";
import { CANVAS_PRESETS, type CanvasPreset } from "./types.ts";

export type PlaygroundTargetLayer = {
  nodeId: string;
  parentId: string;
  name: string;
  width: number;
  height: number;
};

type Listener = () => void;

class PlaygroundSession {
  active = false;
  targetLayer: PlaygroundTargetLayer | null = null;
  private listeners = new Set<Listener>();

  onChange(fn: Listener): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  private emit() {
    for (const fn of this.listeners) fn();
  }

  openPreset(presetId = "mona-lisa") {
    const preset: CanvasPreset = CANVAS_PRESETS.find((p) => p.id === presetId) || CANVAS_PRESETS[0];
    this.targetLayer = null;
    playground.initPreset(preset);
    this.active = true;
    this.emit();
  }

  async openStored(illustrationId: string): Promise<boolean> {
    this.targetLayer = null;
    const ok = await playground.loadFromStore(illustrationId);
    if (!ok) {
      toast("Could not open illustration");
      return false;
    }
    this.active = true;
    this.emit();
    return true;
  }

  async openForWebsiteLayer(target: PlaygroundTargetLayer, existingSrc?: string) {
    this.targetLayer = target;
    playground.initPreset({
      id: "layer-paint",
      label: target.name || "Paint Layer",
      width: Math.max(64, Math.min(4096, Math.round(target.width || 800))),
      height: Math.max(64, Math.min(4096, Math.round(target.height || 800))),
      bg: "transparent",
      grain: "none",
    });
    playground.name = target.name || "Painted Layer";
    if (existingSrc) {
      const layer = playground.activeLayer();
      if (layer?.canvas) {
        await new Promise<void>((resolve) => {
          const img = new Image();
          img.crossOrigin = "anonymous";
          img.onload = () => {
            layer.canvas!.getContext("2d")?.drawImage(img, 0, 0, playground.width, playground.height);
            resolve();
          };
          img.onerror = () => resolve();
          img.src = existingSrc;
        });
        playground.composite();
      }
    }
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
    const dataUrl = playground.exportCompositeDataUrl();
    const blob = await (await fetch(dataUrl)).blob();
    const uploaded = await uploadAsset(blob, `${playground.name || "painting"}.png`);
    if (!uploaded?.url) return false;
    const target = this.targetLayer;
    if (target.nodeId && ed.S?.nodes[target.nodeId]) {
      await api("PATCH", `/api/nodes/${encodeURIComponent(target.nodeId)}`, {
        name: playground.name || target.name,
        attrs: { src: uploaded.url, "data-paint": "1", alt: playground.name || target.name },
      });
    } else if (target.parentId) {
      await api("POST", "/api/nodes", {
        parentId: target.parentId,
        tag: "img",
        name: playground.name || "Painted Layer",
        attrs: { src: uploaded.url, "data-paint": "1", alt: playground.name || "Painted Layer" },
        styles: { width: playground.width, height: playground.height, objectFit: "contain" },
      });
    }
    render();
    toast("Applied painting to website layer");
    this.close();
    return true;
  }
}

export const playgroundSession = new PlaygroundSession();
