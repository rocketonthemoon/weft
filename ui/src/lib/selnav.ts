// Pure helpers for canvas deep-selection navigation and flow/flex drag-drop insertion calculation.
// Kept free of DOM globals so test/unit.test.ts can exercise them directly.

export type NavNode = {
  id: string;
  parentId?: string | null;
};

export type FlowRect = {
  x: number;
  y: number;
  w: number;
  h: number;
};

export type FlowSibling = {
  id: string;
  rect: FlowRect;
};

/**
 * Walks up from `deepest` to `rootId` returning top-down `[artboardId, ..., deepest]`.
 */
export function nodePath(
  deepest: string,
  nodes: Record<string, NavNode | undefined>,
  rootId: string,
): string[] {
  const path: string[] = [];
  const seen = new Set<string>();
  let cur: NavNode | undefined = nodes[deepest];
  while (cur && cur.id !== rootId && !seen.has(cur.id)) {
    seen.add(cur.id);
    path.unshift(cur.id);
    cur = cur.parentId ? nodes[cur.parentId] : undefined;
  }
  return path;
}

/**
 * Chooses the next selection target for a normal (non-Cmd/Ctrl) canvas click on `deepest`:
 * - Clicking inside the currently selected layer keeps the current selection (except when the artboard itself
 *   is selected, where clicking inside enters its top child).
 * - Clicking in another branch uses the lowest common ancestor (LCA) with `selId` so clicks stay at the
 *   current working depth instead of snapping all the way back to the artboard's direct child.
 * - Clicking exposed padding of an ancestor of `selId` selects that ancestor directly.
 */
export function pickTargetNode(
  deepest: string,
  selId: string | null,
  nodes: Record<string, NavNode | undefined>,
  rootId: string,
): string {
  const path = nodePath(deepest, nodes, rootId);
  if (!path.length) return deepest;
  if (selId) {
    const i = path.indexOf(selId);
    if (i > 0) return selId;
    const seen = new Set<string>();
    let anc = nodes[selId]?.parentId;
    while (anc && anc !== rootId && !seen.has(anc)) {
      seen.add(anc);
      const lcaIdx = path.indexOf(anc);
      if (lcaIdx >= 0) return path[lcaIdx + 1] || deepest;
      anc = nodes[anc]?.parentId;
    }
  }
  return path[1] || path[0];
}

export type FlowDropResult = {
  /** Insertion index into `parentChildren.filter(cid => cid !== dragId)`. */
  index: number;
  /** Insertion indicator rectangle in the same coordinate space as `siblings` and `parentRect`. */
  line: FlowRect;
};

/**
 * Computes the insertion index and visual drop line for dragging a flow/flex item to `pointer`
 * inside a container whose non-absolute flow siblings (excluding the dragged node) are `flowSiblings`.
 */
