"use client";

import { useEffect, useRef, useState } from "react";

import Window from "@/components/ui/Window";
import type { Recording } from "@/content/site";

const basePath = process.env.NEXT_PUBLIC_BASE_PATH ?? "";

type SessionVideoProps = {
  title: string;
  recording: Recording;
  cols: number;
  // Over artwork: the window gets the dark offset block.
  floating?: boolean;
};

// A recorded session in a terminal window. It plays muted on a loop while
// it is on screen, and pauses when scrolled away, so several on one page
// do not all run at once. The title bar has a pause control; once someone
// pauses, scrolling does not start it again. With reduced motion it stays
// on the poster until played.
export default function SessionVideo({
  title,
  recording,
  cols,
  floating = false,
}: SessionVideoProps) {
  const video = useRef<HTMLVideoElement>(null);
  const pausedByUser = useRef(false);
  const [playing, setPlaying] = useState(false);

  useEffect(() => {
    const node = video.current;
    if (!node || window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      return undefined;
    }
    if (typeof IntersectionObserver === "undefined") {
      // Autoplay can be refused; the poster and the Play control remain.
      node.play().catch(() => undefined);
      return undefined;
    }
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (entry.isIntersecting && !pausedByUser.current) {
          node.play().catch(() => undefined);
        } else if (!entry.isIntersecting) {
          node.pause();
        }
      },
      { threshold: 0.25 },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, []);

  function toggle() {
    const node = video.current;
    if (!node) {
      return;
    }
    if (node.paused) {
      pausedByUser.current = false;
      node.play().catch(() => undefined);
    } else {
      pausedByUser.current = true;
      node.pause();
    }
  }

  return (
    <Window
      title={title}
      label={recording.label}
      cols={cols}
      floating={floating}
      fluid
      flush
      action={
        <button
          type="button"
          onClick={toggle}
          className="focus-ring rounded-control px-1.5 text-caption text-term-mute transition-colors duration-150 hover:text-term-text"
        >
          {playing ? recording.pause : recording.play}
        </button>
      }
    >
      <video
        ref={video}
        muted
        loop
        playsInline
        preload="metadata"
        poster={`${basePath}${recording.poster}`}
        width={recording.width}
        height={recording.height}
        onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)}
        className="block h-auto w-full"
      >
        <source src={`${basePath}${recording.webm}`} type="video/webm" />
        <source src={`${basePath}${recording.mp4}`} type="video/mp4" />
      </video>
    </Window>
  );
}
