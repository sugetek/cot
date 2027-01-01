import { useEffect, useLayoutEffect, useRef, useState, type UIEvent } from "react";

// Keeps a scrolled conversation at its end while it grows, until the user
// scrolls up. The scrolled element has one child, which holds the content.

const atEnd = (el: HTMLElement, within = 1) => el.scrollHeight - el.scrollTop - el.clientHeight <= within;

export function useFollow() {
  const scroller = useRef<HTMLDivElement>(null);
  const stick = useRef(true);
  const lastTop = useRef(0);
  const [away, setAway] = useState(false); // scrolled up

  // Moves to the end, unless the user scrolled up since the last time. The
  // scroll event of that may still be on its way while text streams in, so
  // compare positions here. Content that shrank also moves the view up, but
  // leaves it at the end.
  const follow = () => {
    const el = scroller.current;
    if (!el || !stick.current) return;
    if (el.scrollTop < lastTop.current && !atEnd(el)) {
      stick.current = false;
      setAway(true);
    } else el.scrollTop = el.scrollHeight;
    lastTop.current = el.scrollTop;
  };
  // Images load late and panes change size: stay at the end.
  useEffect(() => {
    const el = scroller.current!;
    const o = new ResizeObserver(follow);
    o.observe(el);
    o.observe(el.firstElementChild!);
    return () => o.disconnect();
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  useLayoutEffect(follow); // before the paint, or new text shows below the edge first

  const onScroll = (e: UIEvent<HTMLDivElement>) => {
    // Scroll events arrive a frame late, after more history may have
    // grown the page: only scrolling up lets go of the end, by however
    // little, and only scrolling back down takes hold again. That may
    // stop short of an end that moved on meanwhile.
    const el = e.currentTarget;
    if (atEnd(el)) stick.current = true;
    else if (el.scrollTop < lastTop.current) stick.current = false;
    else if (el.scrollTop > lastTop.current && atEnd(el, 120)) stick.current = true;
    lastTop.current = el.scrollTop;
    setAway(!stick.current);
  };
  const toEnd = () => { stick.current = true; lastTop.current = 0; setAway(false); follow(); };
  return { scroller, away, onScroll, toEnd };
}
