import { useEffect, useRef, useState } from "react";
import { Terminal as XTerm } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { WebLinksAddon } from "@xterm/addon-web-links";
import { terminalURL, type TerminalKind } from "../lib/api";
import { useShared } from "../lib/cloud";
import { onThemeChange, terminalTheme } from "../lib/theme";
import { Button, cx } from "./ui";
import { AddToMessage, type PickEnd } from "./Quotes";
import { PanelBar } from "./SidePanel";
import { forCot } from "../lib/keys";

// Links that programs print open in a new tab, web addresses only.
function openLink(_: MouseEvent, uri: string) {
  if (/^https?:\/\//i.test(uri)) window.open(uri, "_blank", "noopener,noreferrer");
}

const RETRIES = 8;

type TermKey = { name: string; label?: string; send?: string; arrow?: "A" | "B" | "C" | "D"; ctrl?: boolean };
const termKeys: TermKey[] = [
  { name: "Esc", send: "\x1b" }, { name: "Tab", send: "\t" }, { name: "Ctrl", ctrl: true },
  { name: "Left", label: "←", arrow: "D" }, { name: "Up", label: "↑", arrow: "A" }, { name: "Down", label: "↓", arrow: "B" }, { name: "Right", label: "→", arrow: "C" },
  { name: "Pipe", label: "|", send: "|" }, { name: "Tilde", label: "~", send: "~" },
];
// What Ctrl makes of a letter and of [ \ ] ^ _.
const withCtrl = (d: string) => (/^[a-z@[\\\]^_]$/i.test(d) ? String.fromCharCode(d.toUpperCase().charCodeAt(0) & 31) : d);

// A browser terminal over cotd's WebSocket PTY bridge. The shell of a session
// keeps running when this closes; the next one continues it. A sign-in
// ("login") runs once; onExit gets its exit code.
// With a title it is a side panel, which says only what is wrong.
// A connection that only got lost, as when a phone sleeps, comes back by itself.
// keys: shows the keys that a phone's keyboard lacks.
export function Terminal({ kind, name, root, title, keys, onExit }: { kind: TerminalKind; name: string; root?: boolean; title?: string; keys?: boolean; onExit?: (code: number) => void }) {
  const el = useRef<HTMLDivElement>(null);
  const { cloud } = useShared();
  const [state, setState] = useState<"connecting" | "open" | "closed">("connecting");
  const [reason, setReason] = useState("");
  const [gen, setGen] = useState(0);
  const tries = useRef(0); // to reconnect, since the last time it worked
  const type = useRef<(key: TermKey) => void>(() => {});
  const [pick, setPick] = useState(""); // what is selected
  const [pickEnd, setPickEnd] = useState<PickEnd | null>(null);
  const [ctrl, setCtrl] = useState(false); // for the next key
  const ctrlRef = useRef(ctrl);
  ctrlRef.current = ctrl;
  const onExitRef = useRef(onExit);
  onExitRef.current = onExit;

  useEffect(() => {
    const term = new XTerm({
      cursorBlink: true,
      fontFamily: "ui-monospace, monospace",
      fontSize: 13,
      lineHeight: 1.3,
      theme: terminalTheme(),
      scrollback: 5000,
      linkHandler: { activate: openLink, allowNonHttpProtocols: false },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.loadAddon(new WebLinksAddon(openLink));
    term.open(el.current!);
    // Cot's own keys go past the shell, to close the panel for example.
    term.attachCustomKeyEventHandler((e) => !forCot(e));
    fit.fit();
    // xterm measures the font once: set it when it is there.
    let gone = false;
    const font = '13px "JetBrains Mono"';
    Promise.all([document.fonts.load(font), document.fonts.load(`bold ${font}`)]).catch(() => {}).then(() => {
      if (gone) return;
      term.options.fontFamily = '"JetBrains Mono", ui-monospace, monospace';
      fit.fit();
    });
    const stopTheme = onThemeChange(() => { term.options.theme = terminalTheme(); });
    setState("connecting");
    const ws = new WebSocket(terminalURL(kind, name, term.cols, term.rows, root, cloud));
    ws.binaryType = "arraybuffer";
    const enc = new TextEncoder();
    ws.onopen = () => {
      tries.current = 0;
      setState("open");
      if (!keys) term.focus(); // it would bring up the keyboard
      ws.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
    };
    // A session's terminal first sends its earlier output. Programs may have
    // asked the terminal something in it: do not answer again.
    let live = kind !== "sessions";
    ws.onmessage = (e) => term.write(e.data instanceof ArrayBuffer ? new Uint8Array(e.data) : e.data, () => { live = true; });
    ws.onclose = (e) => {
      if (gone) return;
      setState("closed");
      setReason(e.reason || (e.code === 1006 ? "connection lost" : ""));
      const exit = /^exit (\d+)$/.exec(e.reason);
      if (exit) onExitRef.current?.(Number(exit[1]));
      // No reason given: the connection got lost. The shell is still there.
      if (kind === "sessions" && !e.reason && tries.current < RETRIES) {
        setState("connecting");
        retry = window.setTimeout(again, Math.min(8000, 500 * 2 ** tries.current));
        return;
      }
      term.write("\r\n\x1b[2m[terminal closed]\x1b[0m\r\n");
    };
    let retry = 0;
    const again = () => { tries.current++; setGen((g) => g + 1); };
    // Awake or online again: no need to wait for the next try.
    const wake = () => { if (retry && !document.hidden) { clearTimeout(retry); retry = 0; again(); } };
    document.addEventListener("visibilitychange", wake);
    window.addEventListener("online", wake);
    const send = (d: string) => { if (live && ws.readyState === WebSocket.OPEN) ws.send(enc.encode(d)); };
    const data = term.onData((d) => {
      if (ctrlRef.current && d.length === 1) { setCtrl(false); d = withCtrl(d); }
      send(d);
    });
    type.current = (k) => {
      // Programs such as vim ask for another form of the arrows.
      const d = k.arrow ? `\x1b${term.modes.applicationCursorKeysMode ? "O" : "["}${k.arrow}` : k.send!;
      if (ctrlRef.current) { setCtrl(false); send(k.arrow ? `\x1b[1;5${k.arrow}` : withCtrl(d)); } else send(d);
      term.scrollToBottom();
    };
    const select = term.onSelectionChange(() => {
      setPick(term.getSelection().split("\n").map((l) => l.trimEnd()).join("\n").trim());
      placePick();
    });
    const placePick = () => {
      const end = term.getSelectionPosition()?.end;
      const screen = el.current?.querySelector(".xterm-screen")?.getBoundingClientRect();
      if (!end || !screen) return setPickEnd(null);
      const line = screen.height / term.rows;
      const top = screen.top + (end.y - term.buffer.active.viewportY) * line;
      setPickEnd({ x: screen.left + end.x * (screen.width / term.cols), top, bottom: top + line });
    };
    const scroll = term.onScroll(placePick);
    const resize = term.onResize(({ cols, rows }) => {
      if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: "resize", cols, rows }));
    });
    const ro = new ResizeObserver(() => {
      try {
        fit.fit();
      } catch {
        /* element hidden */
      }
    });
    ro.observe(el.current!);
    return () => {
      gone = true;
      clearTimeout(retry);
      document.removeEventListener("visibilitychange", wake);
      window.removeEventListener("online", wake);
      stopTheme();
      ro.disconnect();
      data.dispose();
      select.dispose();
      scroll.dispose();
      setPick("");
      resize.dispose();
      ws.close();
      term.dispose();
    };
  }, [kind, name, root, gen, keys]);

  const n = pick.split("\n").length;
  const status = state === "open" ? null : state === "connecting" ? (tries.current ? "Reconnecting…" : "Connecting…") : `Disconnected${reason ? ` (${reason})` : ""}`;
  const again = state === "closed" && <Button size="sm" className="ml-auto" onClick={() => { tries.current = 0; setGen((g) => g + 1); }}>{kind === "login" ? "Start again" : reason.startsWith("exit") ? "New terminal" : "Reconnect"}</Button>;
  return (
    <div className="flex h-full flex-col">
      {title ? (
        <PanelBar title={title}>
          {status && <span className="truncate text-caption text-ink-soft phone:max-w-28">{status}</span>}
          {again}
        </PanelBar>
      ) : (
        <div className="flex min-h-11 items-center gap-3 py-1.5 pr-2 pl-4 text-caption text-ink-soft">
          <span>
            {status ?? <><span className="text-live" aria-hidden>●</span> Connected</>}
            {kind !== "login" && <span className="ml-3">{root ? "root" : "dev"}</span>}
          </span>
          {again}
        </div>
      )}
      <div className="relative flex min-h-0 flex-1 flex-col">
      <div className="mx-1.5 mb-1.5 min-h-0 flex-1 overflow-hidden rounded-tile bg-terminal shadow-machine phone:m-0 phone:rounded-none phone:shadow-none" ref={el} data-testid="terminal" data-state={state} />
      {pick && kind === "sessions" && !keys && <AddToMessage session={name} quote={{ label: `Terminal, ${n} line${n === 1 ? "" : "s"}`, where: "From the terminal:", text: pick }} at={pickEnd} />}
      </div>
      {keys && (
        <div className="flex shrink-0 border-t border-line bg-canvas px-1 py-1" role="toolbar" aria-label="Keys">
          {termKeys.map((k) => (
            // The terminal keeps the focus, and so the keyboard stays.
            <button key={k.name} type="button" aria-label={k.name} aria-pressed={k.ctrl ? ctrl : undefined} disabled={state !== "open"} onPointerDown={(e) => e.preventDefault()} onMouseDown={(e) => e.preventDefault()}
              onClick={() => (k.ctrl ? setCtrl(!ctrl) : type.current(k))}
              className={cx("h-11 min-w-0 flex-1 rounded-control font-mono text-code-small transition-colors duration-150 active:bg-fill-hover disabled:opacity-45", k.ctrl && ctrl && "bg-action text-on-action")}>{k.label ?? k.name}</button>
          ))}
        </div>
      )}
    </div>
  );
}
