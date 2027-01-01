import { useEffect } from "react";
import { createPortal } from "react-dom";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { useConversation, type PlanDoc } from "../lib/conversation";
import { useFollow } from "../lib/follow";
import { useCommands } from "../lib/keys";
import { Approval } from "./Approval";
import { Composer } from "./Composer";
import { GitActions } from "./GitActions";
import { MovedBar } from "./Handoff";
import { markdownParts, Messages } from "./Messages";
import { AgentPicker, ContextMeter, OptionSelects } from "./Options";
import { PlanMeter } from "./PlanLimits";
import { PanelBar } from "./SidePanel";
import { Badge, Chevron, CopyButton, cx, Empty, floatCls, Spinner } from "./ui";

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

export function Thread({ id, onPlan, planShown, onShowPlan, details, usageSlot, panelOpen }: {
  id: string;
  details?: boolean; // shown beside the chat: they have the plan and context usage
  usageSlot?: HTMLElement | null; // where in the details
  panelOpen?: boolean; // a side panel narrows the chat: the composer leaves out usage
  // Told the newest plan, so that the page can show it beside the chat.
  onPlan?: (p: PlanDoc | undefined) => void;
  planShown?: boolean;
  onShowPlan?: () => void;
}) {
  const c = useConversation(id);
  const { st, sess, conn, loaded, offline, status, queue, running, pendingPerm, plan, answer, cancel, switchAgent, compact, hasCompact, canCompact, options } = c;
  const { scroller, away, onScroll, toEnd } = useFollow();
  useEffect(() => {
    onPlan?.(plan);
    return () => onPlan?.(undefined);
  }, [onPlan, plan?.text, plan?.requestId, plan?.pending]); // eslint-disable-line react-hooks/exhaustive-deps

  useCommands([
    ...(running ? [{ id: "stop", label: "Stop the agent", group: "Message", run: () => cancel.mutate() }] : []),
    ...(canCompact ? [{ id: "compact", label: "Compact the conversation", group: "Message", run: () => compact.mutate() }] : []),
  ]);

  const meters = (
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

  return (
    <div className="flex h-full flex-col">
      {details && usageSlot && createPortal(meters, usageSlot)}
      <div className="relative min-h-0 flex-1">
      <div
        ref={scroller}
        // Following the end and the browser's own anchoring would fight.
        className={cx("h-full overflow-y-auto [scrollbar-gutter:stable_both-edges]", !away && "[overflow-anchor:none]")}
        onScroll={onScroll}
      >
        <div className="mx-auto flex max-w-3xl flex-col gap-3 px-5 pt-6 pb-16">
          <Messages id={id} c={c} />
        </div>
      </div>
      {/* Floats over the messages; the space below the last one keeps it readable. */}
      <div className="pointer-events-none absolute inset-x-0 bottom-0 @container">
      {/* "Jump to latest" is centered, and moves right if the left side needs the room. */}
      <div className={cx("mx-auto grid w-full max-w-3xl items-end gap-2 px-3 pb-2 sm:px-5", away && "grid-cols-[1fr_auto_1fr]")}>
      {away && (
        <button type="button" className={cx(floatCls, "pointer-events-auto col-start-2 row-start-1 inline-flex h-8 items-center gap-1.5 rounded-pill! px-3.5 text-label font-normal")}
          onClick={toEnd}>
          Jump to latest <Chevron open className="-mr-0.5" />
        </button>
      )}
      {!running && status !== "starting" && sess && !sess.moved && <GitActions s={sess} details={details} />}
      </div>
      </div>
      </div>

      {(pendingPerm || offline) && (
        <div className="mx-auto w-full max-w-3xl px-3 pt-1 sm:px-5">
          {offline && (
            <p className="flex items-center gap-1.5 pb-2 text-caption text-ink-soft">
              {conn === "error" ? "This session no longer exists." : <><Spinner className="size-3" /> {loaded ? "Reconnecting…" : "Loading the conversation…"}</>}
            </p>
          )}
          {pendingPerm && <Approval item={pendingPerm} busy={answer.isPending} planShown={planShown} onShowPlan={onShowPlan} onAnswer={(o) => answer.mutate({ request_id: pendingPerm.requestId, option_id: o })} />}
        </div>
      )}
      {sess?.moved ? <MovedBar s={sess} /> : <Composer
        id={id}
        status={status}
        running={running}
        commands={st.commands}
        queue={queue}
        onStop={() => cancel.mutate()}
        stopping={cancel.isPending}
        left={<OptionSelects part="mode" {...options} />}
      >
        {!details && !panelOpen && meters}
        <AgentPicker harness={sess?.harness} disabled={running || status === "starting" || switchAgent.isPending} onPick={(h) => switchAgent.mutate(h)} />
        <OptionSelects part="options" {...options} />
      </Composer>}
    </div>
  );
}
