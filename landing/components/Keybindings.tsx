import Section from "@/components/ui/Section";
import { keybindings } from "@/content/site";

export default function Keybindings() {
  return (
    <Section id="keybindings" heading={keybindings.heading}>
      <div className="mt-12 grid items-start gap-12 md:grid-cols-2 md:gap-x-16">
        {keybindings.groups.map((group) => (
          <table
            key={group.name}
            className="w-full border-collapse border-t border-hairline text-left"
          >
            <caption className="pb-4 text-left text-body-sm-strong text-ink">
              {group.name}
            </caption>
            <thead className="sr-only">
              <tr>
                <th scope="col" className="font-normal">
                  {keybindings.keyColumn}
                </th>
                <th scope="col" className="font-normal">
                  {keybindings.actionColumn}
                </th>
              </tr>
            </thead>
            <tbody>
              {group.rows.map((row) => (
                <tr key={row.key} className="border-b border-hairline">
                  <th
                    scope="row"
                    className="w-32 py-4 pr-4 align-top font-mono text-code-md font-normal text-ink"
                  >
                    {row.key}
                  </th>
                  <td className="py-4 align-top text-body-md text-body">{row.action}</td>
                </tr>
              ))}
            </tbody>
          </table>
        ))}
      </div>
    </Section>
  );
}
