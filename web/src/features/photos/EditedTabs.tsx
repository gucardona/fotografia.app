import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";
import type { TabCounts } from "../../api/types";
import { Segmented } from "../../ui/Segmented";

type Tab = "editadas" | "nao-editadas" | "todas";
const _edited: Record<Tab, string> = { editadas: "1", "nao-editadas": "0", todas: "" };

/**
 * The tab of a listing from ?aba= and the edited= value the server takes for it. With no ?aba= it is Editadas, or Todas
 * once the listing named by `listing` (a folder id, the filters) turned out to have nothing edited.
 */
export function useEditedTab(listing: string) {
  const [params, setParams] = useSearchParams();
  const [emptyFor, setEmptyFor] = useState<string | null>(null);
  const aba = params.get("aba");
  const tab: Tab = aba === "editadas" || aba === "nao-editadas" || aba === "todas" ? aba : emptyFor === listing ? "todas" : "editadas";
  const set = (t: Tab) => setParams((p) => { const next = new URLSearchParams(p); next.set("aba", t); return next; }, { replace: true });
  return { tab, edited: _edited[tab], set, noneEdited: () => setEmptyFor(listing) };
}

/** Editadas / Não editadas / Todas with their counts; Todas replaces an empty Editadas, and no tabs show when
 * either side is empty, since then they would all list the same. */
export function EditedTabs({ counts, tab }: { counts: TabCounts | undefined; tab: ReturnType<typeof useEditedTab> }) {
  const none = counts?.edited === 0;
  const { noneEdited } = tab;
  useEffect(() => {
    if (none) noneEdited();
  }, [none, noneEdited]);
  if (!counts || counts.edited === 0 || counts.unedited === 0) return null;
  return (
    <Segmented label="Mostrar" value={tab.tab} onChange={tab.set} options={[
      { value: "editadas", label: `Editadas ${counts.edited}` },
      { value: "nao-editadas", label: `Não editadas ${counts.unedited}` },
      { value: "todas", label: `Todas ${counts.edited + counts.unedited}` },
    ]} />
  );
}
