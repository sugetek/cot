import { useState, useSyncExternalStore } from "react";
import { moveQuotes } from "./quotes";

// What was typed for a session goes along when the session moves.
export function moveDraft(from: string, to: string) {
  const v = sessionStorage.getItem(`cot.draft.${from}`);
  if (v) sessionStorage.setItem(`cot.draft.${to}`, v);
  sessionStorage.removeItem(`cot.draft.${from}`);
  moveQuotes(from, to);
}

// State that survives leaving the page, until the browser tab is closed.
export function useDraft<T>(key: string, empty: T): [T, (v: T | ((old: T) => T)) => void] {
  const k = `cot.draft.${key}`;
  const [value, setValue] = useState<T>(() => {
    try {
      return JSON.parse(sessionStorage.getItem(k) ?? "") as T;
    } catch {
      return empty;
    }
  });
  return [value, (v) => setValue((old) => {
    const next = v instanceof Function ? v(old) : v;
    if (Array.isArray(next) ? next.length : next) sessionStorage.setItem(k, JSON.stringify(next));
    else sessionStorage.removeItem(k);
    queueMicrotask(() => listeners.forEach((f) => f())); // not while this one renders
    return next;
  })];
}

const listeners = new Set<() => void>();

// Whether a message to the session is being written.
export const useWriting = (session: string) =>
  useSyncExternalStore((f) => { listeners.add(f); return () => listeners.delete(f); }, () => !!sessionStorage.getItem(`cot.draft.${session}`));
