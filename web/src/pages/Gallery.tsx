import { useFolders } from "../api/queries";
import type { FolderNode } from "../api/types";
import { PageBar } from "../app/PageBar";
import { Thumb } from "../features/photos/PhotoGrid";
import { prettyFolder } from "../lib/format";
import { ListGroup, ListRow } from "../ui/ListGroup";

const row = (f: FolderNode) => (
  <ListRow key={f.id} to={`/pasta/${f.id}`} label={prettyFolder(f.name)} value={f.moving ? "movendo…" : f.count} chevron
    icon={f.cover_asset_id ? <Thumb asset={{ id: f.cover_asset_id, name: "" }} /> : undefined} />
);

/** The folder tree as the photographer filed it: a year, then its events. A folder opens as one grid with everything under it. */
export function Gallery() {
  const { data, isPending, isError } = useFolders();
  const loose = data?.filter((f) => f.children.length === 0) ?? []; // a folder with no events under it (such as "Sem pasta")
  return (
    <>
      <PageBar title="Galeria" />
      {isPending && <div className="skeleton" />}
      {isError && <p className="error" role="alert">Não foi possível carregar a galeria.</p>}
      {data?.length === 0 && <div className="empty"><p>Nenhuma foto ainda.</p></div>}
      {data?.filter((f) => f.children.length > 0).map((year) => (
        <section key={year.id}>
          <h2 className="section-title">{prettyFolder(year.name)}</h2>
          <ListGroup>{year.children.map(row)}</ListGroup>
        </section>
      ))}
      {loose.length > 0 && <ListGroup className="loose">{loose.map(row)}</ListGroup>}
    </>
  );
}
