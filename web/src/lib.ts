// Every saved version, from `v2 diff`. Times are in each version's own timeline, as the agent logged them.

export type ChangeKind = "text" | "captions" | "graphics" | "video" | "voice" | "music" | "sfx";
export type ChangeType = "added" | "retimed";
export type Span = {
  from: number;
  to: number;
  text: string;
  kind?: ChangeKind | undefined;
  src?: string | undefined;
  type?: ChangeType | undefined;
};
export type Whole = { text: string; kind?: ChangeKind | undefined; src?: string | undefined };
export type Cut = { at: number; removed: number; text: string };
export type RationalTime = { numerator: number; denominator: number };
export type TimelineRange = { start: RationalTime; duration: RationalTime };
export type TimelineMarker = { id: string; at: RationalTime; name?: string };
export type TimelineItem = {
  id: string;
  asset: string;
  kind?: string;
  name?: string;
  timeline_range: TimelineRange;
  source_range: TimelineRange;
};
export type TimelineTrack = { id: string; kind: string; name?: string; items: TimelineItem[] };
export type Timeline = { schema: string; timebase: RationalTime; tracks: TimelineTrack[]; markers?: TimelineMarker[] };
export type TimelineChange = { kind: string; id: string; detail: string };
export type Version = {
  id: string;
  prompt: string;
  prompts: string[];
  saved: string;
  video: boolean;
  dur: number;
  // width / height as shown; 16:9 when unknown (no render, or ffprobe couldn't read it)
  ar: number;
  changes: Span[];
  whole: Whole[];
  cuts: Cut[];
  timeline?: Timeline;
  timelineDigest?: string;
  timelineChanges: TimelineChange[];
  renderManifest?: {
    schema: string;
    output?: string;
    output_sha256?: string;
    assemble?: string;
    render?: string;
    timeline?: string;
    tool: string;
  };
};
export type Comment = {
  id: string;
  version: string;
  at: number;
  text: string;
  drawing?: string;
  created_at: string;
  done_in?: string;
};

export type Item = {
  k: string;
  by: string;
  text: string;
  from: number;
  to: number;
  whole?: boolean;
  gone?: boolean;
  cut?: boolean;
  removed?: number;
};

type RawChange = {
  from?: number;
  to?: number;
  text: string;
  kind?: ChangeKind | "cut";
  src?: string;
  type?: ChangeType;
  removed?: number;
};
type RawVersion = {
  version: string;
  message: string;
  prompts?: string[];
  saved_at: string;
  video: boolean;
  duration: number;
  aspect: number;
  changes: RawChange[] | null;
  timeline?: Timeline;
  timeline_digest?: string;
  timeline_changes?: TimelineChange[];
  render_manifest?: Version["renderManifest"];
};

const when = (iso: string) =>
  new Date(iso).toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });

// A call to the `v2 diff` server; a failed one throws the server's message.
export async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const r = await fetch(path, init);
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function loadVersions(): Promise<{ project: string; versions: Version[] }> {
  const data = await api<{ project: string; versions: RawVersion[] }>("/api/versions");
  return {
    project: data.project,
    versions: data.versions.map((x) => {
      const changes: Span[] = [];
      const whole: Whole[] = [];
      const cuts: Cut[] = [];
      for (const { from, to, text, kind, src, type, removed } of x.changes ?? []) {
        if (kind === "cut") {
          if (from !== undefined && removed !== undefined) cuts.push({ at: from, removed, text });
        } else if (from === undefined || to === undefined) {
          const item: Whole = { text };
          if (kind !== undefined) item.kind = kind;
          if (src !== undefined) item.src = src;
          whole.push(item);
        } else {
          const item: Span = { from, to, text };
          if (kind !== undefined) item.kind = kind;
          if (src !== undefined) item.src = src;
          if (type !== undefined) item.type = type;
          changes.push(item);
        }
      }
      const version: Version = {
        id: x.version,
        prompt: x.message,
        prompts: x.prompts || [],
        saved: when(x.saved_at),
        video: x.video,
        dur: x.duration,
        ar: x.aspect || 16 / 9,
        changes,
        whole,
        cuts,
        timelineChanges: x.timeline_changes || [],
      };
      if (x.timeline !== undefined) version.timeline = x.timeline;
      if (x.timeline_digest !== undefined) version.timelineDigest = x.timeline_digest;
      if (x.render_manifest !== undefined) version.renderManifest = x.render_manifest;
      return version;
    }),
  };
}

