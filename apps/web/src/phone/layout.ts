import { useLayoutEffect, useSyncExternalStore } from "react";

// Who gets the phone layout: a narrow window, or a phone held sideways.
// Tablets and everything else get the desktop layout. The addresses are the
// same in both.
const phone = matchMedia("(max-width: 767px), (pointer: coarse) and (max-height: 500px)");

export const usePhone = () => useSyncExternalStore((f) => { phone.addEventListener("change", f); return () => phone.removeEventListener("change", f); }, () => phone.matches);

// Marks the page for the `phone:` variant, and keeps the app above the
// on-screen keyboard: Safari lays the keyboard over the page and may scroll
// the page under it, so the app follows what is really visible.
export function usePhoneFrame() {
  useLayoutEffect(() => {
    const root = document.documentElement;
    root.dataset.layout = "phone";
    const view = window.visualViewport;
    const fit = () => {
      if (view && view.scale > 1.01) return; // zoomed in by hand
      const height = view?.height ?? innerHeight, top = view?.offsetTop ?? 0;
      root.style.setProperty("--app-height", `${height}px`);
      root.style.setProperty("--app-top", `${top}px`);
      root.style.setProperty("--keyboard", `${Math.max(0, innerHeight - height - top)}px`);
    };
    fit();
    const on = [view, window] as const;
    on.forEach((t) => t?.addEventListener("resize", fit));
    view?.addEventListener("scroll", fit);
    return () => {
      delete root.dataset.layout;
      on.forEach((t) => t?.removeEventListener("resize", fit));
      view?.removeEventListener("scroll", fit);
    };
  }, []);
}
