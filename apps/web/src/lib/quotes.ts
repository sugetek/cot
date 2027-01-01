import { useSyncExternalStore } from "react";

// What goes along with the next message to a session: lines of a file or of the
// terminal, and replies to passages of the conversation. The message box shows
// them and sends them all at once. They survive a reload, as its text does.
export type Lines = { label: string; where: string; text: string };
export type Reply = { text: string; note: string };
export type Quote = Lines | Reply;

export const isReply = (q: Quote): q is Reply => "note" in q;

const key = (session: string) => `cot.quotes.${session}`;
const none: Quote[] = [];
const known = new Map<string, Quote[]>();
const listeners = new Set<() => void>();

function read(session: string) {
  let list = known.get(session);
  if (!list) {
    try {
      list = (JSON.parse(sessionStorage.getItem(key(session)) ?? "[]") as Quote[]) || none;
    } catch {
      list = none;
    }
    known.set(session, list);
  }
  return list;
}

export function setQuotes(session: string, list: Quote[]) {
  known.set(session, list);
  if (list.length) sessionStorage.setItem(key(session), JSON.stringify(list));
  else sessionStorage.removeItem(key(session));
  listeners.forEach((f) => f());
}

export const same = (a: Quote, b: Quote) => a.text === b.text
  && (isReply(a) ? isReply(b) && a.note === b.note : !isReply(b) && a.where === b.where);

export function addQuote(session: string, q: Quote) {
  const list = read(session);
  if (!list.some((x) => same(x, q))) setQuotes(session, [...list, q]);
}

export function moveQuotes(from: string, to: string) {
  const list = read(from);
  if (list.length) setQuotes(to, list);
  setQuotes(from, none);
}

export function useQuotes(session: string) {
  return useSyncExternalStore((f) => { listeners.add(f); return () => listeners.delete(f); }, () => read(session));
}

// The text comes first: a command such as /review must start the message.
export function withQuotes(text: string, quotes: Quote[]) {
  const one = (q: Quote) => {
    if (isReply(q)) return [q.text.split("\n").map((l) => `> ${l}`.trimEnd()).join("\n"), q.note].filter(Boolean).join("\n\n");
    // A longer fence than any in the text itself.
    const fence = "`".repeat(Math.max(3, ...[...q.text.matchAll(/`+/g)].map((m) => m[0].length + 1)));
    return `${q.where}\n${fence}\n${q.text}\n${fence}`;
  };
  return [text, ...quotes.map(one)].filter(Boolean).join("\n\n");
}

// A sent message in parts: what it quotes ("> …") and the text between. Code
// stays as it is, as its lines may start the same way.
export function quoteParts(text: string) {
  const parts: { quote: boolean; text: string }[] = [];
  let fence = "";
  for (const line of text.split("\n")) {
    const mark = /^`{3,}/.exec(line)?.[0];
    const quote = !fence && /^>( |$)/.test(line);
    if (mark && !fence) fence = mark;
    else if (mark && line.trim() === fence) fence = "";
    const last = parts[parts.length - 1];
    const t = quote ? line.slice(2) : line;
    if (last?.quote === quote) last.text += `\n${t}`;
    else parts.push({ quote, text: t });
  }
  // The space around a quote is drawn, not written.
  return parts.length > 1 ? parts.map((p) => ({ ...p, text: p.text.replace(/^\n+|\n+$/g, "") })).filter((p) => p.text) : parts;
}
