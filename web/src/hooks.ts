import { useCallback, useEffect, useEffectEvent, useState, type RefObject } from "react";

type VideoRef = RefObject<HTMLVideoElement | null>;

// True when a key goes to a text field, so page shortcuts leave it alone.
export const isTyping = (e: KeyboardEvent) =>
  e
    .composedPath()
    .some(
      (node) =>
        node instanceof HTMLElement &&
        (node.isContentEditable ||
          node.matches('input, textarea, select, [role="textbox"], [role="combobox"], [role="searchbox"]')),
    );

// The video's time, read every frame while it plays.
function usePlayhead(ref: VideoRef) {
  const [t, setT] = useState(0);
  const [paused, setPaused] = useState(true);
  useEffect(() => {
    const v = ref.current;
    if (!v) return;
    let raf = 0;
    const loop = () => {
      setT(v.currentTime);
      raf = requestAnimationFrame(loop);
    };
    const play = () => {
      setPaused(false);
      cancelAnimationFrame(raf);
      loop();
    };
    const stop = () => {
      setPaused(true);
      cancelAnimationFrame(raf);
      setT(v.currentTime);
    };
    const seeked = () => setT(v.currentTime);
    v.addEventListener("play", play);
    v.addEventListener("pause", stop);
    v.addEventListener("seeked", seeked);
    const hide = () => document.hidden && v.pause();
    document.addEventListener("visibilitychange", hide);
    return () => {
      cancelAnimationFrame(raf);
      v.removeEventListener("play", play);
      v.removeEventListener("pause", stop);
      v.removeEventListener("seeked", seeked);
      document.removeEventListener("visibilitychange", hide);
    };
  }, [ref]);
  return { t, setT, paused };
}

export type OpenComment = (version: string, at: number) => void;

// The feed uses native video controls. Only the single and paired players own Space and arrows.
export function useKeys(
  player: () => HTMLVideoElement | null,
  comment: (video: HTMLVideoElement) => void,
  controls?: { seek: (t: number) => void; toggle: () => void },
) {
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    if (e.defaultPrevented || e.isComposing || e.keyCode === 229 || e.metaKey || e.ctrlKey || e.altKey || isTyping(e))
      return;
    const key = e.shiftKey ? "" : e.key.toLowerCase();
    const space = controls && e.key === " " && !(e.target as HTMLElement).closest("button");
    const arrow = controls && { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    const step = arrow || { j: -1, l: 1 }[key];
    if (!step && !space && key !== "k" && key !== "c") return;
    const v = player();
    if (!v) return;
    e.preventDefault();
    if (step) {
      const to = v.currentTime + step * (e.shiftKey ? 1 : 5);
      if (controls) controls.seek(to);
      else {
        if (v.preload === "none") v.preload = "metadata";
        v.currentTime = Math.max(0, Math.min(to, v.duration || Infinity));
      }
    } else if (!e.repeat) {
      if (key === "c") {
        v.pause();
        comment(v);
      } else if (controls) controls.toggle();
      else if (v.paused) void v.play();
      else v.pause();
    }
  });
  useEffect(() => {
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, []);
}

// A video the page drives: its time, play state, seek (shown at once, before the frame loads), and the keys.
export function usePlayer(ref: VideoRef, dur: number, comment: (video: HTMLVideoElement) => void) {
  const { t, setT, paused } = usePlayhead(ref);
  const seek = useCallback(
    (x: number) => {
      const v = ref.current;
      if (!v) return;
      const to = Math.min(Math.max(0, x), v.duration || dur);
      v.currentTime = to;
      setT(to);
    },
    [ref, dur, setT],
  );
  const toggle = useCallback(() => {
    const v = ref.current;
    if (v?.paused) v.play();
    else v?.pause();
  }, [ref]);
  useKeys(() => ref.current, comment, { seek, toggle });
  return { t, paused, seek, toggle };
}

// Esc goes to href, unless a text field or something else already took the key.
export function useEscapeTo(href: string | undefined) {
  useEffect(() => {
    if (href === undefined) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented || isTyping(e)) return;
      location.hash = href;
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [href]);
}
