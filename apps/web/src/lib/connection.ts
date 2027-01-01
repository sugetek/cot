import { useSyncExternalStore } from "react";

// Whether this Cot answers at all. Requests report it; pages that ask every
// few seconds notice by themselves when it is back.

const GRACE = 3000; // ms: a restart or a short hiccup is no news

let lastHeard = Date.now();
let down = false;
let timer = 0;
const listeners = new Set<() => void>();

const show = (v: boolean) => {
  if (down === v) return;
  down = v;
  document.documentElement.toggleAttribute("data-offline", v); // stills what pulses
  listeners.forEach((l) => l());
};

export function answered() {
  lastHeard = Date.now();
  clearTimeout(timer);
  timer = 0;
  show(false);
}

export function unanswered() {
  if (!down && !timer) timer = window.setTimeout(() => show(true), GRACE);
}

// When it last answered, while it does not.
export const useLost = () => useSyncExternalStore((l) => { listeners.add(l); return () => listeners.delete(l); }, () => (down ? lastHeard : 0));

export const lostText = (at: number) => `No connection. Showing what was known at ${new Date(at).toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" })}.`;

window.addEventListener("offline", unanswered);
