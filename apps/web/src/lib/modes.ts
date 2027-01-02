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
// some can also plan first.
export function useModes(offered?: Mode[], side?: Side): Mode[] {
  const auto = useAutoMode(side)?.available;
  const computer = useLocal() && !useShared(side).cloud;
  return [
    { id: "ask", name: names.ask, description: "Asks before edits and commands." },
    { id: "auto", name: auto ? names.auto : "Auto (off)", description: auto ? "Allows safe steps and asks about the rest." : "Turn it on under Settings → General.", off: !auto },
    { id: "yolo", name: names.yolo, description: computer ? "Allows everything, without a sandbox." : "Allows everything." },
    ...(offered?.some((m) => m.id === "plan") ? [{ id: "plan", name: names.plan, description: "Plans before it changes anything." }] : []),
  ];
}
