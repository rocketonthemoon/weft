<script lang="ts">
  // Visual 42x32 image preview card shared by Image Fills and <img> layer inspector.
  // Displays thumbnail + hover Edit badge, filename, measured natural dimensions, and opens ImageEditPopover.
  import ImageEditPopover from "./ImageEditPopover.svelte";

  let {
    mode,
    url,
    fit = "cover",
    position = "center center",
    aspectRatio = "",
    opacityLabel = "",
    uploading = false,
    onUrlChange,
    onUploadFile,
    onFetchUrl,
    onChangeStyle,
  }: {
    mode: "bg" | "img";
    url: string;
    fit?: string;
    position?: string;
    aspectRatio?: string;
    opacityLabel?: string;
    uploading?: boolean;
    onUrlChange: (nextUrl: string) => void;
    onUploadFile: (file: File | undefined) => void;
    onFetchUrl?: () => void;
    onChangeStyle: (patch: Record<string, string | null>) => void;
  } = $props();

  let popOpen = $state(false);
  let cardEl = $state<HTMLButtonElement | null>(null);
  let naturalSize = $state<{ w: number; h: number } | null>(null);

  const fileName = $derived.by(() => {
    const raw = (url || "").trim();
    if (!raw) return "No image chosen";
    if (raw.startsWith("data:")) return "Embedded image";
    const clean = raw.split(/[?#]/)[0];
    const seg = clean.split("/").filter(Boolean).pop();
    return seg ? decodeURIComponent(seg) : raw;
  });

  const fitSummary = $derived.by(() => {
    const f = fit.trim().toLowerCase();
    if (f === "contain") return "Contain";
    if (f === "repeat" || f === "none" || f === "auto") return mode === "bg" ? "Tile" : "Actual";
    if (f === "100% 100%" || f === "fill") return "Stretch";
    return "Fill";
  });

  $effect(() => {
    const src = (url || "").trim();
    if (!src || typeof Image === "undefined") { naturalSize = null; return; }
    let cancelled = false;
    const im = new Image();
    im.onload = () => {
      if (!cancelled && im.naturalWidth > 0 && im.naturalHeight > 0) {
        naturalSize = { w: im.naturalWidth, h: im.naturalHeight };
      }
    };
    im.onerror = () => { if (!cancelled) naturalSize = null; };
    im.src = src;
    return () => { cancelled = true; };
  });
</script>

<button
  type="button"
  bind:this={cardEl}
  class="img-card"
  class:on={popOpen}
  data-img-card
  title={url ? `${fileName} — Click to edit image fit, focal point & source` : "Click to choose or upload an image"}
  onclick={() => { popOpen = !popOpen; }}
>
  <span class="img-card-thumb" class:empty={!url}>
    {#if url}
      <img src={url} alt="" draggable="false" />
    {:else}
      <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <rect x="2" y="2.5" width="12" height="11" rx="2" stroke="currentColor" stroke-width="1.25" />
        <circle cx="5.5" cy="6" r="1.1" fill="currentColor" />
        <path d="M2.5 11.5l3.2-3 2.1 2 1.8-1.6 3.9 2.6" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
    {/if}
    <span class="img-card-edit-badge" data-img-edit>Edit</span>
  </span>
  <span class="img-card-meta">
    <span class="img-card-name">{uploading ? "Uploading…" : fileName}</span>
    <span class="img-card-sub">
      {naturalSize ? `${naturalSize.w}×${naturalSize.h}` : "—"} · {fitSummary}{aspectRatio ? ` · ${aspectRatio.replace(/\s*\/\s*/, ":")}` : ""}{opacityLabel ? ` · ${opacityLabel}` : ""}
    </span>
  </span>
</button>

{#if popOpen}
  <ImageEditPopover
    anchorEl={cardEl}
    {mode}
    {url}
    {naturalSize}
    {fit}
    {position}
    {aspectRatio}
    {uploading}
    {onUrlChange}
    {onUploadFile}
    {onFetchUrl}
    {onChangeStyle}
    onclose={() => { popOpen = false; }}
  />
{/if}
