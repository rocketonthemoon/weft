// Pure geometry & path data model for Sketch/Paper-style vector tools.
// No DOM dependencies so node --test can unit-test every helper directly.

export type PointMode = "straight" | "mirrored" | "independent" | "asymmetric";

export type Vec2 = {
  x: number;
  y: number;
};

export type AnchorPoint = {
  x: number;
  y: number;
  /** Incoming control handle offset relative to anchor (x, y). */
  inDx: number;
  inDy: number;
  /** Outgoing control handle offset relative to anchor (x, y). */
  outDx: number;
  outDy: number;
  mode: PointMode;
};

export type VectorSubpath = {
  points: AnchorPoint[];
  closed: boolean;
};

export type BoundsBox = {
  x: number;
  y: number;
  width: number;
  height: number;
  minX: number;
  minY: number;
  maxX: number;
  maxY: number;
};

export type CubicSeg = [Vec2, Vec2, Vec2, Vec2];

export type SegmentHit = {
  subpathIdx: number;
  segmentIdx: number;
  t: number;
  x: number;
  y: number;
  dist: number;
};
