import SessionVideo from "@/components/SessionVideo";
import CodeBlock from "@/components/ui/CodeBlock";
import InlineText from "@/components/ui/InlineText";
import { layoutLines, Rows } from "@/components/ui/term";
import Window from "@/components/ui/Window";
import type { DocBlock } from "@/content/docs";

const COLS = 80;

// Renders one section's blocks from content/docs.ts.
export default function Blocks({ blocks }: { blocks: DocBlock[] }) {
  return (
    <>
      {blocks.map((block, index) => {
        switch (block.type) {
          case "p":
            return (
              <p key={index} className="mt-4 text-body-md text-body">
                <InlineText text={block.text} />
              </p>
            );
          case "h3":
            return (
              <h3
                key={index}
                id={block.id}
                className="mt-10 scroll-mt-6 text-body-lg font-medium text-ink"
              >
                {block.text}
              </h3>
            );
          case "code":
            return (
              <div key={index} className="mt-4">
                <CodeBlock code={block.code} copy={block.copy} />
              </div>
            );
          case "list":
            return (
              <ul key={index} className="m-0 mt-4 list-disc space-y-2 pl-5 text-body-md text-body">
                {block.items.map((item) => (
                  <li key={item}>
                    <InlineText text={item} />
                  </li>
                ))}
              </ul>
            );
          case "table":
            return (
              // Wide tables scroll sideways inside their own box on small screens.
              <div key={index} className="mt-4 overflow-x-auto">
                <table className="w-full border-collapse text-left text-body-sm">
                  <thead>
                    <tr>
                      {block.head.map((cell) => (
                        <th
                          key={cell}
                          scope="col"
                          className="border-b border-hairline py-2 pr-6 font-medium text-ink"
                        >
                          {cell}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {block.rows.map((row) => (
                      <tr key={row[0]}>
                        {row.map((cell, column) => (
                          <td
                            key={column}
                            className="border-b border-hairline py-2 pr-6 align-top text-body"
                          >
                            <InlineText text={cell} />
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            );
          case "video":
            return (
              // Room for the window's offset block.
              <div key={index} className="mt-6 pr-2 pb-2">
                <SessionVideo title={block.title} recording={block.recording} cols={COLS} />
              </div>
            );
          case "flow":
            return (
              // Joined boxes: each shares a border with the next.
              <ol
                key={index}
                aria-label={block.label}
                className="m-0 mt-4 grid list-none border-t border-l border-hairline p-0 sm:grid-cols-2 lg:grid-cols-4"
              >
                {block.steps.map((step, position) => (
                  <li key={step.title} className="border-r border-b border-hairline p-4">
                    <p className="m-0 flex gap-3 font-mono text-body-sm-strong text-ink">
                      <span className="text-body">{position + 1}</span>
                      {step.title}
                    </p>
                    <p className="m-0 mt-2 text-body-sm text-body">{step.text}</p>
                  </li>
                ))}
              </ol>
            );
          case "window":
            return (
              // On narrow screens the window runs off the right edge and is clipped.
              <div key={index} className="mt-6 -mr-4 min-w-0 overflow-clip pb-2 sm:-mr-6 lg:mr-0 lg:pr-2">
                <Window title={block.window.title} label={block.window.label} cols={COLS}>
                  <Rows
                    rows={layoutLines(block.window.lines, COLS)}
                    footer={layoutLines(block.window.footer ?? [], COLS)}
                    height={block.rows}
                  />
                </Window>
              </div>
            );
        }
      })}
    </>
  );
}
