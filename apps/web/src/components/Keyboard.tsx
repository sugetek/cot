import { useEffect, useMemo, useRef, useState } from "react";
import { useMatch, useNavigate } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { get, post, type Automation, type AutomationRun } from "../lib/api";
import { shortcuts, useCommands, useDesktopCommand, usePaletteCommands, useShortcut, type PaletteCommand, type Shortcut } from "../lib/keys";
import { canPickFolder, pickFolder, useLocal, useShared } from "../lib/cloud";
import { useMe } from "../lib/hooks";
import { setThemeChoice } from "../lib/theme";
import { projectNote, useHasProjects, useProjects } from "../lib/projects";
import { listed, ordered, repoNames, useSessions } from "../lib/sessions";
import { settingsLink, settingsSections } from "../pages/Settings";
import { cx, floatCls, Kbd, Modal, timeAgo, useToast } from "./ui";

// The command palette, the list of shortcuts, and the shortcuts that work on
// every page.

// Every word of the query is somewhere in the label or its group.
const fits = (c: PaletteCommand, words: string[]) => {
  const hay = `${c.label} ${c.group} ${c.note ?? ""}`.toLowerCase();
  return words.every((w) => hay.includes(w));
};
// The label starting with the query first.
const rank = (c: PaletteCommand, q: string) => (c.label.toLowerCase().startsWith(q) ? 0 : 1);

// Before typing: what people come for, which is this page's actions and other
// sessions. Settings such as the model or the theme wait for a query.
const quiet = new Set(["Options", "Appearance", "Help"]);
const first = ["Session", "Git", "Sessions", "Go to", "Message"];
const RECENT = 8;
function browse(commands: PaletteCommand[]) {
  const at = (c: PaletteCommand) => { const i = first.indexOf(c.group); return i < 0 ? first.length : i; };
  let sessions = 0;
  return commands.filter((c) => !quiet.has(c.group) && !c.asked && (c.group !== "Sessions" || sessions++ < RECENT)).sort((a, b) => at(a) - at(b));
}

function Palette({ commands, onClose }: { commands: PaletteCommand[]; onClose: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const [query, setQuery] = useState("");
  const [pick, setPick] = useState(0);
  useEffect(() => {
    const d = ref.current!;
    const before = document.activeElement as HTMLElement | null;
    d.showModal();
    return () => { d.close(); before?.focus(); };
  }, []);
  const q = query.trim().toLowerCase();
  const found = useMemo(() => {
    if (!q) return browse(commands);
    const words = q.split(/\s+/).filter(Boolean);
    return commands.filter((c) => fits(c, words)).sort((a, b) => rank(a, q) - rank(b, q));
  }, [commands, q]);
  const sel = Math.min(pick, found.length - 1);
  useEffect(() => { list.current?.querySelector("[aria-selected=true]")?.scrollIntoView({ block: "nearest" }); }, [sel]);
  const run = (c: PaletteCommand) => { onClose(); requestAnimationFrame(() => c.run()); };
  return (
    <dialog ref={ref} aria-modal="true" aria-label="Command palette"
      className={cx(floatCls, "mx-auto mt-[12vh] w-[calc(100%-2rem)] max-w-xl overflow-hidden p-0 outline-none backdrop:bg-scrim")}
      onCancel={(e) => { e.preventDefault(); onClose(); }}
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <input autoFocus role="combobox" aria-expanded aria-controls="palette-list" aria-label="Command"
        aria-activedescendant={sel >= 0 ? `palette-${sel}` : undefined}
        className="w-full border-b border-line bg-transparent px-4 py-3 text-prose outline-none" placeholder="Type a command or a session"
        value={query} onChange={(e) => { setQuery(e.target.value); setPick(0); }}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing) return;
          const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
          if (step && found.length) { e.preventDefault(); setPick((sel + step + found.length) % found.length); }
          else if (e.key === "Enter" && found[sel]) { e.preventDefault(); run(found[sel]); }
          else if (e.key.toLowerCase() === "k" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); onClose(); }
        }} />
      <ul ref={list} id="palette-list" role="listbox" aria-label="Commands" className="max-h-[min(24rem,60vh)] overflow-y-auto p-1.5">
        {found.length === 0 && <li className="px-2.5 py-2 text-ink-soft">Nothing found.</li>}
        {found.map((c, i) => (
          <li key={`${c.group}-${c.id}`} id={`palette-${i}`} role="option" aria-selected={i === sel}
            className={cx("flex cursor-pointer items-center gap-3 rounded-code px-2.5 py-1.5 phone:min-h-11", i === sel ? "bg-fill-hover" : "hover:bg-fill")}
            onMouseMove={() => i !== sel && setPick(i)} onMouseDown={(e) => { e.preventDefault(); run(c); }}>
            <span className="min-w-0 flex-1 truncate">{c.label}</span>
            {c.keys && <Kbd keys={shortcuts[c.keys].keys} className="phone:hidden" />}
            <span className={cx("text-caption text-ink-soft", c.note ? "max-w-[45%] truncate" : "shrink-0")}>{c.note ?? c.group}</span>
          </li>
        ))}
      </ul>
    </dialog>
  );
}

