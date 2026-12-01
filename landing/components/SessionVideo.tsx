"use client";

import { useEffect, useRef, useState } from "react";

import Window from "@/components/ui/Window";
import type { Recording } from "@/content/site";

const basePath = process.env.NEXT_PUBLIC_BASE_PATH ?? "";

type SessionVideoProps = {
  title: string;
  recording: Recording;
  cols: number;
};

// A recorded session in a terminal window. It plays muted on a loop, with a
// pause control in the title bar. With reduced motion it stays on the poster
// until played.
export default function SessionVideo({ title, recording, cols }: SessionVideoProps) {
  const video = useRef<HTMLVideoElement>(null);
  const [playing, setPlaying] = useState(false);

  useEffect(() => {
    const node = video.current;
    if (!node || window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      return;
    }
    // Autoplay can be refused; the poster and the Play control remain.
    node.play().catch(() => undefined);
  }, []);

  function toggle() {
    const node = video.current;
    if (!node) {
      return;
    }
    if (node.paused) {
      node.play().catch(() => undefined);
    } else {
      node.pause();
    }
  }

  return (
    <Window
      title={title}
      label={recording.label}
      cols={cols}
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
