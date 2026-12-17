import { type PointerEvent, useState } from "react";

/**
 * The RAW and its edit in the same box, the edit on top clipped at a vertical line: the RAW shows left of it, the edit
 * right. A pointer (mouse or touch) drags the line; a visually hidden range does the same for the keyboard and screen readers.
 */
export function Compare({ rawSrc, editSrc, name }: { rawSrc: string; editSrc: string; name: string }) {
  const [x, setX] = useState(50);
  const move = (e: PointerEvent<HTMLDivElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    if (r.width) setX(Math.round(Math.min(100, Math.max(0, ((e.clientX - r.left) / r.width) * 100))));
  };
  return (
    <div
      className="compare"
      onPointerDown={(e) => { e.currentTarget.setPointerCapture(e.pointerId); move(e); }}
      onPointerMove={(e) => { if (e.currentTarget.hasPointerCapture(e.pointerId)) move(e); }}
    >
      <img src={rawSrc} alt={`${name} (RAW)`} decoding="async" draggable={false} />
      <img src={editSrc} alt={name} decoding="async" draggable={false} style={{ clipPath: `inset(0 0 0 ${x}%)` }} />
      <span className="compare-label raw" aria-hidden="true">RAW</span>
      <span className="compare-label edit" aria-hidden="true">Editada</span>
      <input className="visually-hidden" type="range" min={0} max={100} value={x} aria-label="Posição da comparação" onChange={(e) => setX(Number(e.target.value))} />
      <div className="compare-line" style={{ left: `${x}%` }}><span className="compare-handle" /></div>
    </div>
  );
}
