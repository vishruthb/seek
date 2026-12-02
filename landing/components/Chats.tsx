import InlineText from "@/components/ui/InlineText";
import { layoutLines, Rows } from "@/components/ui/term";
import Window from "@/components/ui/Window";
import { chats } from "@/content/site";

const COLS = 80;
const ROWS = 8;

// Split, reversed: the chat list left, text right on wide screens.
export default function Chats() {
  const list = chats.window;
  return (
    <section aria-labelledby="chats-heading" className="px-4 py-24 sm:px-6">
      <div className="mx-auto grid max-w-page grid-cols-[minmax(0,1fr)] items-center gap-10 xl:grid-cols-[auto_minmax(0,1fr)] xl:gap-16">
        <div className="max-w-md xl:order-last">
          <h2 id="chats-heading" className="text-display-md text-balance text-ink">
            {chats.heading}
          </h2>
          <p className="mt-4 text-body-lg text-body">
            <InlineText text={chats.text} />
          </p>
        </div>
        {/* On narrow screens the window runs off the right edge and is clipped. */}
        <div className="-mr-4 min-w-0 overflow-clip pb-2 sm:-mr-6 xl:mr-0 xl:pr-2">
          <Window title={list.title} label={list.label} cols={COLS}>
            <Rows
              rows={layoutLines(list.lines, COLS)}
              footer={layoutLines(list.footer ?? [], COLS)}
              height={ROWS}
            />
          </Window>
        </div>
      </div>
    </section>
  );
}
