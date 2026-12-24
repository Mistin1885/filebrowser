import { afterEach, describe, expect, it, vi } from 'vitest';
import coreIcons from './icon-inventory-core.json';
import fullIcons from './icon-inventory-full.json';
import { loadCoreIcons, loadFullIcons } from './loadFullIcons.js';
import { getIconClass } from './material-symbols.js';

afterEach(() => {
  vi.unstubAllGlobals();
  document.documentElement.classList.remove('icons-core', 'icons-full');
});

describe('Material Symbols fonts', () => {
  it('keeps editor actions available from the preloaded font', () => {
    for (const name of ['undo', 'redo', 'content_cut', 'content_copy', 'content_paste', 'select_all', 'format_bold', 'more_horiz']) {
      expect(getIconClass(name)).toBe('material-symbols');
    }
  });

  it('uses the full font only for supported extra glyphs', () => {
    const extra = fullIcons.names.find(name => !coreIcons.includes(name));
    expect(extra).toBeDefined();
    expect(getIconClass(extra)).toBe('material-symbols material-symbols-extra');
    expect(getIconClass('not_a_real_icon')).toBe('material-symbols material-symbols-unavailable');
  });

  it('marks a font ready only when its own face has loaded', async () => {
    const load = vi.fn()
      .mockResolvedValueOnce([{ status: 'loaded' }])
      .mockResolvedValueOnce([])
      .mockRejectedValueOnce(new Error('Network failure'))
      .mockResolvedValueOnce([{ status: 'loaded' }]);
    vi.stubGlobal('document', {
      documentElement: document.documentElement,
      fonts: { load },
    });
    const root = document.documentElement;
    expect(await loadCoreIcons()).toBe(true);
    expect(root.classList.contains('icons-core')).toBe(true);
    expect(await loadFullIcons()).toBe(false);
    expect(await loadFullIcons()).toBe(false);
    expect(root.classList.contains('icons-full')).toBe(false);
    expect(await loadFullIcons()).toBe(true);
    expect(root.classList.contains('icons-full')).toBe(true);
  });
});
