import type { IconName } from "../ui/Icon";

export interface NavItem {
  to: string;
  label: string;
  icon: IconName;
  end?: boolean;
}

/** The destinations of the app. Ajustes is reached through the avatar. */
export const navItems: NavItem[] = [
  { to: "/", label: "Galeria", icon: "gallery", end: true },
  { to: "/fotos", label: "Fotos", icon: "photos" },
  { to: "/albuns", label: "Álbuns", icon: "albums" },
  { to: "/links", label: "Links", icon: "links" },
  { to: "/lixeira", label: "Lixeira", icon: "trash" },
];
