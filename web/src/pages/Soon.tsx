import { PageBar } from "../app/PageBar";

/** A destination that is in the navigation but not built yet: says what it will hold. */
export function Soon({ title, text }: { title: string; text: string }) {
  return (
    <>
      <PageBar title={title} />
      <div className="empty">
        <p>{text}</p>
      </div>
    </>
  );
}
