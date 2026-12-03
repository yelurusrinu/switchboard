import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { ImageViewer } from './ImageViewer';

describe('ImageViewer', () => {
  it('zooms with buttons, keys and ⌘-scroll, pans when zoomed, and Esc closes', () => {
    const onClose = vi.fn();
    render(<ImageViewer src="/x.png" name="scan.png" downloadHref="/x.png?d=1" onClose={onClose} />);
    const zoom = screen.getByTestId('viewer-zoom');
    expect(zoom.textContent).toBe('100%');
    fireEvent.click(screen.getByLabelText('Zoom in'));
    expect(zoom.textContent).toBe('150%');
    fireEvent.keyDown(window, { key: '+' });
    expect(zoom.textContent).toBe('225%');
    const img = screen.getByTestId('viewer-image');
    const stage = img.parentElement!;
    // Arrow keys pan when zoomed (dragging is checked in a real browser).
    fireEvent.keyDown(window, { key: 'ArrowLeft' });
    fireEvent.keyDown(window, { key: 'ArrowUp' });
    expect(img.style.transform).toContain('80px');
    fireEvent.keyDown(window, { key: '0' });
    expect(zoom.textContent).toBe('100%');
    fireEvent.wheel(screen.getByTestId('image-viewer'), { deltaY: -200, metaKey: true });
    expect(zoom.textContent).not.toBe('100%');
    fireEvent.doubleClick(stage);
    expect(zoom.textContent).toBe('100%');
    expect(screen.getByLabelText('Download').getAttribute('href')).toBe('/x.png?d=1');
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(onClose).toHaveBeenCalled();
  });
});
