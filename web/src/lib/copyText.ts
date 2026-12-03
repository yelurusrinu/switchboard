/**
 * Put text on the clipboard. In the Mac app's pet panel the web clipboard is
 * not reliable, so the shell's pasteboard is used there; elsewhere the
 * browser's clipboard, then the old select-and-copy for older WebKit.
 */
export async function copyText(text: string): Promise<boolean> {
  type Ask = { postMessage: (m: unknown) => Promise<unknown> };
  const pet = (window as unknown as { webkit?: { messageHandlers?: { petAsk?: Ask } } }).webkit?.messageHandlers?.petAsk;
  if (pet) {
    try {
      await pet.postMessage({ op: 'copy', text });
      return true;
    } catch {
      /* fall through */
    }
  }
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    /* fall through */
  }
  try {
    const box = document.createElement('textarea');
    box.value = text;
    box.style.position = 'fixed';
    box.style.opacity = '0';
    document.body.appendChild(box);
    box.select();
    const ok = document.execCommand('copy');
    box.remove();
    return ok;
  } catch {
    return false;
  }
}
