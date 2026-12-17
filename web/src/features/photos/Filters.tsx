import type { Facets } from "../../api/types";
import { Switch } from "../../ui/Switch";

/** The filters of Fotos as the URL holds them; an empty string is "not set". */
export interface FilterValues {
  from: string;
  to: string;
  camera: string;
  lens: string;
  rating_min: string;
  label: string;
  kind: "" | "photo" | "video";
  favorite: boolean;
}

/** A value the URL names that the menu does not list (a shared link of a camera since removed) stays selectable. */
const withCurrent = (list: Facets["cameras"], current: string) => (current && !list.some((f) => f.value === current) ? [...list, { value: current, count: 0 }] : list);

/** The filter fields, in the page on a desktop and in a sheet on a phone. `onChange` gets only what changed. */
export function Filters({ value, onChange, facets, any, onClear }: {
  value: FilterValues;
  onChange: (patch: Partial<FilterValues>) => void;
  facets: Facets | undefined;
  /** At least one filter is set. */
  any: boolean;
  onClear: () => void;
}) {
  const menu = (id: string, label: string, key: "camera" | "lens" | "label", list: Facets["cameras"]) => (
    <div className="field-row">
      <label htmlFor={id}>{label}</label>
      <select id={id} value={value[key]} onChange={(e) => onChange({ [key]: e.target.value })}>
        <option value="">Todas</option>
        {withCurrent(list, value[key]).map((f) => <option key={f.value} value={f.value}>{f.value}{f.count ? ` (${f.count})` : ""}</option>)}
      </select>
    </div>
  );
  return (
    <div className="filters">
      <div className="field-row">
        <label htmlFor="f-from">De</label>
        <input id="f-from" type="date" value={value.from} max={value.to || undefined} onChange={(e) => onChange({ from: e.target.value })} />
      </div>
      <div className="field-row">
        <label htmlFor="f-to">Até</label>
        <input id="f-to" type="date" value={value.to} min={value.from || undefined} onChange={(e) => onChange({ to: e.target.value })} />
      </div>
      {menu("f-camera", "Câmera", "camera", facets?.cameras ?? [])}
      {menu("f-lens", "Lente", "lens", facets?.lenses ?? [])}
      <div className="field-row">
        <label htmlFor="f-rating">Estrelas</label>
        <select id="f-rating" value={value.rating_min} onChange={(e) => onChange({ rating_min: e.target.value })}>
          <option value="">Todas</option>
          {[1, 2, 3, 4].map((n) => <option key={n} value={n}>{n} ou mais</option>)}
          <option value="5">5</option>
        </select>
      </div>
      {menu("f-label", "Cor", "label", facets?.labels ?? [])}
      <div className="field-row">
        <label htmlFor="f-kind">Tipo</label>
        <select id="f-kind" value={value.kind} onChange={(e) => onChange({ kind: e.target.value as FilterValues["kind"] })}>
          <option value="">Fotos e vídeos</option>
          <option value="photo">Só fotos</option>
          <option value="video">Só vídeos</option>
        </select>
      </div>
      <div className="field-row">
        <span className="lr-label">Só favoritas</span>
        <Switch label="Só favoritas" checked={value.favorite} onChange={(favorite) => onChange({ favorite })} />
      </div>
      {any && <button type="button" className="btn ghost" onClick={onClear}>Limpar filtros</button>}
    </div>
  );
}
