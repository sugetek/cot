import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { inOtherChat, useConversation, type PlanDoc } from "../lib/conversation";
import { useFloatingChat } from "../lib/floatingChat";
import { useFollow } from "../lib/follow";
import { tip, useCommands, useShortcut } from "../lib/keys";
import { Approval } from "./Approval";
import { Composer } from "./Composer";
import { GitActions } from "./GitActions";
import { MovedBar } from "./Handoff";
import { Announcer, BrokenNotice, markdownParts, Messages } from "./Messages";
import { AgentPicker, ContextMeter, OptionSelects } from "./Options";
import { PlanMeter } from "./PlanLimits";
import { Selectable } from "./Reply";
import { PanelBar } from "./SidePanel";
import { Badge, Chevron, CopyButton, cx, Empty, floatCls, IconButton, Spinner } from "./ui";

// The newest plan, in full and with room to read it.
export function PlanPanel({ plan }: { plan?: PlanDoc }) {
  return (
    <div className="flex h-full flex-col" data-testid="plan-panel">
      <PanelBar title="Plan">
        {plan?.pending && <Badge status="waiting_permission">Needs approval</Badge>}
        {plan && <CopyButton label="Copy the plan" text={() => plan.text} className="text-ink-soft hover:bg-fill hover:text-ink" />}
      </PanelBar>
      <div className="min-h-0 flex-1 overflow-y-auto px-4 pt-2 pb-8">
        {plan ? (
          <div className="markdown text-prose"><Markdown remarkPlugins={[remarkGfm]} components={markdownParts}>{plan.text}</Markdown></div>
        ) : (
          <Empty title="No plan yet.">When the agent proposes a plan, it shows here.</Empty>
        )}
      </div>
    </div>
  );
}

// What the agent does now.
function nowText(c: ReturnType<typeof useConversation>) {
  if (c.pendingPerm) return "Needs approval";
  if (c.status === "starting") return "Setting up…";
  if (c.running) return c.sess?.step || "Working…";
  return c.sess?.unread ? (c.sess.failure ? "Failed" : "Answered") : "";
}

