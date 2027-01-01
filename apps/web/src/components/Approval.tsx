import { useMemo } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { answersOf, planOf, shortName, type Permission, type PermOption } from "../lib/conversation";
import { ariaKeys, keyCaps, mac, shortcuts, useShortcut } from "../lib/keys";
import { Command, commandOf, Diff, EnvChangeBody, markdownParts, ToolBody } from "./Messages";
import { Badge, Button, cx } from "./ui";

const keyCls = "font-normal opacity-60";

// The request the agent waits for, above the composer. A plan shown in the
// side panel leaves only its title here.
export function Approval({ item, onAnswer, busy, planShown, onShowPlan, large }: {
  item: Permission; onAnswer: (opt: string) => void; busy: boolean; planShown?: boolean; onShowPlan?: () => void;
  large?: boolean; // for fingers: wide answers, without their keys
}) {
  const raw = item.tool.raw_input as { plan?: unknown; description?: unknown } | undefined;
  const plan = planOf(item.tool);
  const planTitle = plan?.match(/^#{1,3}\s+(.+)$/m)?.[1];
  const command = commandOf(raw);
  const diffs = item.tool.content?.filter((c) => c.type === "diff") ?? [];
  const hasBody = !!item.tool.content?.length || raw != null;
  const { options, short, lasting, allow, deny } = answersOf(item);

  // Ctrl or Command with Enter or Backspace answers. Not while a message is
  // being written, where the same keys edit, nor right when the request shows up.
  // Not right when it shows up, when the keys may have been meant for something else.
  const since = useMemo(() => performance.now(), [item.requestId]); // eslint-disable-line react-hooks/exhaustive-deps
  const by = (id?: string) => (e: KeyboardEvent) => {
    const t = e.target as HTMLElement;
    const field = t.matches("input, select, textarea, [contenteditable]");
    const idle = !field || (t.getAttribute("aria-label") === "Message" && !(t as HTMLTextAreaElement).value);
    if (!id || !idle || performance.now() - since < 400) return false;
    onAnswer(id);
  };
  useShortcut("allow", by(allow), !busy && !!allow);
  useShortcut("deny", by(deny), !busy && !!deny);

  return (
    <div role="group" aria-label="Approval needed" className="glass p-3" data-testid="permission">
      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
        {!large && <Badge status="waiting_permission">Needs approval</Badge>}
        {command !== undefined ? <span className="min-w-0">{typeof raw?.description === "string" && raw.description ? raw.description : "Run this command"}</span>
          : plan ? <span>Review the plan</span>
          : item.env ? <span className="min-w-0">Change the environment <span className="font-mono text-code">{item.env.environment}</span></span>
          : <span className="min-w-0 font-mono text-code [overflow-wrap:anywhere]">{item.tool.title || "Tool call"}</span>}
        {plan && !planShown && onShowPlan && (
          <Button size="sm" variant="ghost" className="ml-auto" onClick={onShowPlan}>Open in panel</Button>
        )}
      </div>
      {item.env ? (
        <>
          {item.env.reason && <p className="mt-2 px-1 [overflow-wrap:anywhere]">{item.env.reason}</p>}
          <div className="on-machine mt-2.5 max-h-96 phone:max-h-[calc(var(--app-height)*0.35)] space-y-3 overflow-y-auto rounded-code bg-machine px-3 py-2.5 text-machine-ink shadow-machine">
            <EnvChangeBody change={item.env} />
          </div>
          <p className="mt-2 text-caption text-ink-soft">Applies to every session of this environment. A new setup script is built when the next session starts.</p>
        </>
      ) : plan && planShown ? planTitle && <p className="mt-2 px-1 text-lead">{planTitle}</p>
        : plan ? <div className="markdown mt-2.5 max-h-80 phone:max-h-[calc(var(--app-height)*0.35)] overflow-y-auto px-1"><Markdown remarkPlugins={[remarkGfm]} components={markdownParts}>{plan}</Markdown></div>
        : hasBody && (
          <div className="on-machine mt-2.5 max-h-60 phone:max-h-[calc(var(--app-height)*0.25)] space-y-3 overflow-y-auto rounded-code bg-machine px-3 py-2.5 text-machine-ink shadow-machine">
            {command !== undefined ? <><Command text={command} />{diffs.map((c, i) => <Diff key={i} c={c} />)}</> : <ToolBody tool={item.tool} />}
          </div>
        )}
      {lasting.map((o) => <p key={o.option_id} className="mt-2 text-caption text-ink-soft [overflow-wrap:anywhere]">{shortName[o.kind]}: {o.name}</p>)}
      {large ? <LargeAnswers options={options} short={!!short && !item.env} allow={allow} deny={deny} busy={busy} onAnswer={onAnswer} />
        : <div className="mt-3 flex flex-wrap justify-end gap-2">
        {options.map((o) => {
          const key = o.option_id === allow ? "allow" : o.option_id === deny ? "deny" : undefined;
          return (
            <Button key={o.option_id} size="sm" variant={o.kind === "allow_once" ? "primary" : "secondary"} disabled={busy} onClick={() => onAnswer(o.option_id)}
              className={short ? undefined : "h-auto! min-h-7 max-w-full py-1 text-left whitespace-normal!"}
              title={short ? o.name : undefined} aria-keyshortcuts={key && ariaKeys(key)}>
              {short && !item.env ? shortName[o.kind] : o.name}
              {key && <span aria-hidden className={keyCls}>{keyCaps(shortcuts[key].keys)[0].join(mac ? "" : " ")}</span>}
            </Button>
          );
        })}
      </div>}
    </div>
  );
}

// Deny and Allow side by side, where the thumb is; what is asked less often,
// or has a long name, in a row of its own above them.
function LargeAnswers({ options, short, allow, deny, busy, onAnswer }: {
  options: PermOption[]; short: boolean; allow?: string; deny?: string; busy: boolean; onAnswer: (opt: string) => void;
}) {
  const pair = short && allow && deny;
  const main = (o: PermOption) => pair && (o.option_id === allow || o.option_id === deny);
  const button = (o: PermOption) => (
    <Button key={o.option_id} variant={o.kind === "allow_once" ? "primary" : "secondary"} disabled={busy} onClick={() => onAnswer(o.option_id)}
      className={cx("h-auto! min-h-12 w-full py-2", main(o) ? "text-prose!" : "whitespace-normal!")}>{short ? shortName[o.kind] : o.name}</Button>
  );
  return (
    <div className="mt-3 space-y-2">
      {options.filter((o) => !main(o)).map(button)}
      {pair && <div className="grid grid-cols-2 gap-2.5">{options.filter(main).map(button)}</div>}
    </div>
  );
}
