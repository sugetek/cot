import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { AuthStatus, QuotaMeter } from "../lib/api";
import { useShared } from "../lib/cloud";
import { GaugeIcon, usageRowCls } from "./rows";
import { clock } from "../lib/schedule";
import { cx, Popover } from "./ui";

const isReset = (m: QuotaMeter) => !!m.resetsAt && Date.parse(m.resetsAt) <= Date.now();

// Pools the account has; extra usage that is off, for example, is not one.
const usable = (a?: AuthStatus) => (a?.quota?.pools ?? []).filter((p) => p.state !== "unavailable");

// A report without a reset time is trusted for a few hours. As cotd decides.
const fresh = (a?: AuthStatus) => !!a?.quota && Date.now() - Date.parse(a.quota.updated_at) < 5 * 3600_000;

const spent = (m: QuotaMeter, a?: AuthStatus) =>
  (m.status === "exceeded" || (m.usedPercent ?? 0) >= 100) && (m.resetsAt ? !isReset(m) : fresh(a));

// The meters of a plan's limits that say how much is used. Once one of them
// has reset, the report is out of date: until the agent sends a new one, only
// a limit that is still used up shows, such as a full week after the 5 hours.
export function meters(a?: AuthStatus): QuotaMeter[] {
  const ms = usable(a).flatMap((p) => p.meters.filter((m) => m.usedPercent != null));
  return ms.some(isReset) ? ms.filter((m) => spent(m, a)) : ms;
}

// The limit that stops each of the agent's pools; undefined for one that can
// still serve it.
export function blockers(a?: AuthStatus): (QuotaMeter | undefined)[] {
  return usable(a).map((p) => p.meters.find((m) => spent(m, a))
    ?? (p.state === "exhausted" && fresh(a) && !p.meters.some(isReset) ? { meterId: "", label: p.label } : undefined));
}

// Renders again when the next limit resets, as no new report comes then.
export function useResets(list?: AuthStatus[]) {
  const [, tick] = useState(0);
  const next = Math.min(...(list ?? []).flatMap((a) => usable(a).flatMap((p) => p.meters)).filter((m) => m.resetsAt && !isReset(m)).map((m) => Date.parse(m.resetsAt!)));
  useEffect(() => {
    if (next === Infinity) return;
    // At most a day at a time: setTimeout overflows at 24 days.
    const t = setTimeout(() => tick((n) => n + 1), Math.min(24 * 3600_000, Math.max(0, next - Date.now()) + 50));
    return () => clearTimeout(t);
  });
}

// From where a figure warns, for the plan and for the context alike.
export const level = (percent: number) => (percent >= 95 ? "danger" : percent >= 80 ? "warning" : "ok");
const tone = (m: QuotaMeter) => (m.status === "exceeded" ? "danger" : level(Math.max(m.usedPercent ?? 0, m.status === "warning" ? 80 : 0)));

export function resets(ts?: string) {
  if (!ts || Date.parse(ts) <= Date.now()) return ""; // passed: the next report says anew
  const m = Math.round((Date.parse(ts) - Date.now()) / 60000);
  if (m < 60) return `resets in ${m}m`;
  if (m < 48 * 60) return `resets in ${Math.floor(m / 60)}h${m % 60 ? ` ${m % 60}m` : ""}`;
  return `resets ${new Date(ts).toLocaleDateString(undefined, { weekday: "short", ...clock })}`;
}

function Bar({ m }: { m?: QuotaMeter }) {
  const t = m ? tone(m) : "ok";
  return (
    <span className="relative inline-block h-1.25 w-14 shrink-0 overflow-hidden rounded-pill bg-fill-hover" aria-hidden>
      <span className={cx("absolute inset-y-0 left-0 rounded-pill", t === "danger" ? "bg-danger-text" : t === "warning" ? "bg-waiting" : "bg-ink-medium")}
        style={{ width: `${Math.min(100, m?.usedPercent ?? 0)}%` }} />
    </span>
  );
}

