import { describe, expect, it } from "vitest";
import { navItems } from "./nav";

describe("navItems", () => {
  it("has the five destinations, Galeria first, Fotos before Álbuns, and no Ajustes (it is reached through the avatar)", () => {
    expect(navItems.map((i) => i.label)).toEqual(["Galeria", "Fotos", "Álbuns", "Links", "Lixeira"]);
    expect(navItems.map((i) => i.to)).toEqual(["/", "/fotos", "/albuns", "/links", "/lixeira"]);
  });
});
