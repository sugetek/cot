import { useSyncExternalStore } from "react";

// Lines of a file or of the terminal that go along with the next message to a
// session. The panels add them, the message box shows and sends them. They
// survive a reload, as the text of the message does.
export type Quote = { label: string; where: string; text: string };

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

export const same = (a: Quote, b: Quote) => a.where === b.where && a.text === b.text;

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
    // A longer fence than any in the text itself.
    const fence = "`".repeat(Math.max(3, ...[...q.text.matchAll(/`+/g)].map((m) => m[0].length + 1)));
    return `${q.where}\n${fence}\n${q.text}\n${fence}`;
  };
  return [text, ...quotes.map(one)].filter(Boolean).join("\n\n");
}
