import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderApp } from "../../test/fixtures";
import { galleryApi } from "../../test/gallery";
import { Folder } from "../../pages/Folder";

const openViewer = async (name: string) => {
  galleryApi();
  renderApp(<Routes><Route path="/pasta/:id" element={<Folder />} /></Routes>, undefined, "/pasta/2");
  (await screen.findByRole("button", { name: new RegExp(`^Abrir ${name}`) })).click();
  return screen.findByRole("dialog", { name });
};

/** Gives the page the Fullscreen API; `fullscreenElement` is whatever the test sets before it fires the event. */
function mockApi() {
  const request = vi.fn(() => Promise.resolve());
  Object.defineProperty(document, "fullscreenEnabled", { value: true, configurable: true });
  Object.defineProperty(document, "fullscreenElement", { value: null, configurable: true, writable: true });
  Object.defineProperty(document, "exitFullscreen", { value: vi.fn(() => Promise.resolve()), configurable: true });
  Object.defineProperty(HTMLElement.prototype, "requestFullscreen", { value: request, configurable: true, writable: true });
  return request;
}
const enter = (el: Element | null) => act(() => { (document as { fullscreenElement: Element | null }).fullscreenElement = el; document.dispatchEvent(new Event("fullscreenchange")); });

afterEach(() => {
  for (const k of ["fullscreenEnabled", "fullscreenElement", "exitFullscreen"]) delete (document as unknown as Record<string, unknown>)[k];
  delete (HTMLElement.prototype as unknown as Record<string, unknown>).requestFullscreen;
});

describe("Viewer full screen", () => {
  it("shows the button for a photo and not for a video", async () => {
    const viewer = await openViewer("a.jpg");
    expect(within(viewer).getByRole("button", { name: "Tela cheia", pressed: false })).toBeTruthy();
    within(viewer).getByRole("button", { name: "Fechar" }).click();
    (await screen.findByRole("button", { name: /^Abrir c\.mp4/ })).click();
    const video = await screen.findByRole("dialog", { name: "c.mp4" });
    expect(within(video).queryByRole("button", { name: /tela cheia/i })).toBeNull();
  });

  it("asks the stage for full screen and follows the fullscreenchange event", async () => {
    const request = mockApi();
    const viewer = await openViewer("a.jpg");
    within(viewer).getByRole("button", { name: "Tela cheia" }).click();
    expect(request).toHaveBeenCalledTimes(1);
    const stage = viewer.querySelector(".viewer-stage");
    expect(request.mock.contexts[0]).toBe(stage);
    enter(stage);
    expect(await within(viewer).findByRole("button", { name: "Sair da tela cheia", pressed: true })).toBeTruthy();
    within(viewer).getByRole("button", { name: "Sair da tela cheia" }).click();
    expect(document.exitFullscreen).toHaveBeenCalled();
    enter(null); // Esc or the browser's own exit
    expect(await within(viewer).findByRole("button", { name: "Tela cheia", pressed: false })).toBeTruthy();
  });

  it("falls back to the immersive class without the API, and Esc leaves it before closing", async () => {
    const viewer = await openViewer("a.jpg");
    within(viewer).getByRole("button", { name: "Tela cheia" }).click();
    await waitFor(() => expect(viewer.classList.contains("immersive")).toBe(true));
    expect(within(viewer).getByRole("button", { name: "Sair da tela cheia", pressed: true })).toBeTruthy();
    const cancel = new Event("cancel", { cancelable: true });
    fireEvent(viewer, cancel);
    expect(cancel.defaultPrevented).toBe(true);
    await waitFor(() => expect(viewer.classList.contains("immersive")).toBe(false));
    const again = new Event("cancel", { cancelable: true });
    fireEvent(viewer, again);
    expect(again.defaultPrevented).toBe(false); // not immersive: the dialog closes as usual
  });

  it("f toggles, and goes to the immersive fallback when the browser refuses", async () => {
    const request = mockApi();
    request.mockImplementation(() => Promise.reject(new Error("denied")));
    const viewer = await openViewer("a.jpg");
    const press = (init: KeyboardEventInit) => act(async () => { document.dispatchEvent(new KeyboardEvent("keydown", { key: "f", ...init })); });
    await press({});
    await waitFor(() => expect(viewer.classList.contains("immersive")).toBe(true));
    expect(request).toHaveBeenCalled();
    await press({ ctrlKey: true });
    expect(viewer.classList.contains("immersive")).toBe(true);
    await press({});
    expect(viewer.classList.contains("immersive")).toBe(false);
  });
});
