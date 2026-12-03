/**
 * A file dropped where nothing takes it must not open in the window.
 *
 * With no handler, the browser (and the Mac app's web view) answers a dropped file by navigating to it: the whole app is replaced
 * by the file, a PDF viewer or a picture, with no way back but reloading, and anything half-written is gone. Only the places that
 * attach files (a composer, the pet's box) say they accept a drop; everywhere else this takes it and does nothing.
 *
 * It listens at the window in the bubbling phase, so anything that wants the drop has already had it and, if it did, has called
 * preventDefault. It only acts on drags that carry files, so dragging text, a row or a group is untouched.
 */
export function installDropGuard(target: Window = window): () => void {
  const carriesFiles = (e: DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes('Files');
  const over = (e: DragEvent) => {
    if (!carriesFiles(e) || e.defaultPrevented) return;
    // Not a place for it: show the "no" cursor instead of the copy one, and allow nothing.
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'none';
    e.preventDefault();
  };
  const drop = (e: DragEvent) => {
    if (!carriesFiles(e)) return;
    // Whether or not someone handled it, the window itself never navigates to the file.
    e.preventDefault();
  };
  target.addEventListener('dragover', over);
  target.addEventListener('drop', drop);
  return () => {
    target.removeEventListener('dragover', over);
    target.removeEventListener('drop', drop);
  };
}
