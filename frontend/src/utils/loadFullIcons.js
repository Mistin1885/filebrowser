async function loadIconFont(family, readyClass) {
  const root = document.documentElement;
  if (root.classList.contains(readyClass)) return true;
  if (!document.fonts?.load) return false;

  try {
    const faces = await document.fonts.load(`24px "${family}"`);
    if (!faces.some(face => face.status === 'loaded')) return false;
    root.classList.add(readyClass);
    return true;
  } catch {
    return false;
  }
}

export function loadCoreIcons() {
  return loadIconFont('Material Symbols Core', 'icons-core');
}

export function loadFullIcons() {
  return loadIconFont('Material Symbols Outlined', 'icons-full');
}

export function scheduleFullIcons() {
  const run = () => {
    void loadFullIcons();
  };

  if (window.requestIdleCallback) {
    window.requestIdleCallback(run, { timeout: 5000 });
  } else {
    setTimeout(run, 0);
  }
}
