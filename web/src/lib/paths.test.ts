import { describe, expect, it } from 'vitest';
import { baseName, dirName, isWindowsPath } from './paths';

describe('paths', () => {
  it('names the folder at the end of a Windows path', () => {
    expect(baseName('C:\\Users\\me\\.dispatch\\workspaces\\default-agent')).toBe('default-agent');
    expect(baseName('C:\\Users\\me\\proj\\')).toBe('proj');
    expect(dirName('C:\\Users\\me\\proj')).toBe('C:\\Users\\me');
  });
  it('leaves Unix paths exactly as before', () => {
    expect(baseName('/Users/me/proj/')).toBe('proj');
    expect(baseName('/Users/me/we\\ird')).toBe('we\\ird');
    expect(dirName('/Users/me/proj')).toBe('/Users/me');
    expect(isWindowsPath('/Users/me')).toBe(false);
  });
});
