import { useQuery } from "@tanstack/react-query";
import type { AutoMode, Mode } from "./api";
import { useLocal, useShared, type Side } from "./cloud";

// Cot's own permission modes, the same for every agent.

export const askMode = "ask";

const names: Record<string, string> = { ask: "Ask", auto: "Auto", yolo: "YOLO", plan: "Plan" };
export const modeName = (id?: string) => names[id || askMode] ?? names.ask;

export function useAutoMode(side?: Side) {
  const at = useShared(side);
  return useQuery({ queryKey: at.key("auto-mode"), queryFn: () => at.get<AutoMode>("/auto-mode"), retry: false }).data;
}

// The modes to choose from. offered are the agent's own, if they are known:
// some can also plan first. Without an auto mode of its own, the agent needs a
// decision model for Auto.
export function useModes(agent?: string, offered?: Mode[], side?: Side): Mode[] {
  const by = useAutoMode(side);
  const auto = !by || by.available || !!by.agents?.includes(agent ?? "");
  // Say who reads the messages and commands: only admins see the setting.
  const judge = by?.available && !by.agents?.includes(agent ?? "") ? by.providers.find((p) => p.id === by.provider)?.name : undefined;
  const local = useLocal(), there = useShared(side).cloud; // two hooks: && would skip one
  const computer = local && !there;
  return [
    { id: "ask", name: names.ask, description: "Asks before edits and commands." },
    { id: "auto", name: auto ? names.auto : "Auto (off)", description: auto ? (judge ? `${judge} allows safe steps and asks about the rest.` : "Allows safe steps and asks about the rest.") : computer ? "Not available on this computer." : by?.editable === false ? "Needs a decision model from an admin." : "Needs a decision model: Settings → Server.", off: !auto },
    { id: "yolo", name: names.yolo, description: computer ? "Allows everything, without a sandbox." : "Allows everything." },
    ...(offered?.some((m) => m.id === "plan") ? [{ id: "plan", name: names.plan, description: "Plans before it changes anything." }] : []),
  ];
}

// The mode used last, which the next session starts in. This computer has its
// own: what is fine in a sandbox may not be here.
const last = (side: Side) => `cot.mode.${side}`;
export const lastMode = (side: Side) => localStorage.getItem(last(side)) || askMode;
export const rememberMode = (mode: string, side: Side) => localStorage.setItem(last(side), mode);