export function Thread({ id, onPlan, planShown, onShowPlan, details, usageSlot, panelOpen, float, onFloat, mini, placeholder }: {
  id: string;
  details?: boolean; // shown beside the chat: they have the plan and context usage
  usageSlot?: HTMLElement | null; // where in the details
  panelOpen?: boolean; // a side panel narrows the chat: the composer leaves out usage
  // Told the newest plan, so that the page can show it beside the chat.
  onPlan?: (p: PlanDoc | undefined) => void;
  planShown?: boolean;
  onShowPlan?: () => void;
  // The panel takes the space of the chat, which floats over it: one line to
  // write in, or a card with the whole conversation.
  float?: "line" | "card";
  onFloat?: (to: "line" | "card") => void;
  mini?: boolean; // beside another chat: only to read, answer and write
  placeholder?: string;
}) {
  const c = useConversation(id);
  const { st, sess, conn, loaded, offline, lost, status, queue, running, pendingPerm, plan, answer, cancel, switchAgent, compact, hasCompact, canCompact, options } = c;
  const line = float === "line";
  const { scroller, away, onScroll, toEnd } = useFollow();
  const chat = useFloatingChat(float, onFloat);
  const write = () => { chat.open(); chat.root.current?.querySelector<HTMLElement>("textarea[aria-label=Message]")?.focus(); };
  useEffect(() => {
    onPlan?.(plan);
    return () => onPlan?.(undefined);
  }, [onPlan, plan?.text, plan?.requestId, plan?.pending]); // eslint-disable-line react-hooks/exhaustive-deps

  const broken = sess?.workspace_status === "error";
  const stop = () => { if (!cancel.isPending && !lost) cancel.mutate(); };
  const narrow = !!float || mini;
  useShortcut("stop", (e) => inOtherChat(e, id) ? false : stop(), running || status === "starting");
  // The approval's height: the suggestions of the message box open above it.
  const asks = useRef<HTMLDivElement>(null);
  const [above, setAbove] = useState(0);
  useEffect(() => {
    const el = asks.current;
    if (!el) return setAbove(0);
    const o = new ResizeObserver(() => setAbove(el.offsetHeight + 8));
    o.observe(el);
    return () => o.disconnect();
  }, [!!pendingPerm, line]); // eslint-disable-line react-hooks/exhaustive-deps

  useCommands(mini ? [] : [
    ...(running ? [{ id: "stop", keys: "stop" as const, label: "Stop the agent", group: "Message", run: () => cancel.mutate() }] : []),
    ...(canCompact ? [{ id: "compact", label: "Compact the conversation", group: "Message", run: () => compact.mutate() }] : []),
  ]);

  const meters = !sess?.member && (
    <>
      <PlanMeter harness={sess?.harness} inline={details} />
      <ContextMeter
        inline={details}
        usage={st.usage ?? sess?.usage}
        busy={running || status === "starting" || compact.isPending}
        onCompact={hasCompact ? () => compact.mutate() : undefined}
      />
    </>
  );

  const now = line && nowText(c);
  return (
    <div ref={chat.root} data-thread={id} data-testid={float ? "floating-chat" : mini ? "thread-chat" : undefined} data-chat={float}
      className={cx("flex flex-col", !float ? "h-full" : "pointer-events-auto relative w-[min(40rem,calc(100%-1.5rem))]", float === "card" && "box box-float mb-2.5 h-[min(38rem,calc(100%-4rem))]")}
      onFocus={(e) => { if (float && e.target.matches("textarea[aria-label=Message]")) chat.open(); }}
      onKeyDown={(e) => {
        // A menu or the suggestions in it take the key first.
        if (float !== "card" || e.key !== "Escape" || e.defaultPrevented) return;
        e.preventDefault();
        chat.close();
      }}>
      <Announcer c={c} />
      {details && usageSlot && createPortal(meters, usageSlot)}
      {float === "card" && (
        <div className="flex min-h-10 items-center pr-2 pl-4">
          <h2 className="text-title">Chat</h2>
          <IconButton label="Make the chat one line" className="ml-auto" aria-expanded onClick={chat.close}><Chevron open /></IconButton>
        </div>
      )}
      {now && (
        // Beside the line, where the window has the room.
        <button type="button" className="absolute right-full bottom-5 mr-4 hidden max-w-[calc((100cqw-40rem)/2-2rem)] truncate text-caption text-ink-soft transition-colors duration-150 hover:text-ink @min-[62rem]/float:block"
          data-testid="chat-now" {...tip("Open the chat")} onClick={write}>{now}</button>
      )}
      {/* Behind the line it keeps the size it has in the card, unseen, and so its place. */}
      <div inert={line} className={line ? "invisible absolute inset-x-0 bottom-0 h-96" : "relative min-h-0 flex-1"}>
      <div
        ref={scroller}
        // Following the end and the browser's own anchoring would fight.
        className={cx("h-full overflow-y-auto [scrollbar-gutter:stable_both-edges]", !away && "[overflow-anchor:none]")}
        onScroll={onScroll}
      >
        <Selectable session={id} off={line || broken || !sess || !!sess.moved} className={cx("mx-auto flex max-w-3xl flex-col gap-3 pb-16", narrow ? "px-4 pt-2" : "px-5 pt-6")}>
          {broken && sess && !line && <BrokenNotice s={sess} />}
          <Messages id={id} c={c} />
        </Selectable>
      </div>
      {/* Floats over the messages; the space below the last one keeps it readable. */}
      <div className="pointer-events-none absolute inset-x-0 bottom-0 @container">
      {/* "Jump to latest" is centered, and moves right if the left side needs the room. */}
      <div className={cx("mx-auto grid w-full max-w-3xl items-end gap-2 pb-2", narrow ? "px-3" : "px-5", away && "grid-cols-[1fr_auto_1fr]")}>
      {away && (
        <button type="button" className={cx(floatCls, "pointer-events-auto col-start-2 row-start-1 inline-flex h-8 items-center gap-1.5 rounded-pill! px-3.5 text-label font-normal")}
          onClick={toEnd}>
          Jump to latest <Chevron open className="-mr-0.5" />
        </button>
      )}
      {!running && status !== "starting" && sess && !sess.moved && !mini && sess.project_role !== "coordinator" && <GitActions s={sess} details={details} />}
      </div>
      </div>
      </div>

      {/* An empty conversation says by itself that it loads. */}
      {(pendingPerm || (offline && !lost && (loaded || conn === "error"))) && (
        <div ref={asks} className={cx("mx-auto w-full max-w-3xl pt-1", !line && (narrow ? "px-3" : "px-5"))}>
          {offline && !lost && (
            <p className={cx("flex items-center gap-1.5 text-caption text-ink-soft", line ? cx(floatCls, "w-fit rounded-control! px-2.5 py-1") : "pb-2")}>
              {conn === "error" ? "This session no longer exists." : <><Spinner className="size-3" /> Reconnecting…</>}
            </p>
          )}
          {pendingPerm && <Approval id={id} project={sess?.project_id} member={sess?.member} item={pendingPerm} busy={answer.isPending || !!lost} planShown={planShown} onShowPlan={onShowPlan} onAnswer={(o) => answer.mutate({ request_id: pendingPerm.requestId, option_id: o })} />}
        </div>
      )}
      {sess?.moved ? <MovedBar s={sess} /> : <Composer
        id={id}
        status={status}
        running={running}
        commands={st.commands}
        queue={queue}
        onStop={stop}
        above={above}
        lost={!!lost}
        broken={broken}
        news={line && !!sess?.unread}
        stopping={cancel.isPending}
        float={float}
        onOpen={chat.open}
        mini={mini}
        placeholder={placeholder}
        left={!mini && !sess?.member && <OptionSelects part="mode" {...options} />}
      >
        {!mini && !details && !panelOpen && meters}
        {!mini && !sess?.member && <AgentPicker harness={sess?.harness} disabled={running || status === "starting" || switchAgent.isPending} onPick={(h) => switchAgent.mutate(h)} />}
        {!mini && !sess?.member && <OptionSelects part="options" {...options} />}
      </Composer>}
    </div>
  );
}
