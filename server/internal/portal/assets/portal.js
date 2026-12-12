// OvertureNX Portal — Shared Themezer UI Interactions (Sticky Glass Header, Menu Popover, Shortcuts, Copy)
(function () {
  const header = document.getElementById('tz-header');
  if (header) {
    const syncScroll = () => {
      if (window.scrollY > 8) {
        header.classList.add('is-stuck');
      } else {
        header.classList.remove('is-stuck');
      }
    };
    syncScroll();
    window.addEventListener('scroll', syncScroll, { passive: true });
  }

  // Menu dropdown popover
  const menuBtn = document.getElementById('tz-menu-btn');
  const menuPop = document.getElementById('tz-menu-popover');
  if (menuBtn && menuPop) {
    const setOpen = (open) => {
      menuBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
      menuPop.classList.toggle('is-open', open);
    };
    menuBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      setOpen(!menuPop.classList.contains('is-open'));
    });
    document.addEventListener('click', (e) => {
      if (!menuPop.contains(e.target) && e.target !== menuBtn) {
        setOpen(false);
      }
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') setOpen(false);
    });
  }

  // "/" keyboard shortcut focuses active search bar (Themezer behavior)
  document.addEventListener('keydown', (e) => {
    if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey) return;
    const tag = (document.activeElement && document.activeElement.tagName || '').toLowerCase();
    if (tag === 'input' || tag === 'textarea' || tag === 'select') return;
    const search = document.querySelector('[data-tz-search]');
    if (search) {
      e.preventDefault();
      search.focus();
      search.select();
    }
  });

  // One-click copy helper for Friend Codes / BAAS IDs
  document.querySelectorAll('[data-copy]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const val = btn.getAttribute('data-copy');
      if (!val) return;
      try {
        await navigator.clipboard.writeText(val);
        const orig = btn.innerHTML;
        btn.textContent = 'Copiado!';
        setTimeout(() => { btn.innerHTML = orig; }, 1400);
      } catch (_) {}
    });
  });
})();
