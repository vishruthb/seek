// Turns the docs content into one Markdown document, for the docs page's
// "Copy page as Markdown" button.

import { docs, docsMeta, type DocBlock } from "@/content/docs";
import type { TermLine, TermSpan, TermWindow } from "@/content/site";

const spanText = (spans: TermSpan[]) => spans.map((span) => span.text).join("");

function lineText(line: TermLine): string {
  if (Array.isArray(line)) {
    return spanText(line);
  }
  const left = spanText(line.left);
  const right = spanText(line.right);
  return left && right ? `${left}  ${right}` : left || right;
}

// A terminal shot becomes a plain text block.
function windowText(window: TermWindow): string {
  const lines = [...window.lines, ...(window.footer ?? [])].map(lineText);
  return ["```text", ...lines, "```"].join("\n");
}

// A pipe inside a cell would end it, so it is escaped.
const cell = (text: string) => text.replace(/\|/g, "\\|");

function blockMarkdown(block: DocBlock): string | null {
  switch (block.type) {
    case "p":
      return block.text;
    case "h3":
      return `### ${block.text}`;
    case "code":
      return ["```", block.code, "```"].join("\n");
    case "list":
      return block.items.map((item) => `- ${item}`).join("\n");
    case "table":
      return [
        `| ${block.head.map(cell).join(" | ")} |`,
        `| ${block.head.map(() => "---").join(" | ")} |`,
        ...block.rows.map((row) => `| ${row.map(cell).join(" | ")} |`),
      ].join("\n");
    case "window":
      return windowText(block.window);
    case "flow":
      return block.steps
        .map((step, index) => `${index + 1}. **${step.title}.** ${step.text}`)
        .join("\n");
    case "video":
      // A recording has no text form.
      return null;
  }
}

export function docsMarkdown(): string {
  const parts = [`# ${docsMeta.title}`, docsMeta.lede];
  for (const section of docs) {
    parts.push(`## ${section.title}`);
    for (const block of section.blocks) {
      const text = blockMarkdown(block);
      if (text !== null) {
        parts.push(text);
      }
    }
  }
  return `${parts.join("\n\n")}\n`;
}
