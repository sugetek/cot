import { PanelBar, PanelSlot } from "./SidePanel";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useContext, useEffect, useMemo, useState, type FormEvent, type ReactNode } from "react";
import { useLocation, useSearchParams } from "react-router";
import { ApiError, get, post, put, sandboxImageURL, type Session, type TextFile } from "../lib/api";
import { isImage, isMarkdown, resolvePath } from "../lib/fileLinks";
import { tip } from "../lib/keys";
import { editKey, fileEntries, fileTree, foldersOf, getEdit, setEdit, useEdits, type FileEntry, type Folder } from "../lib/files";
import { Button, Caution, Chevron, cx, ErrorText, Field, IconButton, inputCls, Modal, Spinner, useToast } from "./ui";
import type { Picked } from "./CodeEditor";
import { AddToMessage } from "./Quotes";

const CodeEditor = lazy(() => import("./CodeEditor"));
const MarkdownFile = lazy(() => import("./MarkdownFile"));

const LISTED = 5000; // per repository, by the server
const FOUND = 100;
const base = (path: string) => path.slice(path.lastIndexOf("/") + 1);
const rowCls = "flex phone:min-h-11 w-full items-center gap-1.5 rounded-code py-1 pr-2 text-left transition-colors duration-150";

function FileRow({ e, name, depth, session, current, onOpen }: { e: FileEntry; name: string; depth: number; session: string; current: string; onOpen: (path: string) => void }) {
  const unsaved = useEdits().has(editKey(session, e.path));
  return (
    <button type="button" title={e.label} aria-current={e.path === current || undefined} onClick={() => onOpen(e.path)} style={{ paddingLeft: depth * 14 + 24 }}
      className={cx(rowCls, "font-mono text-code-small", e.path === current ? "bg-raised shadow-hairline" : "hover:bg-fill")}>
      <span className="truncate">{name}</span>
      {unsaved && <span className="ml-auto shrink-0 font-sans text-caption text-ink-soft">unsaved</span>}
    </button>
  );
}

function Tree({ f, depth, open, toggle, ...row }: { f: Folder; depth: number; open: ReadonlySet<string>; toggle: (key: string) => void; session: string; current: string; onOpen: (path: string) => void }) {
  return (
    <>
      {f.folders.map((d) => (
        <div key={d.key}>
          <button type="button" aria-expanded={open.has(d.key)} onClick={() => toggle(d.key)} style={{ paddingLeft: depth * 14 + 6 }} className={cx(rowCls, "font-mono text-code-small text-ink-medium hover:bg-fill")}>
            <Chevron open={open.has(d.key)} className="shrink-0 text-ink-soft" />
            <span className="truncate">{d.name}</span>
          </button>
          {open.has(d.key) && <Tree f={d} depth={depth + 1} open={open} toggle={toggle} {...row} />}
        </div>
      ))}
      {f.files.map((e) => <FileRow key={e.path} e={e} name={base(e.label)} depth={depth} {...row} />)}
    </>
  );
}

