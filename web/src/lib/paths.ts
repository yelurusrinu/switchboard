/**
 * Path pieces that work for a Windows path as well as a Unix one.
 *
 * A Windows folder arrives from the server as `C:\Users\you\.dispatch\workspaces\default-agent`. Splitting that on "/" left
 * the whole string as the "folder name". The backslash is only treated as a separator when the path looks like a Windows
 * one (a drive letter or a \\server share), so a Unix path that happens to contain a backslash is untouched.
 */
export function isWindowsPath(path: string): boolean {
  return /^[A-Za-z]:[\\/]/.test(path) || path.startsWith('\\\\');
}

function separators(path: string): RegExp {
  return isWindowsPath(path) ? /[\\/]+/ : /\/+/;
}

/** The last segment: the part of a path that identifies it. */
export function baseName(path: string): string {
  const parts = path.split(separators(path)).filter(Boolean);
  return parts[parts.length - 1] || path;
}

/** Everything before the last segment ('' when there is none). */
export function dirName(path: string): string {
  const re = separators(path);
  const parts = path.split(re);
  while (parts.length && parts[parts.length - 1] === '') parts.pop();
  if (parts.length <= 1) return '';
  return path.slice(0, path.length - parts[parts.length - 1].length).replace(/[\\/]+$/, '');
}
