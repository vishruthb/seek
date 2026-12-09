"use client";

import { useEffect, useRef, useState } from "react";

import { endOf, Row, type TermRow } from "@/components/ui/term";

type LiveSessionProps = {
  marker: string;
  question: string;
  searching: string;
  spinner: string[];
  answer: TermRow[];
  composer: TermRow;
  status: TermRow;
  // Pane width in columns. The question wraps to it, as the answer does.
  cols: number;
};

type Phase = "idle" | "typing" | "searching" | "answering" | "done";

type State = {
  phase: Phase;
  typed: number;
  revealed: number;
  frame: number;
};

// Timings of the one-time animation, in milliseconds.
const START_DELAY = 300;
const TYPE_STEP = 28;
const ENTER_PAUSE = 200;
const SPIN_STEP = 83;
// One full wave.
const SPIN_FRAMES = 14;
const ROW_STEP = 110;
const DONE_PAUSE = 200;

// Wraps at word boundaries, leaving room for the marker on each line.
function wrapQuestion(question: string, width: number): string[] {
  const lines: string[] = [];
  let line = "";
  for (const word of question.split(" ")) {
    if (line && line.length + 1 + word.length > width) {
      lines.push(line);
      line = word;
    } else {
      line = line ? `${line} ${word}` : word;
    }
  }
  lines.push(line);
  return lines;
}

// Shown without JavaScript, matching the reduced-motion rule in globals.css.
const noScriptCss = ".live-pending{visibility:visible!important}.live-transient{display:none!important}";

// The hero's front window. When it scrolls into view it types the
// question, spins while searching, reveals the answer row by row, then
// shows the input. Every row is laid out from the start, so nothing shifts.
export default function LiveSession({
  marker,
  question,
  searching,
  spinner,
  answer,
  composer,
  status,
  cols,
}: LiveSessionProps) {
  const ref = useRef<HTMLDivElement>(null);
  const lines = wrapQuestion(question, cols - marker.length);
  // Characters to type: the wrapped lines, without the spaces they broke at.
  const length = lines.reduce((sum, line) => sum + line.length, 0);
  const [state, setState] = useState<State>({
    phase: "idle",
    typed: 0,
    revealed: 0,
    frame: 0,
  });

  useEffect(() => {
    const done: State = {
      phase: "done",
      typed: length,
      revealed: answer.length,
      frame: 0,
    };
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      setState(done);
      return undefined;
    }
    const node = ref.current;
    if (!node || typeof IntersectionObserver === "undefined") {
      setState(done);
      return undefined;
    }

    const timers: number[] = [];
    const at = (ms: number, next: State) => {
      timers.push(window.setTimeout(() => setState(next), ms));
    };

    function run() {
      let t = START_DELAY;
      for (let typed = 1; typed <= length; typed += 1) {
        at(t, { phase: "typing", typed, revealed: 0, frame: 0 });
        t += TYPE_STEP;
      }
      t += ENTER_PAUSE;
      for (let frame = 0; frame < SPIN_FRAMES; frame += 1) {
        at(t, {
          phase: "searching",
          typed: length,
          revealed: 0,
          frame: frame % spinner.length,
        });
        t += SPIN_STEP;
      }
      for (let revealed = 1; revealed <= answer.length; revealed += 1) {
        at(t, { phase: "answering", typed: length, revealed, frame: 0 });
        t += ROW_STEP;
      }
      at(t + DONE_PAUSE, done);
    }

    const observer = new IntersectionObserver(
      (entries) => {
        if (!entries.some((entry) => entry.isIntersecting)) return;
        observer.disconnect();
        run();
      },
      { rootMargin: "0px 0px -15% 0px" },
    );
    observer.observe(node);

    return () => {
      observer.disconnect();
      timers.forEach((timer) => window.clearTimeout(timer));
    };
  }, [length, answer.length, spinner.length]);

  const { phase, typed, revealed, frame } = state;
  const typing = phase === "idle" || phase === "typing";
  const done = phase === "done";
  const blank: TermRow = { left: [] };

  return (
    <div ref={ref}>
      <noscript>
        <style>{noScriptCss}</style>
      </noscript>

      <div className="sr-only">
        <p>
          {marker}
          {question}
        </p>
        {answer.map((row, index) => (
          <p key={index}>{row.left.map((span) => span.text).join("")}</p>
        ))}
      </div>

      <div aria-hidden="true">
        {lines.map((line, index) => {
          const start = lines.slice(0, index).reduce((sum, item) => sum + item.length, 0);
          const shown = Math.min(Math.max(typed - start, 0), line.length);
          // The cursor sits on the line being typed.
          const current =
            typing && typed >= start && (index === lines.length - 1 || typed < start + line.length);
          return (
            <div key={index} className="flex h-5 overflow-clip whitespace-pre">
              <span className="text-term-shu">{index === 0 ? marker : " ".repeat(marker.length)}</span>
              <span>{line.slice(0, shown)}</span>
              {current ? <span className="live-transient bg-term-shu"> </span> : null}
              <span className="live-pending">{line.slice(shown)}</span>
            </div>
          );
        })}
        <Row row={blank} />
        {answer.map((row, index) => {
          const shown = index < revealed;
          const last = phase === "answering" && index === revealed - 1;
          return (
            <Row
              key={index}
              row={row}
              cursor={last ? endOf(row) : undefined}
              className={shown ? "" : "live-pending"}
            >
              {phase === "searching" && index === 0 ? (
                <span className="absolute inset-0 visible">
                  <span className="text-term-shu">{spinner[frame]}</span>
                  <span className="text-term-mute"> {searching}</span>
                </span>
              ) : null}
            </Row>
          );
        })}
        <Row row={blank} />
        {/* Like seek's input, the cursor sits on the placeholder's first letter. */}
        <Row
          row={composer}
          cursor={done ? marker.length : undefined}
          className={done ? "" : "live-pending"}
        />
        <Row row={status} className={done ? "" : "live-pending"} />
      </div>
    </div>
  );
}
