import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Compare } from "./Compare";

describe("Compare", () => {
  it("stacks the RAW under the edit, clipped at the range's position", () => {
    render(<Compare rawSrc="/api/assets/4/thumb/large" editSrc="/api/assets/5/thumb/large" name="rio-03.jpg" />);
    expect(screen.getByRole("img", { name: "rio-03.jpg (RAW)" }).getAttribute("src")).toBe("/api/assets/4/thumb/large");
    const edit = screen.getByRole("img", { name: "rio-03.jpg" });
    expect(edit.getAttribute("src")).toBe("/api/assets/5/thumb/large");
    const range = screen.getByRole("slider", { name: "Posição da comparação" });
    expect((range as HTMLInputElement).value).toBe("50");
    fireEvent.change(range, { target: { value: "30" } });
    expect(edit.style.clipPath).toBe("inset(0px 0px 0px 30%)"); // jsdom writes inset(0 0 0 30%) with units
    screen.getByText("RAW");
    screen.getByText("Editada");
  });
});