export function timelineDiff(before: Timeline | undefined, after: Timeline | undefined): TimelineChange[] {
  if (!before && !after) return [];
  if (!before) return [{ kind: "added", id: "timeline", detail: "timeline manifest added" }];
  if (!after) return [{ kind: "removed", id: "timeline", detail: "timeline manifest removed" }];
  const changes: TimelineChange[] =
    before.timebase.numerator === after.timebase.numerator && before.timebase.denominator === after.timebase.denominator
      ? []
      : [{ kind: "changed", id: "timebase", detail: "timeline timebase changed" }];
  const oldItems = new Map(before.tracks.flatMap((t) => t.items.map((i) => [i.id, { track: t.id, item: i }] as const)));
  const newItems = new Map(after.tracks.flatMap((t) => t.items.map((i) => [i.id, { track: t.id, item: i }] as const)));
  const ids = [...new Set([...oldItems.keys(), ...newItems.keys()])].toSorted();
  const itemChanges = ids.flatMap((id) => {
    const oldItem = oldItems.get(id);
    const newItem = newItems.get(id);
    if (!oldItem) return [{ kind: "added", id, detail: "clip added" }];
    if (!newItem) return [{ kind: "removed", id, detail: "clip removed" }];
    if (oldItem.track !== newItem.track)
      return [{ kind: "moved", id, detail: `clip moved from track ${oldItem.track} to ${newItem.track}` }];
    const oldKey = JSON.stringify([
      oldItem.item.asset,
      oldItem.item.kind,
      oldItem.item.timeline_range,
      oldItem.item.source_range,
    ]);
    const newKey = JSON.stringify([
      newItem.item.asset,
      newItem.item.kind,
      newItem.item.timeline_range,
      newItem.item.source_range,
    ]);
    return oldKey === newKey ? [] : [{ kind: "changed", id, detail: "clip timing or source changed" }];
  });
  const oldMarkers = new Map((before.markers || []).map((m) => [m.id, m] as const));
  const newMarkers = new Map((after.markers || []).map((m) => [m.id, m] as const));
  const markerIDs = [...new Set([...oldMarkers.keys(), ...newMarkers.keys()])].toSorted();
  const markerChanges = markerIDs.flatMap((id) => {
    const oldMarker = oldMarkers.get(id);
    const newMarker = newMarkers.get(id);
    if (!oldMarker) return [{ kind: "added", id, detail: "marker added" }];
    if (!newMarker) return [{ kind: "removed", id, detail: "marker removed" }];
    return JSON.stringify(oldMarker) === JSON.stringify(newMarker)
      ? []
      : [{ kind: "changed", id, detail: "marker changed" }];
  });
  return changes.concat(itemChanges, markerChanges);
}

export const loadComments = () => api<Comment[]>("/api/comments");

export const mmss = (s: number) =>
  `${Math.floor(Math.max(0, s) / 60)}:${String(Math.floor(Math.max(0, s) % 60)).padStart(2, "0")}`;
export const mmssd = (s: number) =>
  `${Math.floor(Math.max(0, s) / 60)}:${(Math.max(0, s) % 60).toFixed(1).padStart(4, "0")}`;
export const secs = (n: number) => `${n.toFixed(1).replace(/\.0$/u, "")} s`;
export const restoredFrom = (v: Version) => /^restore (v\d+)$/u.exec(v.prompt)?.[1];

export class History {
  versions: Version[];
  byId: Record<string, Version>;
  constructor(versions: Version[]) {
    this.versions = versions;
    this.byId = Object.fromEntries(versions.map((v) => [v.id, v]));
  }
  num = (v: string) => this.versions.findIndex((x) => x.id === v);
  // A moment in version v → the same moment in the version before it (cut time comes back).
  stepBack = (V: Version, t: number) => t + V.cuts.filter((c) => c.at <= t + 1e-3).reduce((s, c) => s + c.removed, 0);
  // A moment in the version before v → the same moment in v, or null if v cut it.
  stepForward = (V: Version, t: number): number | null => {
    let off = 0;
    for (const c of V.cuts.toSorted((a, b) => a.at - b.at)) {
      const start = c.at + off;
      if (t < start) break;
      if (t < start + c.removed) return null;
      off += c.removed;
    }
    return t - off;
  };
  back = (from: string, to: string, t: number) => {
    for (const V of this.versions.slice(this.num(to) + 1, this.num(from) + 1).toReversed()) t = this.stepBack(V, t);
    return t;
  };
  forward = (from: string, to: string, t: number | null) => {
    for (const V of this.versions.slice(this.num(from) + 1, this.num(to) + 1)) {
      if (t === null) break;
      t = this.stepForward(V, t);
    }
    return t;
  };
  // A span made in version `from`, as it sits in version `to`. Parts that were later cut are trimmed off.
  spanIn = (from: string, to: string, a: number, b: number) => {
    const pts: number[] = [];
    for (let t = a; t <= b + 1e-6; t += 0.05) {
      const m = this.forward(from, to, Math.min(t, b));
      if (m !== null) pts.push(m);
    }
    return pts.length > 0 ? { from: Math.min(...pts), to: Math.max(...pts) } : null;
  };
  // Everything that changed after `base` (or just in `ver`, with no base), placed on `ver`'s timeline.
  changesSince = (ver: string, base?: string): Item[] => {
    const out: Item[] = [];
    const first = base ? this.num(base) + 1 : this.num(ver);
    for (const V of this.versions.slice(first, this.num(ver) + 1)) {
      const by = V.id;
      V.changes.forEach((c) => {
        const s = this.spanIn(by, ver, c.from, c.to);
        out.push(s ? { ...c, ...s, by, k: `k${out.length}` } : { ...c, by, gone: true, k: `k${out.length}` });
      });
      V.cuts.forEach((c) => {
        const moved = this.forward(by, ver, c.at);
        const at = moved ?? c.at;
        out.push({
          text: c.text,
          removed: c.removed,
          cut: true,
          by,
          from: at,
          to: at,
          gone: moved === null,
          k: `k${out.length}`,
        });
      });
      V.whole.forEach((w) => out.push({ text: w.text, whole: true, by, from: -1, to: -1, k: `k${out.length}` }));
    }
    return out.toSorted(
      (a, b) => +!!a.whole - +!!b.whole || +!!a.gone - +!!b.gone || a.from - b.from || this.num(a.by) - this.num(b.by),
    );
  };
}
