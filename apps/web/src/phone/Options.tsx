import type { ConfigOption, Mode } from "../lib/api";
import { modelName, optionList } from "../components/Options";
import { SelectRow } from "./Sheet";

// Model, effort and whatever else the agent offers, then the mode: a row each.
export function OptionRows({ config, values, modes, mode, disabled, onConfig, onMode }: {
  config?: ConfigOption[]; values?: Record<string, string>; modes?: Mode[]; mode?: string; disabled?: boolean;
  onConfig: (id: string, value: string) => void; onMode?: (id: string) => void;
}) {
  const { options, model } = optionList(config, values);
  return (
    <>
      {[...(model ? [model] : []), ...options.filter((x) => x !== model)].map((x) => (
        <SelectRow key={x.o.id} label={x === model ? "Model" : x.o.name} value={x.value} disabled={disabled} onChange={(v) => onConfig(x.o.id, v)}
          options={x.choices.map((c) => ({ value: c.value, name: c.name, short: x === model ? modelName({ name: c.name, value: c.value, choices: x.choices }) : undefined }))} />
      ))}
      {onMode && <ModeRow modes={modes} mode={mode} disabled={disabled} onMode={onMode} />}
    </>
  );
}

export function ModeRow({ modes, mode, disabled, onMode }: { modes?: Mode[]; mode?: string; disabled?: boolean; onMode: (id: string) => void }) {
  if (!modes?.length) return null;
  return <SelectRow label="Mode" value={mode} disabled={disabled} onChange={onMode} options={modes.map((m) => ({ value: m.id, name: m.name, disabled: m.off }))} />;
}
