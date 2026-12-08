// Author: Sunil Jain, CyberinQ LLC — Entitlement-aware navigation & role visibility (/api/v1/entitlements).
(() => {
  'use strict';

  function normalizePath(href) {
    if (!href) return '';
    try {
      const u = new URL(href, 'http://localhost');
      return u.pathname;
    } catch {
      return String(href).split('?')[0];
    }
  }

  function lockedTierFor(path, lockedRoutes) {
    if (!lockedRoutes || typeof lockedRoutes !== 'object') return '';
    if (lockedRoutes[path]) return lockedRoutes[path];
    if ((path === '/ceo' || path === '/ceo-dashboard') && lockedRoutes['/static/ceo_dashboard.html']) {
      return lockedRoutes['/static/ceo_dashboard.html'];
    }
    return '';
  }

  function applyEntitlements(ent) {
    if (!ent || typeof ent !== 'object') return;
    const locked = ent.locked_routes || {};
    const canViewCosting = ent.can_view_costing !== false;

    // 1. Badge locked bundle links and hide CEO-only Costing links for non-CEO editors
    if (typeof document.querySelectorAll === 'function') {
      document.querySelectorAll('a[href]').forEach(a => {
        const p = normalizePath(a.getAttribute('href'));
        if (!canViewCosting && (p === '/costing' || p === '/static/costing.html')) {
          a.hidden = true;
          a.style.display = 'none';
          return;
        }
        const tier = lockedTierFor(p, locked);
        if (!tier || a.dataset?.entitlementLocked) return;
        if (a.dataset) a.dataset.entitlementLocked = tier;
        a.style.opacity = '0.58';
        a.title = `Available in ${tier} bundle`;
        const badge = document.createElement('span');
        badge.className = 'ag-lock-badge';
        badge.textContent = ` [${tier}]`;
        badge.style.fontSize = '11px';
        badge.style.fontWeight = '700';
        badge.style.color = '#92400e';
        a.appendChild(badge);
      });
    }

    // 2. When unified workspace header is mounted, integrate role & plan subtly without stacking a second bar!
    const unifiedNav = document.getElementById('agiparel-workspace-navigation');
    if (unifiedNav) {
      const userPill = document.getElementById('ag-nav-user-pill');
      if (userPill && ent.operator) {
        userPill.textContent = `${ent.operator} · ${canViewCosting ? 'Approver' : 'Editor'}`;
        userPill.hidden = false;
      }
      const planTag = document.getElementById('ag-footer-plan-tag');
      if (planTag && ent.bundle) {
        planTag.textContent = `Plan: ${String(ent.bundle).replace(/_/g, ' ')}`;
        planTag.hidden = false;
      }
      return;
    }

    // 3. Standalone fallback (pages without unified workspace_nav.js)
    if (document.getElementById('ag-entitlement-strip')) return;
    const strip = document.createElement('div');
    strip.id = 'ag-entitlement-strip';
    strip.setAttribute('role', 'navigation');
    strip.setAttribute('aria-label', 'Agiparel Command & Entitlement Bar');
    strip.style.display = 'flex';
    strip.style.flexWrap = 'wrap';
    strip.style.alignItems = 'center';
    strip.style.justifyContent = 'space-between';
    strip.style.gap = '10px';
    strip.style.padding = '7px 14px';
    strip.style.background = '#f8fafc';
    strip.style.borderBottom = '1px solid #e2e8f0';
    strip.style.fontSize = '12px';

    const left = document.createElement('div');
    left.style.display = 'flex';
    left.style.flexWrap = 'wrap';
    left.style.gap = '10px';
    left.style.alignItems = 'center';

    const quickLinks = [
      { label: 'RFID Pool', href: '/rfid-tags' },
      { label: 'Costing', href: '/costing' },
      { label: 'CEO Tower', href: '/ceo' }
    ];

    for (const item of quickLinks) {
      const a = document.createElement('a');
      a.setAttribute('href', item.href);
      a.textContent = item.label;
      a.style.textDecoration = 'none';
      a.style.fontWeight = '700';
      a.style.color = '#167e88';
      if (!canViewCosting && item.href === '/costing') {
        a.hidden = true;
        a.style.display = 'none';
      }
      const tier = lockedTierFor(item.href, locked);
      if (tier) {
        if (a.dataset) a.dataset.entitlementLocked = tier;
        a.style.color = '#64748b';
        a.style.opacity = '0.65';
        a.title = `Available in ${tier} bundle`;
        const b = document.createElement('span');
        b.className = 'ag-lock-badge';
        b.textContent = ` (${tier})`;
        a.appendChild(b);
      }
      left.appendChild(a);
    }

    const pill = document.createElement('span');
    pill.id = 'ag-entitlement-bundle-pill';
    pill.textContent = `Bundle: ${ent.bundle || 'enterprise'}`;
    pill.style.fontWeight = '700';
    pill.style.color = '#0f172a';
    pill.style.background = '#e0f2fe';
    pill.style.padding = '2px 9px';
    pill.style.borderRadius = '999px';

    strip.appendChild(left);
    strip.appendChild(pill);

    const mount = document.body;
    if (mount && typeof mount.insertBefore === 'function') {
      mount.insertBefore(strip, mount.firstChild || null);
    } else if (mount && typeof mount.appendChild === 'function') {
      mount.appendChild(strip);
    }
  }

  if (typeof fetch !== 'function') return;
  fetch('/api/v1/entitlements', { credentials: 'same-origin', cache: 'no-store' })
    .then(r => (r && r.ok ? r.json() : null))
    .then(ent => { if (ent) applyEntitlements(ent); })
    .catch(() => {});
})();
