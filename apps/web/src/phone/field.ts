import { useLayoutEffect, type KeyboardEvent, type RefObject } from "react";

// A message box that grows with its text, up to max.
export function useGrow(box: RefObject<HTMLTextAreaElement | null>, max: number, on = true) {
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    if (!on) { el.style.height = ""; return; }
    el.style.height = "0";
    el.style.height = `${Math.min(max, el.scrollHeight)}px`;
  });
}

// On a phone Enter is a new line, and the button sends. With a real keyboard
// it sends, as in the desktop layout.
export const sends = (e: KeyboardEvent) =>
  e.key === "Enter" && !e.nativeEvent.isComposing && (e.metaKey || e.ctrlKey || (!e.shiftKey && !matchMedia("(pointer: coarse)").matches));
