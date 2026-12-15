import { Sheet } from "../ui/Sheet";

/** The "+" sheet. A placeholder until sending photos is built. */
export function UploadSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Sheet open={open} onClose={onClose} label="Enviar fotos">
      <div className="sheet-head">
        <h2 className="sheet-title">Enviar fotos</h2>
        <button type="button" className="icon-btn" aria-label="Fechar" onClick={onClose}>✕</button>
      </div>
      <p className="muted">O envio de fotos pelo app chega em breve.</p>
    </Sheet>
  );
}