const groups: Shortcut["group"][] = ["General", "Session", "Message", "Approval", "Changes", "Files"];

function Help({ onClose }: { onClose: () => void }) {
  const list: Shortcut[] = Object.values(shortcuts);
  return (
    <Modal title="Keyboard shortcuts" onClose={onClose} wide>
      <p className="mb-4 text-ink-soft">Press Esc to leave the message box, then use single keys.</p>
      {/* Groups flow into columns as the window allows, never split. */}
      <div className="gap-x-10 sm:columns-2 lg:columns-3">
        {groups.map((g) => (
          <section key={g} className="mb-5 break-inside-avoid last:mb-0">
            <h3 className="mb-1.5 text-label">{g}</h3>
            <dl className="space-y-1">
              {list.filter((s) => s.group === g).map((s) => (
                <div key={s.label} className="flex items-center justify-between gap-3">
                  <dt className="text-ink-medium">{s.label}</dt>
                  <dd><Kbd keys={s.keys} /></dd>
                </div>
              ))}
            </dl>
          </section>
        ))}
      </div>
    </Modal>
  );
}

const order = ["Session", "Message", "Git", "Options", "Go to", "Projects", "Sessions", "Automations", "Appearance", "Help"];

// Signed in: the shortcuts and commands of every page.
export function Keyboard() {
  const nav = useNavigate();
  const admin = useMe().data?.role === "admin";
  const local = useLocal();
  const serverAutomations = useShared("cloud").page("/automations");
  const all = ordered(useSessions().data ?? []);
  const sessions = listed(all);
  const open = useMatch("/sessions/:id/*")?.params.id;
  const [shown, setShown] = useState<"palette" | "help" | null>(null);
  const commands = usePaletteCommands();
  const toast = useToast();
  const automations = useQuery({ queryKey: ["automations"], queryFn: () => get<Automation[]>("/automations"), enabled: !local && shown === "palette" });
  const runAutomation = (a: Automation) => post<AutomationRun>(`/automations/${a.id}/run`)
    .then((r) => (r.session_id ? nav(`/sessions/${r.session_id}`, { state: { up: `/automations/${a.id}` } }) : toast(r.error ?? "The run did not start", "error")), (e) => toast((e as Error).message, "error"));

  // The address changes before the page does: quick presses count from it.
  const current = () => /^\/sessions\/([^/]+)/.exec(location.pathname)?.[1];
  const projects = (useProjects().data ?? []).filter((p) => p.state !== "archived");
  const hasProjects = useHasProjects();
  const step = (by: number) => {
    if (!sessions.length) return;
    const at = sessions.findIndex((s) => s.id === current());
    const next = at < 0 ? (by > 0 ? 0 : sessions.length - 1) : Math.min(sessions.length - 1, Math.max(0, at + by));
    nav(`/sessions/${sessions[next].id}`);
  };
  const waiting = () => {
    const list = all.filter((s) => s.status === "waiting_permission"); // also runs of automations
    if (!list.length) return;
    const at = list.findIndex((s) => s.id === current());
    nav(`/sessions/${list[(at + 1) % list.length].id}`);
  };
  const palette = () => setShown((s) => (s === "palette" ? null : "palette"));
  useShortcut("palette", palette);
  useDesktopCommand("palette", palette);
  useDesktopCommand("help", () => setShown("help"));
  useShortcut("help", () => setShown("help"));
  useShortcut("newSession", () => nav("/"));
  useShortcut("settings", () => nav(settingsLink("general")));
  useDesktopCommand("settings", () => nav(settingsLink("general")));
  const openFolder = async () => {
    const folder = await pickFolder();
    if (folder) nav("/", { state: { folder } });
  };
  useDesktopCommand("folder", openFolder);
  useShortcut("nextSession", () => step(1));
  useShortcut("prevSession", () => step(-1));
  useShortcut("waiting", waiting);
  // The palette searches sessions.
  useShortcut("search", () => setShown("palette"));

  useCommands([
    { id: "new", label: "New session", group: "Go to", keys: "newSession", run: () => nav("/") },
    ...(local ? [] : [{ id: "automations", label: "Automations", group: "Go to", run: () => nav("/automations") }]),
    ...(serverAutomations ? [{ id: "automations", label: "Automations, in your browser", group: "Go to", run: () => void window.open(serverAutomations, "_blank", "noopener") }] : []),
    ...(hasProjects ? [{ id: "projects", label: "Projects", group: "Go to", run: () => nav("/projects") }, { id: "new-project", label: "New project", group: "Go to", run: () => nav("/projects/new") }] : []),
    ...(all.some((s) => s.status === "waiting_permission") ? [{ id: "waiting", label: "Next session that needs approval", group: "Go to", keys: "waiting" as const, run: waiting }] : []),
    ...(local && canPickFolder() ? [{ id: "folder", label: "Open folder…", group: "Go to", run: openFolder }] : []),
    ...settingsSections(admin, local).map((s) => ({ id: `settings-${s.id}`, label: `Settings: ${s.label}`, group: "Go to", run: () => nav(settingsLink(s.id)) })),
    { id: "help", label: "Keyboard shortcuts", group: "Help", keys: "help", run: () => setShown("help") },
    ...(["system", "light", "dark"] as const).map((t) => ({ id: `theme-${t}`, label: `Theme: ${t[0].toUpperCase()}${t.slice(1)}`, group: "Appearance", run: () => setThemeChoice(t) })),
    ...(automations.data ?? []).flatMap((a) => [
      { id: `automation-${a.id}`, label: a.name, group: "Automations", note: "Automation", asked: true, run: () => nav(`/automations/${a.id}`) },
      { id: `automation-run-${a.id}`, label: `Run now: ${a.name}`, group: "Automations", note: "Automation", asked: true, run: () => runAutomation(a) },
    ]),
    ...projects.map((p) => ({ id: `project-${p.id}`, label: p.name, group: "Projects", note: projectNote(p) || "Project", run: () => nav(`/projects/${p.id}`) })),
    ...sessions.map((s) => ({ id: `session-${s.id}`, label: s.title || "New session", group: "Sessions", asked: s.id === open,
      note: [s.id === open ? "Open now" : "", repoNames(s).join(", "), timeAgo(s.active_at).replace(" ago", "")].filter(Boolean).join(" · "), run: () => nav(`/sessions/${s.id}`) })),
  ]);

  // The page's own commands first.
  const list = useMemo(() => {
    const at = (c: PaletteCommand) => { const i = order.indexOf(c.group); return i < 0 ? order.length : i; };
    return [...commands].sort((a, b) => at(a) - at(b));
  }, [commands]);

  if (shown === "palette") return <Palette commands={list} onClose={() => setShown(null)} />;
  if (shown === "help") return <Help onClose={() => setShown(null)} />;
  return null;
}
