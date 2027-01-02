import { useRef, useState, type ReactNode } from "react";
import { Attachments } from "../components/Attachments";
import { Quotes } from "../components/Quotes";
import { Queue } from "../components/Composer";
import { Chevron, cx, ErrorText, floatCls, stopCls, sendCls, SendIcon, Spinner, StopIcon } from "../components/ui";
import type { QueuedMessage, Command } from "../lib/api";
import { phoneAccept } from "../lib/attachments";
import { useComposer } from "../lib/composer";
import { useShortcut } from "../lib/keys";
import { iconCls, PlusIcon } from "./Bar";
import { sends, useGrow } from "./field";
import { Row, Sheet } from "./Sheet";

// One line until there is more to write. What a message rarely needs, such as
// files or another model, is behind "+".
export function Composer({ id, status, running, steering, commands, queue, onStop, stopping, lost, broken, placeholder = "Message the agent", children }: {
  id: string; status?: string; running: boolean; steering?: boolean; commands: Command[]; queue: QueuedMessage[]; onStop: () => void; stopping: boolean;
  lost?: boolean; broken?: boolean; // as in the desktop's
  placeholder?: string;
  children?: ReactNode; // rows under "+"
}) {
  const { box, text, att, quotes, unquote, send, starting, submit, edit, empty, canStop, options, sel, accept, change, setAt, suggestKey } = useComposer({ id, status, running, commands });
  const [more, setMore] = useState(false);
  const [waiting, setWaiting] = useState(false);
  const files = useRef<HTMLInputElement>(null);
  useGrow(box, 176);
  useShortcut("compose", () => box.current?.focus());
  // The answer needs the room that the keyboard takes.
  const go = () => { submit(); if (matchMedia("(pointer: coarse)").matches) box.current?.blur(); };
  return (
    <div className="shrink-0 px-3 pt-1 pb-2.5">
      <div className="relative">
        {(send.error || att.error) && <div className="mb-2"><ErrorText error={send.error ?? att.error} /></div>}
        {queue.length > 0 && !starting && (
          <button type="button" aria-haspopup="dialog" className="mb-1.5 flex min-h-11 w-full items-center rounded-tile px-3 text-left text-ink-soft shadow-hairline active:bg-fill-hover" onClick={() => setWaiting(true)}>
            <span className="min-w-0 flex-1 truncate">{queue.length === 1 ? "1 message waiting" : `${queue.length} messages waiting`}</span><Chevron open={false} />
          </button>
        )}
        {options.length > 0 && (
          <ul role="listbox" aria-label="Suggestions" className={cx(floatCls, "absolute bottom-full left-0 z-20 mb-1.5 max-h-60 w-full overflow-y-auto p-1.5")}>
            {options.map((o, i) => (
              <li key={o.label} role="option" aria-selected={i === sel} className={cx("flex min-h-11 flex-col justify-center rounded-code px-2.5 py-1", i === sel && "bg-fill")}
                // Before the box loses the focus, and the keyboard goes.
                onPointerDown={(e) => e.preventDefault()} onMouseDown={(e) => e.preventDefault()} onClick={() => accept(o)}>
                <span className="truncate font-mono text-code-small">{o.label}</span>
                {o.note && <span className="truncate text-caption text-ink-soft">{o.note}</span>}
              </li>
            ))}
          </ul>
        )}
        <div className="box p-1 has-[textarea:focus-visible]:outline-1 has-[textarea:focus-visible]:-outline-offset-1 has-[textarea:focus-visible]:outline-field" {...att.drop}>
          <Attachments list={att.list} onRemove={att.remove} />
          <Quotes quotes={quotes} onRemove={unquote} />
          <div className="flex items-end">
            <button type="button" aria-label="Files and options" aria-haspopup="dialog" className={cx(iconCls, "rounded-pill!")} onClick={() => setMore(true)}><PlusIcon /></button>
            <textarea ref={box} aria-label="Message" rows={1} enterKeyHint="enter" className="min-h-11 min-w-0 flex-1 resize-none bg-transparent px-1 py-2.5 text-prose leading-6 outline-none"
              disabled={broken} placeholder={broken ? "This session cannot run any more" : starting ? "Setting up…" : running ? (steering ? "Add a message" : "Add a message for later") : placeholder}
              value={text} onChange={(e) => change(e.target.value, e.target.selectionStart)} onSelect={(e) => setAt(e.currentTarget.selectionStart)}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || suggestKey(e)) return;
                if (sends(e) && !((e.ctrlKey || e.metaKey) && empty)) { e.preventDefault(); go(); }
              }} />
            {canStop ? (
              // The second tap of a double tap on Send must not stop the turn.
              <button key="stop" type="button" aria-label="Stop" disabled={stopping || lost} className={stopCls} onClick={(e) => { if (e.detail < 2) onStop(); }}>{stopping ? <Spinner /> : <StopIcon />}</button>
            ) : (
              <button key="send" type="button" aria-label={!running ? "Send" : steering ? "Send at the next step" : "Send when the agent is done"} disabled={send.isPending || empty || broken} className={sendCls} onClick={go}>{send.isPending ? <Spinner /> : <SendIcon />}</button>
            )}
          </div>
        </div>
      </div>
      {/* Outside the sheet, which closes before the files come. */}
      <FileInput input={files} onFiles={att.add} />
      {waiting && queue.length > 0 && (
        <Sheet title="Waiting messages" onClose={() => setWaiting(false)}>
          <div className="px-1"><Queue id={id} queue={queue} running={running} steering={steering} onEdit={async (m) => { await edit(m); setWaiting(false); }} /></div>
        </Sheet>
      )}
      {more && (
        <Sheet title="Files and options" onClose={() => setMore(false)}>
          <Row label="Add files" onClick={() => { files.current?.click(); setMore(false); }} />
          {children}
        </Sheet>
      )}
    </div>
  );
}

export function FileInput({ input, onFiles }: { input: React.RefObject<HTMLInputElement | null>; onFiles: (f: File[]) => void }) {
  return <input ref={input} type="file" hidden multiple accept={phoneAccept} data-testid="file-input"
    onChange={(e) => { onFiles([...(e.target.files ?? [])]); e.target.value = ""; }} />;
}
