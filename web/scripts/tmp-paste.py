#!/usr/bin/env python3
"""Paste an image into the composer.

jcode's protocol cannot accept an image in a message (verified against the live
bridge; see backend/cmd/count/probe-images.py). The Manager writes the image next
to the session and inserts its path into the draft, which the agent can then open
with its own file tools.

The composer keeps working while an upload is in flight, and a failure is stated
rather than swallowed: silently dropping a pasted screenshot is worse than saying
it did not work.
"""
import io
import sys

path = "src/components/SessionDetail.tsx"
source = io.open(path, encoding="utf-8").read()

# --- state and handler -------------------------------------------------------
OLD = """  const [confirmingArchive, setConfirmingArchive] = useState(false);"""
NEW = """  const [confirmingArchive, setConfirmingArchive] = useState(false);
  // Pasted images being written to disk, and anything that went wrong doing it.
  const [uploading, setUploading] = useState(0);
  const [pasteError, setPasteError] = useState<string | null>(null);"""
if OLD not in source:
    sys.exit("composer state not found")
source = source.replace(OLD, NEW, 1)

OLD = """  const submit = () => {"""
NEW = """  /**
   * Handle images on the clipboard.
   *
   * Returns true when it consumed the paste, so plain text still pastes normally.
   * The file is written beside the session and its path is appended to the draft,
   * because the harness has no way to receive the bytes.
   */
  const handlePastedFiles = (files: File[]): boolean => {
    const images = files.filter((file) => file.type.startsWith('image/'));
    if (images.length === 0) return false;

    for (const file of images) {
      setUploading((count) => count + 1);
      const reader = new FileReader();
      reader.onerror = () => {
        setUploading((count) => count - 1);
        setPasteError('That image could not be read from the clipboard.');
      };
      reader.onload = async () => {
        try {
          const result = String(reader.result ?? '');
          // FileReader gives a data: URL; the server accepts either form, but
          // sending just the payload keeps the request smaller.
          const comma = result.indexOf(',');
          const data = comma >= 0 ? result.slice(comma + 1) : result;
          const saved = await api.uploadImage(sessionId, data, file.type);
          // Append the path on its own line so it survives whatever else is
          // being typed, and reads as a reference rather than prose.
          setDraft(draftRef.current ? `${draftRef.current}\\n${saved.path}` : saved.path);
          setPasteError(null);
        } catch (error) {
          setPasteError((error as Error).message);
        } finally {
          setUploading((count) => count - 1);
        }
      };
      reader.readAsDataURL(file);
    }
    return true;
  };

  const submit = () => {"""
if OLD not in source:
    sys.exit("submit not found")
source = source.replace(OLD, NEW, 1)

# --- the composer ------------------------------------------------------------
OLD = """        <Textarea
          value={draft}
          onChange={(event) => setDraft(event.target.value)}"""
NEW = """        <Textarea
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
          onPaste={(event) => {
            const files = Array.from(event.clipboardData?.files ?? []);
            // Only intercept when the clipboard actually holds an image, so
            // ordinary text and code paste exactly as before.
            if (handlePastedFiles(files)) event.preventDefault();
          }}
          onDragOver={(event) => {
            if (Array.from(event.dataTransfer?.types ?? []).includes('Files')) {
              event.preventDefault();
            }
          }}
          onDrop={(event) => {
            const files = Array.from(event.dataTransfer?.files ?? []);
            if (handlePastedFiles(files)) event.preventDefault();
          }}"""
if OLD not in source:
    sys.exit("textarea not found")
source = source.replace(OLD, NEW, 1)

# --- status line -------------------------------------------------------------
OLD = """          <span className="text-xs text-fg-muted">Enter to send, Shift+Enter for a new line</span>"""
NEW = """          <span className="text-xs text-fg-muted">
            {uploading > 0
              ? `Saving ${uploading} image${uploading === 1 ? '' : 's'}…`
              : 'Enter to send, Shift+Enter for a new line. Paste an image to attach it.'}
          </span>"""
if OLD not in source:
    sys.exit("composer hint not found")
source = source.replace(OLD, NEW, 1)

OLD = """        {send.isError && <p className="mt-2 text-xs text-danger">{(send.error as Error).message}</p>}"""
NEW = """        {send.isError && <p className="mt-2 text-xs text-danger">{(send.error as Error).message}</p>}
        {pasteError && (
          // Saying so beats a screenshot vanishing with no explanation.
          <p className="mt-2 text-xs text-danger">
            {pasteError}{' '}
            <button
              type="button"
              onClick={() => setPasteError(null)}
              className="underline decoration-dotted"
            >
              Dismiss
            </button>
          </p>
        )}"""
if OLD not in source:
    sys.exit("send error line not found")
source = source.replace(OLD, NEW, 1)

io.open(path, "w", encoding="utf-8").write(source)
print("SessionDetail.tsx: paste and drop handling added")
