import { useEffect, useLayoutEffect, useRef } from "react";

// The chat that floats over a side panel: one line to write in, or a card with
// the whole conversation. It is a card while the user is in it: the message box
// opens it, and a click or the focus anywhere else makes it one line again.

const TIME = { open: 280, close: 240 };
const boxOf = (root: HTMLElement) => root.querySelector("textarea[aria-label=Message]")?.closest(".box") ?? root.lastElementChild!;

// From the line to the card: the message box moves up from where it stands in
// the line, and the card shows from there to its top.
function frames(card: HTMLElement, gap: number): Keyframe[] {
  const c = card.getBoundingClientRect(), box = boxOf(card).getBoundingClientRect();
  const floor = c.bottom + parseFloat(getComputedStyle(card).marginBottom);
  const round = "round var(--radius-box)";
  return [
    { transform: `translateY(${floor - gap - box.bottom}px)`, clipPath: `inset(${box.top - c.top}px 0px 0px 0px ${round})` },
    // Past the edges, for the shadow.
    { transform: "translateY(0px)", clipPath: `inset(-48px -48px -48px -48px ${round})` },
  ];
}

export function useFloatingChat(float: "line" | "card" | undefined, onFloat?: (to: "line" | "card") => void) {
  const root = useRef<HTMLDivElement>(null);
  const was = useRef(float);
  const gap = useRef(0); // px: below the message box of the line
  const anim = useRef<Animation | null>(null);
  const closing = useRef(false);

  const play = (to: "line" | "card") => {
    const el = root.current!;
    closing.current = to === "line";
    // Changed their mind half way: back from where it is.
    if (anim.current) anim.current.reverse();
    else {
      const way = frames(el, gap.current);
      anim.current = el.animate(to === "card" ? way : way.reverse(), {
        duration: to === "card" ? TIME.open : TIME.close, easing: "cubic-bezier(0.32, 0.72, 0, 1)", fill: "both",
      });
    }
    anim.current.onfinish = () => {
      if (closing.current) return onFloat?.("line"); // which ends the animation
      anim.current?.cancel();
      anim.current = null;
    };
  };
  const still = () => matchMedia("(prefers-reduced-motion: reduce)").matches;

  const open = () => {
    if (float === "line") onFloat?.("card");
    else if (float === "card" && closing.current) play("card");
  };
  const close = () => {
    if (float !== "card" || closing.current) return;
    // Left with the focus, the box could not open the chat again.
    if (root.current?.contains(document.activeElement)) (document.activeElement as HTMLElement).blur();
    if (still()) onFloat?.("line");
    else play("line");
  };

  useLayoutEffect(() => {
    const el = root.current!, before = was.current;
    was.current = float;
    if (float !== before) {
      anim.current?.cancel();
      anim.current = null;
      closing.current = false;
    }
    if (float === "line") {
      gap.current = el.getBoundingClientRect().bottom - boxOf(el).getBoundingClientRect().bottom;
      // Full view was asked for to see the panel.
      if (!before && el.contains(document.activeElement)) (document.activeElement as HTMLElement).blur();
    }
    if (float === "card" && before === "line" && !still()) play("card");
  }, [float]); // eslint-disable-line react-hooks/exhaustive-deps

  const leave = useRef(close);
  leave.current = close;
  useEffect(() => {
    if (float !== "card") return;
    const away = (e: Event) => {
      const t = e.target;
      if (t instanceof Element && !root.current?.contains(t) && !t.closest("dialog")) leave.current();
    };
    // A click in the app of a preview only shows as the frame taking the focus.
    const framed = () => { if (document.activeElement instanceof HTMLIFrameElement) leave.current(); };
    document.addEventListener("pointerdown", away, true);
    document.addEventListener("focusin", away);
    addEventListener("blur", framed);
    return () => {
      document.removeEventListener("pointerdown", away, true);
      document.removeEventListener("focusin", away);
      removeEventListener("blur", framed);
    };
  }, [float]);

  return { root, open, close };
}
