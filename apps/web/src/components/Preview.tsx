import type { Session } from "../lib/api";
import { usePreview } from "../lib/usePreview";
import { PanelBar } from "./SidePanel";
import { Button, cx, ErrorText, IconButton, inputCls, Spinner } from "./ui";

const icon = { className: "size-3.5", viewBox: "0 0 16 16", fill: "none", stroke: "currentColor", strokeWidth: 1.4, strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": true } as const;

// Shows a web app that runs in the session.
export function PreviewPanel({ s }: { s: Session }) {
  const p = usePreview(s);
  const { now, back, text, bad, outside, loading, go, submit, close, goBack, edit, openOutside } = p;
  return (
    <div className="flex h-full flex-col" data-testid="preview">
      <PanelBar title="Preview">
        {now && <Button size="sm" className="ml-auto" onClick={close}>Other app</Button>}
      </PanelBar>
      <form className="flex items-center gap-0.5 px-2 pb-1.5" onSubmit={submit}>
        <IconButton label="Back" disabled={!back} onClick={goBack}>
          <svg {...icon}><path d="M13 8H3M7 4 3 8l4 4" /></svg>
        </IconButton>
        <IconButton label="Reload" disabled={!now || loading} onClick={() => now && go(now)}>
          <svg {...icon}><path d="M13 8a5 5 0 1 1-1.5-3.5L13 6M13 3v3h-3" /></svg>
        </IconButton>
        <input aria-label="Address" aria-invalid={bad || undefined} placeholder="localhost:3000" autoCapitalize="off" autoCorrect="off" spellCheck={false}
          className={cx(inputCls, "mx-1 min-w-0 flex-1 py-1! font-mono text-code-small")} value={text}
          onChange={(e) => edit(e.target.value)} onFocus={(e) => e.target.select()} />
        <IconButton label="Open in a browser tab" disabled={!outside} onClick={openOutside}>
          <svg {...icon}><path d="M9 3h4v4M13 3 7.5 8.5M11 9.5V12a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1h2.5" /></svg>
        </IconButton>
      </form>
      <PreviewBody p={p} />
    </div>
  );
}

// Everything under the address: the app, or the apps to choose from.
export function PreviewBody({ p: { s, frame, shown, now, bad, error, ports, go, retry } }: { p: ReturnType<typeof usePreview> }) {
  return (
    <>
      {bad && <p role="alert" className="px-4 pb-2 text-caption text-danger-text">Enter an address in this session, such as localhost:3000. Other sites do not open here.</p>}
      {error ? (
        <div className="space-y-2 px-4 py-1.5"><ErrorText error={error} /><Button size="sm" onClick={retry}>Try again</Button></div>
      ) : shown && now ? (
        <div className="min-h-0 flex-1 border-t border-line">
        <iframe key={shown.gen} ref={frame} title="Preview of the app" src={shown.origin + shown.at.path} data-testid="preview-frame"
          // Everything an app needs, except moving Cot's own page.
          sandbox="allow-scripts allow-same-origin allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads"
          allow="clipboard-write; fullscreen"
          // As in a browser tab, a page without colours is black on white.
          style={{ colorScheme: "light", background: "Canvas" }}
          className="block h-full w-full" />
        </div>
      ) : now || !ports.data ? (
        <p className="flex items-center gap-2 px-4 py-1.5 text-ink-soft"><Spinner /> {s.workspace_status === "running" ? "Looking for apps…" : "Opening the environment…"}</p>
      ) : ports.data.length === 0 ? (
        <p className="px-4 py-1.5">No app is running yet. <span className="text-ink-soft">Start one in the terminal, or ask the agent to. It shows here once it listens on a port.</span></p>
      ) : (
        <div className="min-h-0 flex-1 space-y-2 overflow-y-auto px-4 py-1.5">
          <p>Choose an app. <span className="text-ink-soft">These ports are open in the session; some may be databases or other services.</span></p>
          <div className="flex flex-wrap gap-2">
            {ports.data.map((p) => <Button key={p} size="sm" className="font-mono" onClick={() => go({ port: p, path: "/" })}>localhost:{p}</Button>)}
          </div>
        </div>
      )}
    </>
  );
}
