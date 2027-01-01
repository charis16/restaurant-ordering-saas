"use client";

import { useEffect, useRef, useState } from "react";
import { useReducedMotion, type Transition, type Variants } from "motion/react";

/**
 * The dashboard's shared motion vocabulary. Everything enters the same way — a
 * short fade with a small lift — so the whole screen reads as one coordinated
 * movement rather than a collection of effects.
 *
 * Movement is opt-in per element and switches off wholesale when the visitor
 * asks for reduced motion: the shells wrap their content in
 * `MotionConfig reducedMotion="user"`, which leaves opacity and colour alone but
 * drops the transforms. The few values this file animates by hand (the counting
 * figures) check `useReducedMotion` themselves.
 */

/** The project's `--ease-surface-enter`, so motion matches the CSS surfaces. */
export const ENTER_EASE: [number, number, number, number] = [0.2, 0.8, 0.2, 1];

export const ENTER_TRANSITION: Transition = {
  duration: 0.45,
  ease: ENTER_EASE,
};

/** A leaf: fades up, usually as one step of its group's stagger. */
export const fadeSlideUp: Variants = {
  hidden: { opacity: 0, y: 16 },
  visible: { opacity: 1, y: 0, transition: ENTER_TRANSITION },
};

/**
 * A group that only sequences its children — the container itself has no box to
 * animate (`display: contents`), it exists to hand out the stagger.
 */
export function staggerGroup(stagger = 0.07, delayChildren = 0): Variants {
  return {
    hidden: {},
    visible: { transition: { staggerChildren: stagger, delayChildren } },
  };
}

/**
 * Small marks — the growth and peak pills — which pop rather than slide, so
 * they land on the figure they annotate instead of drifting into it.
 */
export const popIn: Variants = {
  hidden: { opacity: 0, scale: 0.8 },
  visible: {
    opacity: 1,
    scale: 1,
    transition: { duration: 0.35, ease: ENTER_EASE },
  },
};

/** A group that fades up itself and then sequences what it contains. */
export function fadeSlideUpGroup(stagger = 0.07): Variants {
  return {
    hidden: { opacity: 0, y: 16 },
    visible: {
      opacity: 1,
      y: 0,
      transition: { ...ENTER_TRANSITION, staggerChildren: stagger },
    },
  };
}

/**
 * The chart's bars. The height stays the one the data calculated — only the
 * scale changes, from the baseline up, so the bar grows into the box it already
 * occupies and never reflows the row.
 */
export const growFromBottom: Variants = {
  hidden: { scaleY: 0 },
  visible: {
    scaleY: 1,
    transition: { duration: 0.9, ease: ENTER_EASE },
  },
};

/**
 * The progress fills, grown the same way as the bars but sideways so the width
 * the data calculated is left untouched.
 */
export const growFromLeft: Variants = {
  hidden: { scaleX: 0 },
  visible: {
    scaleX: 1,
    transition: { duration: 0.7, ease: ENTER_EASE },
  },
};

/** Ease-out cubic: quick off the mark, settling onto the final figure. */
const COUNT_DURATION = 900;

function useCountUp(target: number, duration = COUNT_DURATION): number {
  const reduced = useReducedMotion() ?? false;
  const [display, setDisplay] = useState(0);
  // The figure the animation last painted, so a new target eases from where the
  // eye already is instead of jumping back to zero.
  const shown = useRef(0);

  useEffect(() => {
    if (reduced) {
      shown.current = target;
      setDisplay(target);
      return;
    }

    const from = shown.current;
    if (from === target) return;

    let started: number | null = null;
    let frame = requestAnimationFrame(function step(now) {
      started ??= now;
      const progress = Math.min(1, (now - started) / duration);
      const eased = 1 - (1 - progress) ** 3;
      const next = progress === 1 ? target : from + (target - from) * eased;

      shown.current = next;
      setDisplay(next);
      if (progress < 1) frame = requestAnimationFrame(step);
    });

    return () => cancelAnimationFrame(frame);
  }, [target, duration, reduced]);

  return display;
}

/**
 * A figure that counts up to the value the API returned. The target is always
 * the real number — nothing here invents a value — and the count only restarts
 * when that number itself changes, never on a plain re-render.
 */
export function AnimatedNumber({
  value,
  format,
}: {
  value: number;
  format: (value: number) => string;
}) {
  const animated = useCountUp(value);
  return <>{format(animated)}</>;
}
