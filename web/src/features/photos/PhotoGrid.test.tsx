import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { AssetItem } from "../../api/types";
import { item } from "../../test/gallery";
import { PhotoGrid } from "./PhotoGrid";

describe("PhotoGrid pair badges", () => {
  it("marks an edit with RAW and a RAW that has an edit with Editada", () => {
    const assets = [
      item(5, "rio-03.jpg", "2026-09-06T08:00:00", { raw_id: 4, edited: false }),
      item(4, "rio-03.ARW", "2026-09-06T08:00:00", { raw_id: null, edited: true }),
    ] as AssetItem[];
    render(<PhotoGrid assets={assets} onOpen={() => {}} />);
    expect(within(screen.getByRole("button", { name: "Abrir rio-03.jpg" })).getByText("RAW")).toBeTruthy();
    const raw = screen.getByRole("button", { name: /^Abrir rio-03\.ARW/ });
    expect(raw.getAttribute("aria-label")).toMatch(/, editada$/);
    expect(within(raw).getByText("Editada")).toBeTruthy();
  });
});
