import { type RefObject, useEffect, useState } from "react";

/**
 * Full screen for a viewer stage: the browser's own where it allows it, else an "immersive" class on the dialog
 * (iPhone Safari only allows full screen for video). `f` toggles while `keys` is true. Leaving the viewer leaves full screen.
 */
export function useFullscreen(stage: RefObject<HTMLElement | null>, keys = true) {
  const [full, setFull] = useState(false); // the browser's full screen; it follows the fullscreenchange event
  const [immersive, setImmersive] = useState(false);
  const real = !!document.fullscreenEnabled && !!document.documentElement.requestFullscreen;

  const toggle = () => {
    if (full) void document.exitFullscreen();
    else if (immersive) setImmersive(false);
    else if (real && stage.current?.requestFullscreen) stage.current.requestFullscreen().catch(() => setImmersive(true));
    else setImmersive(true);
  };

  useEffect(() => {
    const el = stage.current;
    const onChange = () => setFull(document.fullscreenElement === el);
    document.addEventListener("fullscreenchange", onChange);
    return () => {
      document.removeEventListener("fullscreenchange", onChange);
      if (el && document.fullscreenElement === el) void document.exitFullscreen();
    };
  }, [stage]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "f" && keys && !(e.altKey || e.metaKey || e.ctrlKey || e.shiftKey)) toggle();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  });

  return {
    on: full || immersive,
    immersive,
    real,
    toggle,
    /** For the stage's onClick: a click on the photo itself toggles, like the button (the keyboard has `f`). */
    onPhotoClick: (e: { target: EventTarget }) => { if (e.target instanceof HTMLImageElement) toggle(); },
    /** The dialog's cancel (Esc): in immersive mode it leaves immersive mode instead of closing the viewer. */
    onCancel: (e: { preventDefault: () => void }) => { if (immersive) { e.preventDefault(); setImmersive(false); } },
  };
}
