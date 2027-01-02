import { useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { answersOf, planOf, shortName, type Permission, type PermOption } from "../lib/conversation";
import { ariaKeys, keyCaps, mac, shortcuts, useShortcut } from "../lib/keys";
import { Command, commandOf, Diff, EnvChangeBody, markdownParts, ToolBody } from "./Messages";
import { inOtherChat } from "../lib/conversation";
import { AutomationBody, ProjectChangeBody } from "./Projects";
import { useWriting } from "../lib/draft";
import { Badge, Button, cx, textLinkCls } from "./ui";

const keyCls = "font-normal opacity-85";

// A machine panel that says when it does not show everything: what is below
// the cut is what the user is asked about, too.
function Clip({ lines, className, children }: { lines?: number; className: string; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  const [cut, setCut] = useState(false);
  const [all, setAll] = useState(false);
  useLayoutEffect(() => {
    const el = box.current!;
    const look = () => setCut(el.scrollHeight > el.clientHeight + 4);
    look();
    const o = new ResizeObserver(look);
    o.observe(el);
    o.observe(el.firstElementChild!);
    return () => o.disconnect();
  }, [all]);
  return (
    <div className="mt-2.5">
      <div className="relative overflow-hidden rounded-code shadow-machine">
        <div ref={box} tabIndex={0} role="region" aria-label="What it does" className={cx("on-machine overflow-y-auto rounded-code bg-machine px-3 py-2.5 text-machine-ink shadow-machine", all ? "max-h-[55dvh] [@media(max-height:32rem)]:max-h-[30dvh]" : className)}>
          <div className="space-y-3">{children}</div>
        </div>
        {cut && !all && <div aria-hidden className="pointer-events-none absolute inset-x-px bottom-px h-8 rounded-b-code bg-linear-to-t from-machine to-transparent" />}
      </div>
      {(cut || all) && (
        <button type="button" aria-expanded={all} className={cx(textLinkCls, "mt-1 px-1 text-caption text-ink-soft hover:text-ink")} onClick={() => setAll(!all)}>
          {all ? "Show less" : lines ? `${lines} lines, show all` : "There is more, show all"}
        </button>
      )}
    </div>
  );
}

// The request the agent waits for, above the composer. A plan shown in the
// side panel leaves only its title here.
export function Approval({ id, item, onAnswer, busy, planShown, onShowPlan, large, project, member }: {
  id: string; // of the session
  project?: string; // the one it belongs to
  member?: boolean; // the session is someone else's: only they change what outlives it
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
  const asks = item.project || item.automation;
  const plainNames = !!item.env || !!asks; // "Apply" says more than "Allow"
  const notMine = member && plainNames;
  const writing = useWriting(id); // then the keys belong to the message

  // Ctrl or Command with Enter or Backspace answers. Not while a message is
  // being written, where the same keys edit, nor right when the request shows up.
  // Not right when it shows up, when the keys may have been meant for something else.
  const since = useMemo(() => performance.now(), [item.requestId]); // eslint-disable-line react-hooks/exhaustive-deps
  const session = id;
  const by = (id?: string) => (e: KeyboardEvent) => {
    const t = e.target as HTMLElement;
    const field = t.matches("input, select, textarea, [contenteditable]");
    const idle = !field || (t.getAttribute("aria-label") === "Message" && !(t as HTMLTextAreaElement).value);
    if (!id || !idle || inOtherChat(e, session) || performance.now() - since < 400) return false;
    onAnswer(id);
  };
  useShortcut("allow", by(allow), !busy && !notMine && !!allow);
  useShortcut("deny", by(deny), !busy && !notMine && !!deny);

  return (
    <div role="group" aria-label="Approval needed" className="glass p-3" data-testid="permission">
      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
        {!large && <Badge status="waiting_permission">Needs approval</Badge>}
        {command !== undefined ? <span className="min-w-0">{typeof raw?.description === "string" && raw.description ? raw.description : "Run this command"}</span>
          : plan ? <span>Review the plan</span>
          : asks ? <span className="min-w-0">{item.tool.title}</span>
          : item.env ? <span className="min-w-0">Change the environment <span className="font-mono text-code">{item.env.environment}</span></span>
          : <span className="min-w-0 font-mono text-code [overflow-wrap:anywhere]">{item.tool.title || "Tool call"}</span>}
        {plan && !planShown && onShowPlan && (
          <Button size="sm" variant="ghost" className="ml-auto" onClick={onShowPlan}>{large ? "Read the whole plan" : "Open in panel"}</Button>
        )}
      </div>
      {item.env ? (
        <>
          {item.env.reason && <p className="mt-2 px-1 [overflow-wrap:anywhere]">{item.env.reason}</p>}
          <Clip className="max-h-96 phone:max-h-[calc(var(--app-height)*0.35)]"><EnvChangeBody change={item.env} /></Clip>
          <p className="mt-2 text-caption text-ink-soft">Applies to every session of this environment.</p>
        </>
      ) : asks ? (
        <>
          {asks.reason && <p className="mt-2 px-1 [overflow-wrap:anywhere]">{asks.reason}</p>}
          <Clip className="max-h-96 phone:max-h-[calc(var(--app-height)*0.35)]">{item.project ? <ProjectChangeBody project={project} change={item.project} /> : <AutomationBody a={item.automation!} />}</Clip>
        </>
      ) : plan && planShown ? planTitle && <p className="mt-2 px-1 text-lead">{planTitle}</p>
        : plan ? <div className="markdown mt-2.5 max-h-80 phone:max-h-[calc(var(--app-height)*0.35)] overflow-y-auto px-1"><Markdown remarkPlugins={[remarkGfm]} components={markdownParts}>{plan}</Markdown></div>
        : hasBody && (
          <Clip key={item.requestId} lines={diffs.length ? undefined : command?.split("\n").length} className="max-h-60 phone:max-h-[calc(var(--app-height)*0.25)]">
            {command !== undefined ? <><Command text={command} />{diffs.map((c, i) => <Diff key={i} c={c} />)}</> : <ToolBody tool={item.tool} />}
          </Clip>
        )}
      {item.why && <p className="mt-2 text-caption text-ink-soft">{item.why}</p>}
      {lasting.map((o) => <p key={o.option_id} className="mt-2 text-caption text-ink-soft [overflow-wrap:anywhere]">{o.name.toLowerCase().startsWith(shortName[o.kind].toLowerCase()) ? o.name : `${shortName[o.kind]}: ${o.name}`}</p>)}
      {notMine && <p className="mt-2 text-caption text-ink-soft">Only the project's owner can approve this.</p>}
      {large ? <LargeAnswers options={options} short={!!short && !plainNames} allow={allow} deny={deny} busy={busy || !!notMine} onAnswer={onAnswer} />
        : <div className="mt-3 flex flex-wrap justify-end gap-2">
        {options.map((o) => {
          const key = o.option_id === allow ? "allow" : o.option_id === deny ? "deny" : undefined;
          return (
            <Button key={o.option_id} size="sm" variant={o.kind === "allow_once" ? "primary" : "secondary"} disabled={busy || notMine} onClick={() => onAnswer(o.option_id)}
              className={short ? undefined : "h-auto! min-h-7 max-w-full py-1 text-left whitespace-normal!"}
              title={short ? o.name : undefined} aria-keyshortcuts={key && ariaKeys(key)}>
              {short && !plainNames ? shortName[o.kind] : o.name}
              {key && !writing && <span aria-hidden className={keyCls}>{keyCaps(shortcuts[key].keys)[0].join(mac ? "" : " ")}</span>}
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
