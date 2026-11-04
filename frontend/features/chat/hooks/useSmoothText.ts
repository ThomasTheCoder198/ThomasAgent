"use client";

import { useEffect, useRef, useState } from "react";

import { useMediaQuery } from "@/hooks/useMediaQuery";

/** Never reveal fewer characters than this per frame, so a thin backlog still moves. */
export const REVEAL_MIN_CHARS = 2;
/** Share of the backlog revealed per frame: a long backlog catches up fast, a short one glides. */
export const REVEAL_BACKLOG_RATIO = 0.12;
/** After the stream ends the unrevealed rest is shown within this time. */
export const REVEAL_DRAIN_MS = 400;
const MS_PER_SECOND = 1000;
const FRAMES_PER_SECOND = 60;
const REVEAL_FRAME_MS = MS_PER_SECOND / FRAMES_PER_SECOND;
const REDUCED_MOTION_QUERY = "(prefers-reduced-motion: reduce)";
/** A `[` this far from its `]` is prose, not a citation marker, and is not held back. */
const MARKER_MAX_LENGTH = 8;
const WORD_BREAK = /\s/;

function frameStep(backlog: number, active: boolean): number {
  const chase = Math.ceil(backlog * REVEAL_BACKLOG_RATIO);
  const drain = active ? 0 : Math.ceil(backlog / (REVEAL_DRAIN_MS / REVEAL_FRAME_MS));
  return Math.max(REVEAL_MIN_CHARS, chase, drain);
}

/** Moves a cut forward to the end of its word; holds at `shown` while the word may still grow. */
function toWordEnd(target: string, cut: number, shown: number, active: boolean): number {
  if (cut >= target.length) return target.length;
  if (WORD_BREAK.test(target.charAt(cut)) || WORD_BREAK.test(target.charAt(cut - 1))) return cut;
  for (let i = cut; i < target.length; i += 1) if (WORD_BREAK.test(target.charAt(i))) return i;
  return active ? shown : target.length;
}

/** Never ends inside an open `[…]` marker: waits for the `]`, or backs out to before the `[`. */
function outsideMarker(target: string, cut: number, shown: number, active: boolean): number {
  const open = target.lastIndexOf("[", cut - 1);
  if (open === -1 || target.lastIndexOf("]", cut - 1) > open) return cut;
  const close = target.indexOf("]", open);
  if (close === -1) return active ? Math.max(shown, Math.min(cut, open)) : cut;
  return close - open <= MARKER_MAX_LENGTH ? close + 1 : cut;
}

/** The next revealed length for one animation frame. Pure, so the pacing is testable without a clock. */
export function nextReveal(target: string, shown: number, active: boolean): number {
  if (shown >= target.length) return target.length;
  const cut = Math.min(target.length, shown + frameStep(target.length - shown, active));
  const wordEnd = toWordEnd(target, cut, shown, active);
  return Math.max(shown, outsideMarker(target, wordEnd, shown, active));
}

/**
 * Streamed text arrives in bursts; this reveals it at a steady pace chasing the received length, so the answer
 * reads as typing instead of jumps. A finished message (mounted inactive) shows whole; reduced motion bypasses it.
 */
export function useSmoothText(target: string, active: boolean): string {
  const reduced = useMediaQuery(REDUCED_MOTION_QUERY);
  const [count, setCount] = useState(() => (active ? 0 : target.length));
  const countRef = useRef(count);
  useEffect(() => {
    if (reduced) return;
    let frame = 0;
    const tick = () => {
      const next = nextReveal(target, Math.min(countRef.current, target.length), active);
      if (next !== countRef.current) {
        countRef.current = next;
        setCount(next);
      }
      if (next < target.length) frame = requestAnimationFrame(tick);
    };
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [target, active, reduced]);
  if (reduced) return target;
  return target.slice(0, Math.min(count, target.length));
}
