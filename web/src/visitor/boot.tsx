import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { Visitor } from "./Visitor";

/** Starts the visitor page. It follows the system's light or dark scheme; a visitor has no saved theme. */
export function boot(el: HTMLElement) {
  createRoot(el).render(<StrictMode><Visitor token={location.pathname.split("/")[2] ?? ""} /></StrictMode>);
}