export function NewFileModal({ s, onClose, onMade }: { s: Session; onClose: () => void; onMade: (path: string) => void }) {
  const [path, setPath] = useState("");
  const make = useMutation({
    // No version: the server refuses to replace a file.
    mutationFn: () => put<TextFile>(`/sessions/${s.id}/file`, { path: path.trim(), content: "", version: "" }),
    onSuccess: (f) => { onClose(); onMade(f.path); },
  });
  return (
    <Modal title="New file" onClose={onClose}>
      <form className="space-y-4" onSubmit={(e: FormEvent) => { e.preventDefault(); make.mutate(); }}>
        <Field label="Path" hint={<>In <span className="font-mono">{s.cwd}</span>. Missing folders are created.</>}>
          <input className={cx(inputCls, "font-mono text-code")} placeholder="src/example.ts" value={path} onChange={(e) => setPath(e.target.value)} />
        </Field>
        <ErrorText error={make.error instanceof ApiError && make.error.status === 409 ? "A file with this name exists already. Choose another name." : make.error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={make.isPending} disabled={!path.trim()}>Create file</Button>
        </div>
      </form>
    </Modal>
  );
}

export function FileList({ s, current, onOpen }: { s: Session; current: string; onOpen: (path: string) => void }) {
  const q = useQuery({
    queryKey: ["tree", s.id],
    // A paused session has no files to list: resume it.
    queryFn: async () => { const now = await post<Session>(`/sessions/${s.id}/resume`); return { cwd: now.cwd, list: await get<string[]>(`/sessions/${s.id}/files`) }; },
    staleTime: Infinity, refetchOnWindowFocus: false, refetchOnReconnect: false, retry: false,
  });
  const entries = useMemo(() => (q.data ? fileEntries(q.data.list, q.data.cwd) : []), [q.data]);
  const tree = useMemo(() => fileTree(entries), [entries]);
  const [find, setFind] = useState("");
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  const label = entries.find((e) => e.path === current)?.label;
  useEffect(() => { if (label) setOpen((o) => new Set([...o, ...foldersOf(label)])); }, [label]);
  const toggle = (key: string) => setOpen((o) => { const n = new Set(o); if (!n.delete(key)) n.add(key); return n; });

  const needle = find.trim().toLowerCase();
  const found = useMemo(() => {
    const rank = (e: FileEntry) => (base(e.label).toLowerCase().startsWith(needle) ? 0 : base(e.label).toLowerCase().includes(needle) ? 1 : 2);
    return needle ? entries.filter((e) => e.label.toLowerCase().includes(needle)).sort((a, b) => rank(a) - rank(b) || a.label.length - b.label.length).slice(0, FOUND) : [];
  }, [entries, needle]);
  const row = { session: s.id, current, onOpen };
  return (
    <div className="flex h-full flex-col">
      <div className="px-2 pb-1.5 phone:pt-2">
        <input type="search" aria-label="Find a file" placeholder="Find a file" className={cx(inputCls, "py-1!")} value={find} onChange={(e) => setFind(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && found[0]) onOpen(found[0].path);
            if (e.key === "Escape") { e.preventDefault(); setFind(""); }
          }} />
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-2 pt-0.5 pb-2" data-testid="file-list">
        {q.isLoading && <p className="flex items-center gap-2 px-1.5 py-1 text-ink-soft"><Spinner /> {s.workspace_status === "running" ? "Looking for files…" : "Opening the environment…"}</p>}
        {q.error && <div className="space-y-2"><ErrorText error={q.error} /><Button size="sm" onClick={() => q.refetch()}>Try again</Button></div>}
        {q.data && entries.length === 0 && <p className="px-1.5 py-1 text-ink-soft">No files yet. Create one, or ask the agent to.</p>}
        {needle ? (
          <>
            {found.map((e) => <FileRow key={e.path} e={e} name={e.label} depth={-1} {...row} />)}
            {q.data && found.length === 0 && <p className="px-1.5 py-1 text-ink-soft">No file matches.</p>}
            {found.length === FOUND && <p className="px-1.5 py-1 text-caption text-ink-soft">Only the first {FOUND} matches are shown.</p>}
          </>
        ) : <Tree f={tree} depth={0} open={open} toggle={toggle} {...row} />}
        {!needle && entries.length >= LISTED && <p className="px-1.5 py-1 text-caption text-ink-soft">Only the first {LISTED} files are listed. Open others in the terminal.</p>}
      </div>
    </div>
  );
}

// The name of the open file and its controls.
function FileHead({ s, path, onBack, children }: { s: Session; path: string; onBack: () => void; children?: ReactNode }) {
  if (useContext(PanelSlot) !== undefined) return <PanelBar title={base(path)}>{children}</PanelBar>;
  return (
    <div className="flex min-h-11 items-center gap-1.5 px-2 py-1.5">
      <IconButton label="Back to all files" className="@2xl:hidden" onClick={onBack}><Chevron open={false} className="rotate-180" /></IconButton>
      <span className="min-w-0 flex-1 truncate font-mono text-code-small text-ink-medium @2xl:pl-1.5" title={path}><bdi>{path.startsWith(`${s.cwd}/`) ? path.slice(s.cwd.length + 1) : path}</bdi></span>
      {children}
    </div>
  );
}