// One line per limit: name, bar, percent and when it resets.
export function PlanMeters({ a, className }: { a: AuthStatus; className?: string }) {
  const ms = meters(a);
  if (!ms.length) return null;
  return (
    <div className={cx("flex flex-wrap gap-x-5 gap-y-1 text-caption text-ink-soft", className)}>
      {ms.map((m) => (
        <span key={m.meterId} className="inline-flex items-center gap-x-2 whitespace-nowrap phone:w-full phone:flex-wrap">
          {m.label ?? m.meterId}
          <Bar m={m} />
          <span className={cx("tabular-nums", tone(m) === "danger" ? "text-danger-text" : tone(m) === "warning" ? "text-warning-text" : "text-ink-medium")}>{Math.round(m.usedPercent!)}%</span>
          <span className="empty:hidden phone:basis-full">{resets(m.resetsAt)}</span>
        </span>
      ))}
    </div>
  );
}

// Next to the composer: the agent's most used plan limit. Hidden until the
// agent reports its limits; some agents never do. inline: every limit, as rows
// of the session's details instead.
export function PlanMeter({ harness, inline }: { harness?: string; inline?: boolean }) {
  const at = useShared();
  const q = useQuery({ queryKey: at.key("auth"), queryFn: () => at.get<AuthStatus[]>("/auth") });
  useResets(q.data);
  const a = q.data?.find((x) => x.id === harness);
  const ms = meters(a);
  const top = ms.reduce<QuotaMeter | undefined>((b, m) => (!b || (m.usedPercent ?? 0) > (b.usedPercent ?? 0) ? m : b), undefined);
  if (!harness || !a || !top) return null;
  if (inline) {
    return (
      <div role="group" aria-label={`${a.display_name} plan usage`} data-testid="plan">
        {ms.map((m) => (
          <div key={m.meterId} className={usageRowCls}>
            <GaugeIcon />
            <span className="min-w-0 flex-1">
              <span className="block truncate" title={m.label}>{m.label ?? "Plan"}</span>
              {resets(m.resetsAt) && <span className="block truncate text-caption text-ink-soft">{resets(m.resetsAt)}</span>}
            </span>
            <Bar m={m} />
            <span className={cx("w-9 text-right text-caption tabular-nums", tone(m) === "danger" ? "text-danger-text" : tone(m) === "warning" ? "text-warning-text" : "text-ink-soft")}>{Math.round(m.usedPercent!)}%</span>
          </div>
        ))}
      </div>
    );
  }
  const t = tone(top);
  return (
    <Popover testId="plan" label={`${a.display_name}: ${top.label ?? "limit"} ${Math.round(top.usedPercent!)}% used`} tip={`${top.label ?? "Plan"}: ${Math.round(top.usedPercent!)}% used`} panelClass="right-0 bottom-full mb-2 w-96 max-w-[calc(100vw-2rem)] p-3.5"
      buttonClass={cx("flex items-center gap-1.5 rounded-control px-2 py-1 text-caption tabular-nums transition-colors duration-150 hover:bg-fill hover:text-ink",
        t === "danger" ? "text-danger-text" : t === "warning" ? "text-warning-text" : "text-ink-soft")}
      button={<><Bar m={top} /><span className="whitespace-nowrap @max-3xl/composer:hidden">{top.label?.replace(/ limit$/, "") ?? "Plan"} {Math.round(top.usedPercent!)}%</span></>}>
      {() => (
        <>
          <p className="text-label">{a.display_name} plan usage</p>
          <div className="mt-2 space-y-1">
            {ms.map((m) => (
              <div key={m.meterId} className="flex items-center gap-2 text-caption">
                <span className="min-w-0 flex-1 truncate">{m.label ?? m.meterId}</span>
                <Bar m={m} />
                <span className="w-9 text-right tabular-nums">{Math.round(m.usedPercent!)}%</span>
                <span className="w-34 truncate text-ink-soft">{resets(m.resetsAt)}</span>
              </div>
            ))}
          </div>
        </>
      )}
    </Popover>
  );
}
