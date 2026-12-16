import { describe, expect, it } from "vitest";
import { navItems } from "./nav";

describe("navItems", () => {
  it("has the four destinations, Galeria first, and no Ajustes (it is reached through the avatar)", () => {
    expect(navItems.map((i) => i.label)).toEqual(["Galeria", "Álbuns", "Links", "Lixeira"]);
    expect(navItems.map((i) => i.to)).toEqual(["/", "/albuns", "/links", "/lixeira"]);
  });
});
