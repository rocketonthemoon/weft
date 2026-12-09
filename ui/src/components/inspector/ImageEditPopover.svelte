<script lang="ts">
  // Anchored image editing popover shared by image Fills (backgroundImage) and <img> layers:
  // Fit/Mode (Fill, Contain, Tile, Stretch), 3x3 focal-point alignment grid, Aspect presets
  // (Original, 1:1, 4:3, 16:9), URL input + Fetch to asset, and file upload/replace.
  import { tick } from "svelte";
  import { weft } from "../../lib/bridge.svelte.ts";

  type FitMode = "cover" | "contain" | "repeat" | "stretch";

  let {
    anchorEl,
    mode,
    url,
    naturalSize = null,
    fit = "cover",
    position = "center center",
    aspectRatio = "",
    uploading = false,
    onUrlChange,
    onUploadFile,
    onFetchUrl,
    onChangeStyle,
    onclose,
  }: {
    anchorEl: HTMLElement | null;
    mode: "bg" | "img";
    url: string;
    naturalSize?: { w: number; h: number } | null;
    fit?: string;
    position?: string;
    aspectRatio?: string;
    uploading?: boolean;
    onUrlChange: (nextUrl: string) => void;
    onUploadFile: (file: File | undefined) => void;
    onFetchUrl?: () => void;
    onChangeStyle: (patch: Record<string, string | null>) => void;
    onclose: () => void;
  } = $props();

  let popEl = $state<HTMLDivElement | null>(null);
  let pos = $state<{ top: number; left: number }>({ top: 140, left: 820 });
  let draftUrl = $state("");

  $effect(() => {
    draftUrl = url;
  });

  const normalizedFit = $derived.by<FitMode>(() => {
    const f = fit.trim().toLowerCase();
    if (f === "contain") return "contain";
    if (f === "repeat" || f === "none" || f === "auto") return "repeat";
    if (f === "100% 100%" || f === "fill") return "stretch";
    return "cover";
  });

  const focalPoints = [
    ["left top", "Top left"],
    ["center top", "Top center"],
    ["right top", "Top right"],
    ["left center", "Center left"],
    ["center center", "Center"],
    ["right center", "Center right"],
    ["left bottom", "Bottom left"],
    ["center bottom", "Bottom center"],
    ["right bottom", "Bottom right"],
  ] as const;

  const normPos = $derived.by(() => {
    const p = (position || "center center").trim().toLowerCase();
    if (p === "center") return "center center";
    if (p === "top") return "center top";
    if (p === "bottom") return "center bottom";
    if (p === "left") return "left center";
    if (p === "right") return "right center";
    return p;
  });

  const aspects = [
    ["", "Original"],
    ["1 / 1", "1:1"],
    ["4 / 3", "4:3"],
    ["16 / 9", "16:9"],
  ] as const;

  function applyFit(next: FitMode) {
    if (mode === "bg") {
      if (next === "cover") onChangeStyle({ backgroundSize: "cover", backgroundRepeat: null });
      else if (next === "contain") onChangeStyle({ backgroundSize: "contain", backgroundRepeat: "no-repeat" });
      else if (next === "repeat") onChangeStyle({ backgroundSize: "auto", backgroundRepeat: "repeat" });
      else onChangeStyle({ backgroundSize: "100% 100%", backgroundRepeat: "no-repeat" });
    } else {
      if (next === "cover") onChangeStyle({ objectFit: "cover" });
      else if (next === "contain") onChangeStyle({ objectFit: "contain" });
      else if (next === "repeat") onChangeStyle({ objectFit: "none" });
      else onChangeStyle({ objectFit: "fill" });
    }
  }

  function applyFocal(focal: string) {
    if (mode === "bg") onChangeStyle({ backgroundPosition: focal });
    else onChangeStyle({ objectPosition: focal });
  }

  function applyAspect(ar: string) {
    onChangeStyle({ aspectRatio: ar || null });
  }

  function updatePosition() {
    if (!anchorEl || typeof window === "undefined") return;
    const r = anchorEl.getBoundingClientRect();
    const w = popEl?.offsetWidth || 268;
    const h = popEl?.offsetHeight || 350;
    let left = r.left - w - 8;
    if (left < 12) left = Math.min(window.innerWidth - w - 12, Math.max(12, r.right - w));
    let top = r.top - 10;
    if (top + h > window.innerHeight - 12) top = Math.max(12, window.innerHeight - h - 12);
    if (top < 12) top = 12;
    pos = { top: Math.round(top), left: Math.round(left) };
  }

  $effect(() => {
    void anchorEl;
    void tick().then(updatePosition);
    const onResize = () => updatePosition();
    const onDown = (e: PointerEvent) => {
      const t = e.target as Node | null;
      if (!t || popEl?.contains(t) || anchorEl?.contains(t)) return;
      onclose();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") { e.stopPropagation(); onclose(); }
    };
    window.addEventListener("resize", onResize);
    window.addEventListener("pointerdown", onDown, true);
    window.addEventListener("keydown", onKey, true);
    return () => {
      window.removeEventListener("resize", onResize);
      window.removeEventListener("pointerdown", onDown, true);
      window.removeEventListener("keydown", onKey, true);
    };
  });
