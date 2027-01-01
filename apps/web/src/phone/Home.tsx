import { useLayoutEffect, useRef, useState } from "react";
import { Link, useLocation } from "react-router";
import { PRMark } from "../components/Changes";
import { StorageNote } from "../components/Storage";
import { PlaceIcon } from "../components/rows";
import { Badge, cx, DoneMark, ErrorText, sendCls, SendIcon, Spinner, timeAgo } from "../components/ui";
import type { Session } from "../lib/api";
import { useLocal } from "../lib/cloud";
import { runCommand } from "../lib/keys";
import { useNewSession } from "../lib/newSession";
import { groups, inCloud, listed, repoNames, useSessions } from "../lib/sessions";
import { CloudNote } from "../pages/Session";
import { Bar, below, iconCls, MoreIcon, PlusIcon, SearchIcon } from "./Bar";
import { NewSessionSheet } from "./NewSession";
import { LinkRow, Sheet } from "./Sheet";

function SessionRow({ s, local }: { s: Session; local: boolean }) {
  const waiting = s.status === "waiting_permission";
  const busy = s.status === "running" || s.status === "starting";
  const pr = s.changes?.git?.find((r) => r.pr)?.pr;
  return (
    <Link to={`/sessions/${s.id}`} {...below("/")} className="flex min-h-16 items-center gap-3 px-4 py-2 transition-colors duration-150 active:bg-fill-hover">
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1.5 text-caption text-ink-soft">
          {local && <PlaceIcon cloud={inCloud(s)} />}
          <span className="truncate" data-testid="repos">{s.moved ? `On ${s.moved.name}` : repoNames(s).join(", ") || "No repository"}</span>
        </span>
        <span className={cx("block truncate text-title", !waiting && !s.unread && "font-normal!")}>{s.title || "New session"}</span>
        {waiting && <span className="block truncate text-caption text-warning-text">{s.step || "Needs your approval"}</span>}
        {s.workspace_status === "error" && <span className="mt-1 block"><Badge status="error">Broken</Badge></span>}
      </span>
      {pr && <PRMark pr={pr} />}
      {!waiting && <span className="shrink-0 text-caption text-ink-soft tabular-nums">{timeAgo(s.active_at).replace(" ago", "")}</span>}
      {waiting || busy ? <span aria-hidden className={cx("size-2 shrink-0 rounded-full", waiting ? "bg-warning-text" : "animate-live bg-live")} /> : s.unread && <DoneMark />}
    </Link>
  );
}

let scrolled = 0; // where the list was when a session was opened

// The first screen: every session, and a message box to start another.
export function Home() {
  const q = useSessions();
  const sessions = listed(q.data ?? []);
  const local = useLocal();
  const n = useNewSession();
  const opened = !!(useLocation().state as { folder?: string } | null)?.folder;
  const [sheet, setSheet] = useState<"new" | "more" | null>(opened ? "new" : null);
  const list = useRef<HTMLDivElement>(null);
  const there = !!q.data;
  useLayoutEffect(() => { if (there) list.current!.scrollTop = scrolled; }, [there]);
  return (
    <>
      <Bar className="pl-4">
        <h1 className="flex-1 text-heading">Sessions</h1>
        <button type="button" aria-label="Search" className={iconCls} onClick={() => runCommand("palette")}><SearchIcon /></button>
        <button type="button" aria-label="More" aria-haspopup="dialog" className={iconCls} onClick={() => setSheet("more")}><MoreIcon /></button>
      </Bar>
      <div ref={list} className="min-h-0 flex-1 overflow-y-auto pb-4" data-testid="session-list" onScroll={(e) => { scrolled = e.currentTarget.scrollTop; }}>
        <ErrorText error={q.error} />
        <div className="px-2"><CloudNote /><StorageNote /></div>
        {!q.data && !q.error && <p className="p-4 text-ink-soft"><Spinner /></p>}
        {q.data && sessions.length === 0 && <p className="px-4 py-5 text-prose">No sessions yet. <span className="text-ink-soft">Say below what the agent should work on.</span></p>}
        {groups.map((g) => {
          const found = sessions.filter(g.has);
          return found.length > 0 && (
            <section key={g.name}>
              <h2 className="flex justify-between px-4 pt-3.5 pb-1 text-caption font-medium text-ink-soft">{g.name}<span className="tabular-nums" aria-hidden>{found.length}</span></h2>
              {found.map((s) => <SessionRow key={s.id} s={s} local={local} />)}
            </section>
          );
        })}
      </div>
      <div className="shrink-0 px-3 pt-1 pb-2.5">
        <button type="button" aria-label="Start a new session" aria-haspopup="dialog" className="glass flex w-full items-center p-1 text-left" onClick={() => setSheet("new")}>
          <span className={iconCls}><PlusIcon /></span>
          <span className={cx("min-w-0 flex-1 truncate px-1 text-prose", !n.prompt && "text-ink-soft")}>{n.prompt || "Start a new session"}</span>
          <span aria-hidden className={cx(sendCls, !n.prompt && "bg-fill-hover! text-ink-soft!")}><SendIcon /></span>
        </button>
      </div>
      {sheet === "new" && <NewSessionSheet n={n} onClose={() => setSheet(null)} />}
      {sheet === "more" && (
        <Sheet title="More" onClose={() => setSheet(null)}>
          {!local && <LinkRow to="/automations" up="/" label="Automations" />}
          <LinkRow to="/settings" up="/" label="Settings" />
        </Sheet>
      )}
    </>
  );
}
