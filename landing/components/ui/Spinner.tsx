"use client";

import { useEffect, useRef, useState } from "react";

type SpinnerProps = {
  frames: string[];
  className?: string;
};

// 12 frames a second, as in the app.
const STEP = 83;

// A terminal spinner. It turns only while on screen, and stays on its
// first frame under reduced motion.
export default function Spinner({ frames, className }: SpinnerProps) {
  const ref = useRef<HTMLSpanElement>(null);
  const [frame, setFrame] = useState(0);

  useEffect(() => {
    const node = ref.current;
    if (
      !node ||
      typeof IntersectionObserver === "undefined" ||
      window.matchMedia("(prefers-reduced-motion: reduce)").matches
    ) {
      return undefined;
    }
    let timer: number | undefined;
    const stop = () => {
      window.clearInterval(timer);
      timer = undefined;
    };
    const observer = new IntersectionObserver((entries) => {
      const visible = entries.some((entry) => entry.isIntersecting);
      if (visible && timer === undefined) {
        timer = window.setInterval(() => setFrame((n) => (n + 1) % frames.length), STEP);
      } else if (!visible) {
        stop();
      }
    });
    observer.observe(node);
    return () => {
      observer.disconnect();
      stop();
    };
  }, [frames.length]);

  return (
    <span ref={ref} aria-hidden="true" className={className}>
      {frames[frame]}
    </span>
  );
}