export function computeFlowDropTarget(opts: {
  dragId: string;
  parentChildren: string[];
  flowSiblings: FlowSibling[];
  pointer: { x: number; y: number };
  direction: "row" | "column";
  wrap?: boolean;
  parentRect: FlowRect;
}): FlowDropResult {
  const { dragId, parentChildren, flowSiblings, pointer, direction, wrap = false, parentRect } = opts;
  const remaining = parentChildren.filter((cid) => cid !== dragId);

  const indexForSlot = (slot: number): number => {
    if (!flowSiblings.length) return remaining.length;
    if (slot <= 0) {
      const idx = remaining.indexOf(flowSiblings[0].id);
      return idx >= 0 ? idx : 0;
    }
    if (slot >= flowSiblings.length) {
      const idx = remaining.indexOf(flowSiblings[flowSiblings.length - 1].id);
      return idx >= 0 ? idx + 1 : remaining.length;
    }
    const idx = remaining.indexOf(flowSiblings[slot].id);
    return idx >= 0 ? idx : remaining.length;
  };

  if (!flowSiblings.length) {
    const pad = Math.min(12, Math.floor(Math.min(parentRect.w, parentRect.h) / 4));
    const line: FlowRect = direction === "row"
      ? {
          x: Math.round(parentRect.x + parentRect.w / 2 - 1),
          y: Math.round(parentRect.y + pad),
          w: 3,
          h: Math.max(12, Math.round(parentRect.h - pad * 2)),
        }
      : {
          x: Math.round(parentRect.x + pad),
          y: Math.round(parentRect.y + parentRect.h / 2 - 1),
          w: Math.max(12, Math.round(parentRect.w - pad * 2)),
          h: 3,
        };
    return { index: 0, line };
  }

  // Wrapping flex/grid layouts have multiple visual bands along the cross axis: find the closest band first,
  // then choose the slot along the main axis inside that band.
  if (wrap && flowSiblings.length > 1) {
    type Band = { items: { sib: FlowSibling; idx: number }[]; minCross: number; maxCross: number };
    const bands: Band[] = [];
    for (let i = 0; i < flowSiblings.length; i++) {
      const sib = flowSiblings[i];
      const crossStart = direction === "row" ? sib.rect.y : sib.rect.x;
      const crossEnd = direction === "row" ? sib.rect.y + sib.rect.h : sib.rect.x + sib.rect.w;
      const band = bands.find((b) => crossStart < b.maxCross - 4 && crossEnd > b.minCross + 4);
      if (band) {
        band.items.push({ sib, idx: i });
        band.minCross = Math.min(band.minCross, crossStart);
        band.maxCross = Math.max(band.maxCross, crossEnd);
      } else {
        bands.push({ items: [{ sib, idx: i }], minCross: crossStart, maxCross: crossEnd });
      }
    }
    if (bands.length > 1) {
      const pCross = direction === "row" ? pointer.y : pointer.x;
      const pMain = direction === "row" ? pointer.x : pointer.y;
      let bestBand = bands[0];
      let bestDist = Infinity;
      for (const b of bands) {
        const dist = pCross < b.minCross ? b.minCross - pCross : pCross > b.maxCross ? pCross - b.maxCross : 0;
        if (dist < bestDist) {
          bestDist = dist;
          bestBand = b;
        }
      }
      const items = bestBand.items;
      let localPos = items.length;
      for (let k = 0; k < items.length; k++) {
        const r = items[k].sib.rect;
        const mid = direction === "row" ? r.x + r.w / 2 : r.y + r.h / 2;
        if (pMain < mid) {
          localPos = k;
          break;
        }
      }
      const slot = localPos < items.length ? items[localPos].idx : items[items.length - 1].idx + 1;
      const line = bandIndicatorLine(items.map((it) => it.sib), localPos, direction);
      return { index: indexForSlot(slot), line };
    }
  }

  let slot = flowSiblings.length;
  for (let i = 0; i < flowSiblings.length; i++) {
    const r = flowSiblings[i].rect;
    const mid = direction === "row" ? r.x + r.w / 2 : r.y + r.h / 2;
    if ((direction === "row" ? pointer.x : pointer.y) < mid) {
      slot = i;
      break;
    }
  }
  const line = bandIndicatorLine(flowSiblings, slot, direction);
  return { index: indexForSlot(slot), line };
}

function bandIndicatorLine(sibs: FlowSibling[], slot: number, direction: "row" | "column"): FlowRect {
  const n = sibs.length;
  if (direction === "row") {
    let x: number;
    let ref: FlowRect;
    if (slot <= 0) {
      ref = sibs[0].rect;
      x = ref.x - 3;
    } else if (slot >= n) {
      ref = sibs[n - 1].rect;
      x = ref.x + ref.w + 1;
    } else {
      const a = sibs[slot - 1].rect;
      const b = sibs[slot].rect;
      x = (a.x + a.w + b.x) / 2 - 1.5;
      ref = a.h >= b.h ? a : b;
    }
    return { x: Math.round(x), y: Math.round(ref.y), w: 3, h: Math.max(8, Math.round(ref.h)) };
  }
  let y: number;
  let ref: FlowRect;
  if (slot <= 0) {
    ref = sibs[0].rect;
    y = ref.y - 3;
  } else if (slot >= n) {
    ref = sibs[n - 1].rect;
    y = ref.y + ref.h + 1;
  } else {
    const a = sibs[slot - 1].rect;
    const b = sibs[slot].rect;
    y = (a.y + a.h + b.y) / 2 - 1.5;
    ref = a.w >= b.w ? a : b;
  }
  return { x: Math.round(ref.x), y: Math.round(y), w: Math.max(8, Math.round(ref.w)), h: 3 };
}
