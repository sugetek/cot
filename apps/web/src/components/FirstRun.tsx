import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { get, installable, type AuthStatus } from "../lib/api";
import { useLocal } from "../lib/cloud";
import { ConnectModal } from "../pages/Credentials";
import { settingsLink } from "../pages/Settings";
import { BrandIcon } from "./BrandIcon";
import { cx } from "./ui";

// Whether this user has connected no agent yet. Undefined until it is known.
// On the user's own computer, agents use the logins they have there.
export function useFirstRun() {
  const local = useLocal();
  const q = useQuery({ queryKey: ["auth"], queryFn: () => get<AuthStatus[]>("/auth"), enabled: !local });
  if (local) return false;
  return q.data && !q.data.some((h) => installable(h) && h.connection);
}

// What a new user has to do before the first session, where they look for it.
export function FirstRun({ className }: { className?: string }) {
  const nav = useNavigate();
  const q = useQuery({ queryKey: ["auth"], queryFn: () => get<AuthStatus[]>("/auth") });
  const [connecting, setConnecting] = useState<AuthStatus | null>(null);
  const agents = (q.data ?? []).filter((h) => installable(h) && !h.connection);
  const gh = q.data?.find((h) => h.id === "gh" && !h.connection);
  const button = (h: AuthStatus) => (
    <button key={h.id} type="button" onClick={() => setConnecting(h)}
      className="inline-flex items-center gap-2 rounded-tile bg-raised py-1 pr-3 pl-1 text-label shadow-edge transition-colors duration-150 hover:bg-fill phone:min-h-11">
      <BrandIcon id={h.id} name={h.display_name} size="sm" />{h.display_name}
    </button>
  );
  return (
    <section data-testid="first-run" aria-label="First steps" className={cx("space-y-3", className)}>
      <div>
        <h2 className="mb-2 text-title">Connect an agent to start.</h2>
        <div className="flex flex-wrap gap-2">{agents.map(button)}</div>
      </div>
      {gh && (
        <div>
          <p className="mb-2 text-ink-soft">Then connect GitHub, if the agent should work on your repositories.</p>
          <div className="flex">{button(gh)}</div>
        </div>
      )}
      {connecting && <ConnectModal h={connecting} onClose={() => setConnecting(null)}
        signIn={() => nav(settingsLink("credentials"), { state: { signIn: connecting.id } })} />}
    </section>
  );
}
