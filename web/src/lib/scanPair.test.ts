import { describe, expect, it } from 'vitest';
import { parsePairLink } from './scanPair';

describe('parsePairLink', () => {
  const id = 'b'.repeat(32);
  it('reads a Wi-Fi link', () => {
    expect(parsePairLink('http://192.168.1.5:7790/#pair=abc')).toEqual({ server: 'http://192.168.1.5:7790', code: 'abc' });
  });
  it('keeps the relay path so the phone reaches the Mac through it', () => {
    expect(parsePairLink(`https://manager.example.com/r/${id}/#pair=abc`)).toEqual({ server: `https://manager.example.com/r/${id}`, code: 'abc' });
  });
  it('refuses what is not a pairing link', () => {
    expect(parsePairLink('https://manager.example.com/')).toBeNull();
    expect(parsePairLink('javascript:alert(1)')).toBeNull();
    expect(parsePairLink('')).toBeNull();
  });
});
