import { lostText, useLost } from "../lib/connection";
import { cx, floatCls, Spinner } from "./ui";

// Over every page while Cot does not answer.
export function Lost() {
  const at = useLost();
  if (!at) return null;
  return (
    <p role="alert" data-testid="lost" className={cx(floatCls, "pointer-events-none fixed! top-2 left-1/2 z-50 flex w-max max-w-[calc(100vw-2rem)] -translate-x-1/2 items-center gap-2 rounded-control! px-3 py-1.5 phone:top-16")}>
      <Spinner className="size-3.5 shrink-0" />{lostText(at)}
    </p>
  );
}
