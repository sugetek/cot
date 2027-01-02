import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { Overview } from "../components/Projects";
import { Spinner } from "../components/ui";
import { get, type Project, type Session } from "../lib/api";
import { projectNote, useProjectActions } from "../lib/projects";
import { OverviewIcon, ProjectNotice, WithProject } from "../pages/Projects";
import { Back, BackFromProject, Bar, below, iconCls } from "./Bar";
import { View } from "./Session";
import { LinkRow, Row } from "./Sheet";

// The conversation of a project. How its threads stand is a screen of its own.
export function ProjectScreen() {
  return <WithProject>{(p) => <Conversation key={p.id} p={p} />}</WithProject>;
}

function Conversation({ p }: { p: Project }) {
  const home = `/projects/${p.id}`;
  const act = useProjectActions(p.id);
  const q = useQuery({ queryKey: ["session", p.session_id], queryFn: () => get<Session>(`/sessions/${p.session_id}`), enabled: !!p.session_id, refetchInterval: 5000 });
  const count = p.needs + (p.starts ?? []).filter((s) => s.state === "suggested").length;
  const button = (
    <Link to={`${home}/overview`} {...below(home)} aria-label={count ? `Overview, ${count} for you` : "Overview"} className={`${iconCls} relative`}>
      <OverviewIcon className="size-5" />
      {count > 0 && <span aria-hidden className="absolute top-1 right-0.5 grid h-4 min-w-4 place-items-center rounded-pill bg-warning-tint px-1 text-caption leading-none text-warning-text tabular-nums">{count}</span>}
    </Link>
  );
  const notice = <ProjectNotice p={p} />;
  if (!p.session_id || !q.data) {
    return (
      <>
        <Bar><BackFromProject /><h1 className="min-w-0 flex-1 truncate text-title">{p.name}</h1>{button}</Bar>
        {notice}
        {p.session_id && <div className="p-4">{q.error ? q.error.message : <Spinner />}</div>}
      </>
    );
  }
  return (
    <View key={p.session_id} s={q.data} project={{
      home, title: p.name, note: projectNote(p), button, notice,
      menu: (close) => (
        <>
          <LinkRow to={`${home}/settings`} up={home} label="Project settings" />
          <LinkRow to={`/sessions/${p.session_id}`} up={home} label="Open as session" />
          {p.mine && p.state !== "archived" && <Row label={p.state === "paused" ? "Resume" : "Pause"} onClick={() => { act.state.mutate(p.state === "paused" ? "active" : "paused"); close(); }} />}
          {p.mine && <Row label={p.state === "archived" ? "Restore" : "Archive"} onClick={() => { act.state.mutate(p.state === "archived" ? "active" : "archived"); close(); }} />}
        </>
      ),
    }} />
  );
}

export function OverviewScreen() {
  return (
    <WithProject>{(p) => (
      <>
        <Bar>
          <Back to={`/projects/${p.id}`} />
          <div className="min-w-0 flex-1"><h1 className="text-title">Overview</h1><p className="truncate text-caption text-ink-soft">{p.name}</p></div>
        </Bar>
        <main className="min-h-0 flex-1 overflow-y-auto pb-6"><Overview p={p} /></main>
      </>
    )}</WithProject>
  );
}
