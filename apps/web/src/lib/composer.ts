import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useRef, useState, type KeyboardEvent } from "react";
import { del, get, post, type Command, type QueuedMessage } from "./api";
import { useDraft } from "./draft";
import { attached, loadAttached, useAttachments, type Attachment } from "./attachments";
import { setQuotes, useQuotes, withQuotes, type Quote } from "./quotes";

// Writing a message to a session: the draft, its files, the suggestions for
// what is being typed, and sending it. Layouts only draw it.

export type Suggestion = { insert: string; label: string; note?: string };

// What is being typed at the cursor: "/command" at the start or "@file".
function trigger(text: string, at: number): { kind: "/" | "@"; query: string; from: number } | null {
  const before = text.slice(0, at);
  const cmd = /^\/(\S*)$/.exec(before);
  if (cmd) return { kind: "/", query: cmd[1], from: 0 };
  const file = /(?:^|\s)@(\S*)$/.exec(before);
  return file ? { kind: "@", query: file[1], from: at - file[1].length - 1 } : null;
}

export function useComposer({ id, status, running, commands }: { id: string; status?: string; running: boolean; commands: Command[] }) {
  const qc = useQueryClient();
  const [text, setText] = useDraft(id, "");
  const att = useAttachments();
  const quotes = useQuotes(id);
  const [at, setAt] = useState(0);
  const [pick, setPick] = useState(0);
  const [closed, setClosed] = useState(false);
  const box = useRef<HTMLTextAreaElement>(null);

  const send = useMutation({
    mutationFn: (m: { text: string; list: Attachment[]; quotes: Quote[] }) => post(`/sessions/${id}/prompt`, { text: withQuotes(m.text, m.quotes), ...attached(m.list) }),
    // Cleared at once, so that the next message can be typed meanwhile.
    onMutate: () => { setText(""); att.setList([]); setQuotes(id, []); },
    onError: (_, m) => { setText((t) => t || m.text); if (m.quotes.length) setQuotes(id, m.quotes); att.setList((l) => (l.length ? l : m.list)); },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["sessions"] });
      qc.invalidateQueries({ queryKey: ["session", id] });
    },
  });
  const starting = status === "starting" && !send.isPending;
  const submit = () => {
    const t = text.trim();
    if (!empty && !starting && !send.isPending) send.mutate({ text: t, list: att.list, quotes });
  };
  const edit = async (m: QueuedMessage) => {
    const list = await loadAttached(id, m);
    await del(`/sessions/${id}/queue/${m.id}`); // fails if it was sent meanwhile
    setText((t) => [m.text, t].filter(Boolean).join("\n\n"));
    att.setList((l) => [...list, ...l]);
    box.current?.focus();
  };
  const empty = !text.trim() && !att.list.length && !quotes.length;
  const unquote = (at: number) => setQuotes(id, quotes.filter((_, i) => i !== at));
  // One button: Stop, until there is something to send.
  const canStop = starting || (running && empty && !send.isPending);
  const tr = closed ? null : trigger(text, at);
  const files = useQuery({ queryKey: ["files", id], queryFn: () => get<string[]>(`/sessions/${id}/files`), enabled: tr?.kind === "@", staleTime: 15_000 });
  const query = tr?.query.toLowerCase();
  const options = useMemo<Suggestion[]>(() => {
    if (!tr) return [];
    if (tr.kind === "/") return commands.filter((c) => c.name.toLowerCase().includes(query!)).slice(0, 8).map((c) => ({ insert: `/${c.name} `, label: `/${c.name}`, note: c.description }));
    // Matches in the file name first.
    const rank = (f: string) => (f.slice(f.lastIndexOf("/") + 1).toLowerCase().includes(query!) ? 0 : 1);
    return (files.data ?? []).filter((f) => f.toLowerCase().includes(query!)).sort((a, b) => rank(a) - rank(b) || a.length - b.length).slice(0, 8).map((f) => ({ insert: `@${f} `, label: f }));
  }, [tr?.kind, query, commands, files.data]); // eslint-disable-line
  const sel = Math.min(pick, options.length - 1);
  const accept = (s: Suggestion) => {
    const next = text.slice(0, tr!.from) + s.insert;
    setText(next + text.slice(at));
    setAt(next.length);
    requestAnimationFrame(() => { box.current?.focus(); box.current?.setSelectionRange(next.length, next.length); });
  };
  const change = (t: string, cursor: number) => { setText(t); setAt(cursor); setPick(0); setClosed(false); };
  // Keys for the suggestions while they show. Returns whether it took the key.
  const suggestKey = (e: KeyboardEvent) => {
    if (!options.length) return false;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") setPick((sel + (e.key === "ArrowDown" ? 1 : options.length - 1)) % options.length);
    else if (e.key === "Escape") setClosed(true);
    // Enter sends a command that is already complete.
    else if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey && options[sel].insert.trim() !== text.trim())) accept(options[sel]);
    else return false;
    e.preventDefault();
    return true;
  };

  return { box, text, att, quotes, unquote, send, starting, submit, edit, empty, canStop, options, sel, accept, change, setAt, suggestKey };
}
