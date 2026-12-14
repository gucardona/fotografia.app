import { PageBar } from "../app/PageBar";

/** The photo grid. Empty until uploads exist. */
export function Gallery() {
  return (
    <>
      <PageBar title="Galeria" />
      <div className="empty">
        <p>Nenhuma foto ainda.</p>
      </div>
    </>
  );
}
