import { PageBar } from "../app/PageBar";

/** A destination that is in the navigation but not built yet. */
export function Soon({ title }: { title: string }) {
  return (
    <>
      <PageBar title={title} />
      <div className="empty">
        <p>Em breve.</p>
      </div>
    </>
  );
}