</script>

<div
  bind:this={popEl}
  class="weft-pop img-edit-pop"
  role="dialog"
  aria-label="Edit image"
  style={`top:${pos.top}px;left:${pos.left}px`}
>
  <div class="typo-pop-head">
    <span class="typo-tab-title">Image settings</span>
    <button type="button" class="icon-btn" aria-label="Close image editor" title="Close" onclick={onclose}>×</button>
  </div>

  <div class="img-pop-body">
    <div class="img-pop-preview">
      <div
        class="img-pop-stage"
        style={url ? `background-image:url("${url.replace(/"/g, '\\"')}");background-size:${normalizedFit === "stretch" ? "100% 100%" : normalizedFit === "repeat" ? "28px 28px" : normalizedFit};background-repeat:${normalizedFit === "repeat" ? "repeat" : "no-repeat"};background-position:${normPos}` : ""}
      >
        {#if !url}<span class="img-pop-empty">No image source</span>{/if}
      </div>
      {#if naturalSize}
        <span class="img-pop-dim">{naturalSize.w}×{naturalSize.h}</span>
      {/if}
    </div>

    <div class="img-pop-sec">
      <div class="fx-pop-h">Fit mode</div>
      <div class="seg img-fit-seg" role="group" aria-label="Image fit mode">
        <button type="button" data-img-fit="cover" class:on={normalizedFit === "cover"} onclick={() => applyFit("cover")}>Fill</button>
        <button type="button" data-img-fit="contain" class:on={normalizedFit === "contain"} onclick={() => applyFit("contain")}>Contain</button>
        <button type="button" data-img-fit="repeat" class:on={normalizedFit === "repeat"} onclick={() => applyFit("repeat")}>{mode === "bg" ? "Tile" : "Actual"}</button>
        <button type="button" data-img-fit="stretch" class:on={normalizedFit === "stretch"} onclick={() => applyFit("stretch")}>Stretch</button>
      </div>
    </div>

    <div class="img-pop-grid-row">
      <div class="img-pop-sec">
        <div class="fx-pop-h">Focal point</div>
        <div class="align-grid img-focal-grid" role="group" aria-label="Focal alignment">
          {#each focalPoints as [val, title] (val)}
            <button
              type="button"
              data-img-pos={val}
              class:on={normPos === val}
              {title}
              aria-label={title}
              onclick={() => applyFocal(val)}
            ></button>
          {/each}
        </div>
      </div>

      <div class="img-pop-sec img-aspect-col">
        <div class="fx-pop-h">Aspect preset</div>
        <div class="img-aspect-grid" role="group" aria-label="Aspect ratio preset">
          {#each aspects as [val, lbl] (lbl)}
            <button
              type="button"
              data-img-aspect={val || "original"}
              class:on={(aspectRatio || "") === val}
              onclick={() => applyAspect(val)}
            >{lbl}</button>
          {/each}
        </div>
      </div>
    </div>

    <div class="img-pop-sec">
      <div class="fx-pop-h">Source</div>
      <label class="fld img-url-fld">
        <input
          aria-label="Edit image URL"
          data-img-pop-url
          data-mono=""
          placeholder="/assets/… or https://…"
          bind:value={draftUrl}
          onchange={() => { if (draftUrl.trim() !== url) onUrlChange(draftUrl.trim()); }}
          onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); onUrlChange(draftUrl.trim()); } }}
        >
      </label>
      <div class="img-pop-acts">
        <label class="btn subtle img-upload-btn" title="Upload an image file from disk">
          <input
            type="file"
            accept="image/*"
            hidden
            onchange={(e) => {
              const el = e.currentTarget as HTMLInputElement;
              const file = el.files?.[0];
              el.value = "";
              onUploadFile(file);
            }}
          >
          {uploading ? "Uploading…" : "Upload / Replace"}
        </label>
        {#if onFetchUrl}
          <button type="button" class="btn subtle" onclick={onFetchUrl} title="Save URL bytes to project assets">Fetch → asset</button>
        {/if}
      </div>
    </div>
  </div>
</div>
