/** "2026-09-Serra-Catarinense" style folder names as people read them: the date prefix dropped, hyphens as spaces. */
export function prettyFolder(name: string): string {
  return name.replace(/^\d{4}(-\d{2}(-(\d{2}|xx))?)?_/, "").replaceAll("-", " ");
}

/** "6 de setembro de 2026" from the date part of a taken_at; "Sem data" when the file has none. */
export function dayLabel(takenAt: string | null): string {
  if (!takenAt) return "Sem data";
  return new Date(`${takenAt.slice(0, 10)}T12:00:00Z`).toLocaleDateString("pt-BR", { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
}
