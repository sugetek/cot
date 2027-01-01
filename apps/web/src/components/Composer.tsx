import { useMutation, useQueryClient } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { del, post, type Command, type QueuedMessage } from "../lib/api";
import { attachedText } from "../lib/attachments";
import { useComposer } from "../lib/composer";
import { useGrow } from "../phone/field";
import { AttachButton, Attachments } from "./Attachments";
import { Quotes } from "./Quotes";
import { Button, Chevron, cx, ErrorText, floatCls, IconButton, quietStopCls, sendCls, SendIcon, Spinner, StopIcon, useToast } from "./ui";
import { ariaKeys, tip, useCommands, useShortcut } from "../lib/keys";

// Messages that wait for the agent, or that a stopped turn left behind.
export function Queue({ id, queue, running, onEdit }: { id: string; queue: QueuedMessage[]; running: boolean; onEdit: (m: QueuedMessage) => Promise<void> }) {
  const qc = useQueryClient();
  const toast = useToast();
  const act = useMutation({
    mutationFn: ({ what, m }: { what: "edit" | "send" | "remove"; m: QueuedMessage }) =>
      what === "edit" ? onEdit(m) : what === "send" ? post(`/sessions/${id}/queue/${m.id}/send`) : del(`/sessions/${id}/queue/${m.id}`),
    onError: (e) => toast((e as Error).message, "error"),
    onSettled: () => qc.invalidateQueries({ queryKey: ["session", id] }),
  });
  return (
    <section className="mb-2 rounded-tile px-3 py-2 shadow-hairline" aria-label="Waiting messages" data-testid="queue">
      <h2 className="text-caption text-ink-soft">{running ? "Sent when the agent is done" : "Not sent yet"}</h2>
      <ul>
        {queue.map((m) => (
          <li key={m.id} className="flex flex-wrap items-center gap-x-2">
            <span className="min-w-0 flex-1 basis-40 truncate" title={m.text}>{m.text}{(m.images || m.files) && <span className="text-ink-soft"> {attachedText(m)}</span>}</span>
            <span className="-mr-2 flex">
              <Button size="sm" variant="ghost" disabled={act.isPending} onClick={() => act.mutate({ what: "edit", m })}>Edit</Button>
              <Button size="sm" variant="ghost" disabled={act.isPending} onClick={() => act.mutate({ what: "remove", m })}>Remove</Button>
              <Button size="sm" variant="ghost" disabled={act.isPending} onClick={() => act.mutate({ what: "send", m })}>{running ? "Stop and send" : "Send"}</Button>
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

// float: over a side panel that takes the chat's space, in a card with the
// conversation, or as one line, which leaves out everything but the text.
export function Composer({ id, status, running, commands, queue, onStop, stopping, left, children, float, onOpen, asks, above = 0, lost, broken, news, mini, placeholder = "Message the agent (@ file, / command)" }: {
  id: string;
  status?: string;
  running: boolean;
  commands: Command[];
  queue: QueuedMessage[];
  onStop: () => void;
  stopping: boolean;
  left?: ReactNode; // beside the attach button
  children?: ReactNode; // options, left of the send button
  float?: "line" | "card";
  asks?: boolean; // an approval is open: it is what to press
  above?: number; // px: the height of what stands between the box and the thread
  lost?: boolean; // no connection
  broken?: boolean; // nothing can run here any more
  news?: boolean; // the line: an answer came that nobody saw
  mini?: boolean; // beside another chat
  placeholder?: string;
  onOpen?: () => void; // from the line to the card
}) {
  const line = float === "line";
  const { box, text, att, quotes, unquote, send, starting, submit, edit, empty, canStop, options, sel, accept, change, setAt, suggestKey } = useComposer({ id, status, running, commands });
  const write = () => box.current?.focus();
  useGrow(box, 192, line);
  useShortcut("compose", write, !mini);
  useCommands(mini ? [] : [{ id: "compose", label: "Write a message", group: "Message", keys: "compose", run: write }]);

  return (
    <div className={cx("@container/composer mx-auto w-full max-w-3xl", line ? "pt-2 pb-2.5" : float || mini ? "px-3 pt-2 pb-3" : "px-5 pt-2 pb-4")}>
      <div className="relative">
        {(send.error || att.error) && <div className="mb-2"><ErrorText error={send.error ?? att.error} /></div>}
        {queue.length > 0 && !starting && !line && <Queue id={id} queue={queue} running={running} onEdit={edit} />}
        {options.length > 0 && (
          <ul role="listbox" aria-label="Suggestions" style={{ marginBottom: above + 6 }} className={cx(floatCls, "absolute bottom-full left-0 z-20 w-full max-w-xl overflow-hidden p-1.5")}>
            {options.map((o, i) => (
              <li key={o.label} role="option" aria-selected={i === sel} className={cx("flex cursor-pointer gap-3 rounded-code px-2.5 py-1", i === sel ? "bg-fill-hover" : "hover:bg-fill")}
                onMouseDown={(e) => { e.preventDefault(); accept(o); }}>
                <span className="shrink-0 truncate font-mono text-code-small">{o.label}</span>
                <span className="truncate text-caption leading-4.5 text-ink-soft">{o.note}</span>
              </li>
            ))}
          </ul>
        )}
        <div className={cx("glass has-[textarea:focus-visible]:outline-1 has-[textarea:focus-visible]:-outline-offset-1 has-[textarea:focus-visible]:outline-ink-soft", line ? "glass-float flex flex-wrap items-end p-1.5" : "p-2")} {...att.drop}>
          <Attachments list={att.list} onRemove={att.remove} />
          <Quotes quotes={quotes} onRemove={unquote} />
          {line && <IconButton label={news ? "Open the chat: there is an answer" : "Open the chat"} className="relative mb-0.5" aria-expanded={false} onClick={() => { onOpen?.(); write(); }}><Chevron open={false} className="-rotate-90" />{news && <span aria-hidden data-testid="chat-news" className="absolute top-0.5 right-0.5 size-2 rounded-full bg-live" />}</IconButton>}
          <textarea
            ref={box}
            aria-label="Message"
            aria-keyshortcuts={ariaKeys("compose")}
            className={cx("resize-none px-2 text-prose outline-none", line ? "min-w-0 flex-1 py-1" : cx("max-h-60 w-full py-1.5", mini ? "min-h-9" : "min-h-14"))}
            rows={Math.min(8, Math.max(1, text.split("\n").length))}
            disabled={broken}
            placeholder={broken ? "This session cannot run any more" : starting ? "Setting up…" : status === "ended" ? "Send a message to continue…" : running ? "Add a message for when the agent is done" : placeholder}
            value={text}
            onChange={(e) => change(e.target.value, e.target.selectionStart)}
            onSelect={(e) => setAt(e.currentTarget.selectionStart)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return;
              if (suggestKey(e)) return;
              // With nothing to send, the key with Ctrl or Command answers an approval.
              if (e.key === "Enter" && !e.shiftKey && !((e.ctrlKey || e.metaKey) && empty)) {
                e.preventDefault();
                submit();
              }
              if (e.key === "Escape") e.currentTarget.blur();
            }}
          />
          <div className={cx("flex gap-1", line ? "items-center" : "items-end")}>
            {line ? queue.length > 0 && !starting && <Button size="sm" variant="ghost" onClick={onOpen}>{queue.length} waiting</Button>
              : <div className="flex min-w-0 flex-1 items-center gap-x-1"><AttachButton onFiles={att.add} />{left}<span className="ml-auto" />{children}</div>}
            {canStop ? (
              // The second click of a double click on Send must not stop the turn.
              <button key="stop" type="button" {...(running && tip("Stop the agent", "stop"))} aria-label="Stop" onClick={(e) => { if (e.detail < 2) onStop(); }} disabled={stopping || lost}
                className={asks ? quietStopCls : sendCls}>
                {stopping ? <Spinner className="size-3.5" /> : <StopIcon />}
              </button>
            ) : (
              <button key="send" type="button" aria-label={running ? "Send when the agent is done" : "Send"} onClick={submit} disabled={send.isPending || empty || broken}
                className={sendCls}>
                {send.isPending ? <Spinner className="size-3.5" /> : <SendIcon />}
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