function OpenImage({ s, path, onBack }: { s: Session; path: string; onBack: () => void }) {
  const [failed, setFailed] = useState(false);
  return (
    <div className="flex h-full flex-col">
      <FileHead s={s} path={path} onBack={onBack} />
      <div className="min-h-0 flex-1 overflow-auto px-3.5 py-1.5 phone:py-3.5">
        {failed ? <ErrorText error="Could not show this image. It may be gone or over 10 MB." />
          : <img src={sandboxImageURL(s.id, path)} alt={base(path)} onError={() => setFailed(true)} className="max-w-full rounded-code bg-fill shadow-hairline" />}
      </div>
    </div>
  );
}

export function OpenFile(p: { s: Session; path: string; onBack: () => void }) {
  return isImage(p.path) ? <OpenImage {...p} /> : <OpenText {...p} />;
}

function OpenText({ s, path, onBack }: { s: Session; path: string; onBack: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const key = editKey(s.id, path);
  const edit = useEdits().get(key);
  const q = useQuery({
    queryKey: ["file", s.id, path],
    queryFn: () => get<TextFile>(`/sessions/${s.id}/file?path=${encodeURIComponent(path)}`),
    // Reading resumes a paused session, so only when asked to.
    staleTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false, retry: false,
  });
  const gone = q.error instanceof ApiError && q.error.status === 404;
  const save = useMutation({
    mutationFn: (e: { text: string; version: string }) => put<TextFile>(`/sessions/${s.id}/file`, { path, content: e.text, version: e.version }),
    onSuccess: (f, e) => {
      qc.setQueryData<TextFile>(["file", s.id, path], { path, content: e.text, version: f.version });
      const now = getEdit(key); // typing goes on while it saves
      if (now) setEdit(key, now.text === e.text ? null : { text: now.text, version: f.version });
      if (!e.version) qc.invalidateQueries({ queryKey: ["tree", s.id] });
    },
    onError: (e) => {
      if (e instanceof ApiError && e.status === 409) q.refetch(); // then it shows what to do
      else toast(`Not saved: ${e.message}`, "error");
    },
  });
  const doSave = () => { const e = getEdit(key); if (e && !save.isPending) save.mutate(e); };
  const newer = !!edit && !!q.data && !gone && q.data.version !== edit.version && !save.isPending;
  const text = edit?.text ?? q.data?.content;
  const phone = useContext(PanelSlot) !== undefined;
  const [params] = useSearchParams();
  const { key: visit } = useLocation();
  const line = Number(params.get("line"));
  const goto = useMemo(() => (line ? { line } : null), [line, visit]);
  // Markdown opens to be read, unless there is something to write.
  const [chosen, setChosen] = useState<"edit" | "preview" | null>(params.has("edit") || edit ? "edit" : null);
  const markdown = isMarkdown(path);
  const preview = markdown && !!text && chosen !== "edit";
  const [pick, setPick] = useState<Picked | null>(null);
  const lines = pick && (pick.from === pick.to ? `${pick.from}` : `${pick.from}-${pick.to}`);
  const controls = (
    <>
      {edit && <span className="text-caption text-ink-soft">Unsaved</span>}
      {markdown && text && (
        <Button size="sm" variant={s.member || !preview ? "ghost" : "secondary"} onClick={() => { setPick(null); setChosen(preview ? "edit" : "preview"); }}>{!preview ? "Preview" : s.member ? "Source" : "Edit"}</Button>
      )}
      {!s.member && (!preview || edit) && <Button size="sm" variant={edit ? "primary" : "secondary"} disabled={!edit || newer || (gone && !!edit)} busy={save.isPending} onClick={doSave} {...tip("Save the file", "save")}>Save</Button>}
    </>
  );
  return (
    <div className="flex h-full flex-col">
      <FileHead s={s} path={path} onBack={onBack}>{controls}</FileHead>
      {(newer || (gone && edit)) && (
        <div className="px-2 pb-1.5 phone:pt-2">
          <Caution data-testid="file-conflict">
            <p>{gone ? "This file was deleted while you edited it." : "This file changed while you edited it, probably by the agent."}</p>
            <div className="mt-2 flex flex-wrap gap-2">
              <Button size="sm" onClick={() => { setEdit(key, null); if (gone) onBack(); }}>Discard my edits</Button>
              <Button size="sm" busy={save.isPending} onClick={() => { const e = { text: edit!.text, version: gone ? "" : q.data!.version }; setEdit(key, e); save.mutate(e); }}>{gone ? "Save it again" : "Overwrite with mine"}</Button>
            </div>
          </Caution>
        </div>
      )}
      {text === undefined || (q.error && !edit) ? (
        <div className="space-y-2 px-3.5 py-1.5">
          {q.error ? <><ErrorText error={gone ? "This file does not exist any more." : q.error} /><Button size="sm" onClick={() => q.refetch()}>Try again</Button></>
            : <p className="flex items-center gap-2 text-ink-soft"><Spinner /> Opening…</p>}
        </div>
      ) : preview ? (
        <div tabIndex={0} role="region" aria-label={`Preview of ${path}`} className="min-h-0 flex-1 overflow-y-auto px-5 pt-2 pb-8 phone:px-4 phone:pt-4">
          <Suspense fallback={<p className="flex items-center gap-2 text-ink-soft"><Spinner /> Opening…</p>}>
            <MarkdownFile session={s.id} cwd={s.cwd} path={path} text={text} />
          </Suspense>
        </div>
      ) : (
        <div className="on-machine relative mx-1.5 mb-1.5 min-h-0 flex-1 overflow-hidden rounded-tile bg-machine shadow-machine phone:m-0 phone:rounded-none phone:shadow-none">
          <Suspense fallback={<p className="flex items-center gap-2 p-3.5 text-machine-ink-soft"><Spinner /> Opening…</p>}>
            <CodeEditor path={path} text={text} goto={goto} onSave={doSave} readOnly={s.member} phone={phone} onPick={phone ? undefined : setPick}
              onChange={(t) => {
                setChosen("edit"); // also once an empty file has text
                const e = getEdit(key);
                // Back at what is saved: nothing to save.
                setEdit(key, t === q.data?.content && (!e || e.version === q.data.version) ? null : { text: t, version: e?.version ?? q.data?.version ?? "" });
              }} />
          </Suspense>
          {pick && <AddToMessage session={s.id} quote={{ label: `${base(path)}:${lines}`, where: `${path}:${lines}${edit ? " (with edits that are not saved yet)" : ""}`, text: pick.text }} at={pick.at} />}
        </div>
      )}
    </div>
  );
}

// Browse and edit the files of a session. A wide panel shows the list next to
// the file, a narrow one shows one of them.
export function FilesPanel({ s }: { s: Session }) {
  const qc = useQueryClient();
  const [params, setParams] = useSearchParams();
  const asked = params.get("file");
  const file = asked ? resolvePath(s.cwd, asked) : ""; // links of agents may be relative
  const open = (path: string) => setParams(path ? { file: path } : {});
  const [creating, setCreating] = useState(false);
  return (
    <div className="@container flex h-full flex-col" data-testid="files">
      <PanelBar title="Files">
        {!s.member && <Button size="sm" className="ml-auto" onClick={() => setCreating(true)}>New file…</Button>}
      </PanelBar>
      {creating && <NewFileModal s={s} onClose={() => setCreating(false)} onMade={(p) => { qc.invalidateQueries({ queryKey: ["tree", s.id] }); open(p); }} />}
      <div className="flex min-h-0 flex-1">
        <div className={cx("min-w-0 flex-1 @2xl:block @2xl:w-60 @2xl:flex-none", file && "hidden")}><FileList s={s} current={file} onOpen={open} /></div>
        {file ? <div className="min-w-0 flex-1"><OpenFile key={file} s={s} path={file} onBack={() => open("")} /></div>
          : <p className="hidden flex-1 px-4 py-3 text-ink-soft @2xl:block">Choose a file to read or edit it.</p>}
      </div>
    </div>
  );
}
