# Full screen in the photo viewer

Asked by Gustavo on 2026-12-17: open a photo and put it in full screen. Today the viewer (`web/src/features/photos/Viewer.tsx`) shows the photo in a stage 62% tall with the panel below (phone) or beside it (desktop).

## Design

1. **A "Tela cheia" button** in the stage, top right (`icon-btn`, `aria-label="Tela cheia"` / `"Sair da tela cheia"`, `aria-pressed`), mirroring the close button at top left (same safe-area inset). Glyph `⛶`.
2. **Real full screen where the browser allows it:** when `document.fullscreenEnabled` and the stage has `requestFullscreen`, the button calls `stage.requestFullscreen()`; leaving calls `document.exitFullscreen()`. The state follows the `fullscreenchange` event (Esc or the browser's own exit turn it off). In full screen the stage fills the screen (CSS `:fullscreen` on `.viewer-stage`: height 100%, the image `max-height: 100vh`), the prev/next and close buttons stay on top.
3. **Immersive fallback** (iPhone Safari, which only allows full screen for video): a class `immersive` on the dialog makes the stage take the whole dialog (100dvh, the panel hidden). Same button and state.
4. **Keyboard:** `f` toggles (no modifiers, not while the album sheet is open), in the existing document key handler. Esc: in real full screen the browser leaves full screen first (the dialog stays open); in immersive mode Esc leaves immersive mode first instead of closing the viewer (handle the dialog's `cancel` event: when immersive, `preventDefault()` and leave it).
5. **Navigating** to the next/previous photo keeps full screen. Closing the viewer exits full screen.
6. **Videos:** the button only shows for photos (videos keep their own controls).
7. **Visitor page:** if `web/src/visitor/Visitor.tsx` reuses the viewer stage, the same button comes along; if it has its own viewer, add the same button there with the same behaviour. Keep it one shared hook (e.g. `useFullscreen(stageRef)`), no copy-paste.
8. **Out of scope:** pinch zoom, swipe between photos, slideshow, loading the original in full screen.

## Tests

- vitest: the button shows for a photo and not for a video; clicking calls `requestFullscreen` on the stage when available (mock it) and toggles `aria-pressed` on `fullscreenchange`; without the API it toggles the `immersive` class; `f` toggles; in immersive mode the dialog's cancel leaves immersive mode and does not close; the visitor viewer has the button.
- e2e (desktop and phone): open a photo, press the button, the stage is full screen (desktop: `document.fullscreenElement` set; if headless Chromium refuses full screen, assert the immersive fallback instead and say so), press again, back to normal.

## Done when

web lint/typecheck/vitest/build and e2e pass; no Go change expected (`go test ./...` still passes).
