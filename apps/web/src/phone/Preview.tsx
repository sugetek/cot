import { useState } from "react";
import { PreviewBody } from "../components/Preview";
import { cx, inputCls } from "../components/ui";
import type { Session } from "../lib/api";
import { usePreview } from "../lib/usePreview";
import { Back, Bar, iconCls, MoreIcon } from "./Bar";
import { Row, Sheet } from "./Sheet";

// The app gets the whole screen under one bar, which holds its address.
export function PreviewScreen({ s }: { s: Session }) {
  const p = usePreview(s);
  const [more, setMore] = useState(false);
  const act = (f: () => void) => () => { setMore(false); f(); };
  return (
    <div className="flex h-full flex-col" data-testid="preview">
      <Bar>
        <Back to={`/sessions/${s.id}`} />
        <h1 className="sr-only">Preview</h1>
        <form className="min-w-0 flex-1" onSubmit={(e) => { p.submit(e); (document.activeElement as HTMLElement | null)?.blur(); }}>
          <input aria-label="Address" aria-invalid={p.bad || undefined} placeholder="localhost:3000" inputMode="url" enterKeyHint="go" autoCapitalize="off" autoCorrect="off" spellCheck={false}
            className={cx(inputCls, "font-mono")} value={p.text} onChange={(e) => p.edit(e.target.value)} onFocus={(e) => e.target.select()} />
        </form>
        <button type="button" aria-label="More" aria-haspopup="dialog" className={iconCls} onClick={() => setMore(true)}><MoreIcon /></button>
      </Bar>
      <div className="flex min-h-0 flex-1 flex-col pt-2 has-[iframe]:pt-0"><PreviewBody p={p} /></div>
      {more && (
        <Sheet title="Preview" onClose={() => setMore(false)}>
          <Row label="Back in the app" disabled={!p.back} onClick={act(p.goBack)} />
          <Row label="Reload" disabled={!p.now || p.loading} onClick={act(() => p.go(p.now!))} />
          <Row label="Open in a browser tab" disabled={!p.outside} onClick={act(p.openOutside)} />
          <Row label="Other app" disabled={!p.now} onClick={act(p.close)} />
        </Sheet>
      )}
    </div>
  );
}
