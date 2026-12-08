// Author: Sunil Jain, 2026-10-28
// One unified enterprise header/footer across all 10 chapters and operational workspaces
// (OB Bulletin, Costing, RFID Pool, CEO Tower, Cutting SOP-2, Commissioning, Station).
(() => {
  'use strict';
  // Canonical chapter order is the same as the ten Home tiles. One source of
  // truth for both navigation and chapter accents; aliases keep older routes working.
  const chapters = [
    {href:'/factory-setup', phase:'factory', name:'Factory setup'},
    {href:'/buyer-review', phase:'buyer', name:'Buyer order'},
    {href:'/material-planning', phase:'material', name:'Plan material'},
    {href:'/stores', phase:'stores', name:'Fabric store'},
    {href:'/cutting', phase:'cutting', name:'Cutting'},
    {href:'/sewing', phase:'sewing', name:'Sewing'},
    {href:'/quality', phase:'quality', name:'Quality'},
    {href:'/packing', phase:'packing', name:'Packing'},
    {href:'/intelligence', phase:'reports', name:'Factory report'},
    {href:'/documents', phase:'documents', name:'Upload files'}
  ];
  const aliases = {
    '/onboarding':'/factory-setup', '/order-intake':'/buyer-review',
    '/planning':'/material-planning', '/sew01':'/sewing',
    '/plant':'/intelligence'
  };
  const operationalPages = {
    '/operation-bulletin': { phase: 'buyer', name: 'OB Bulletin', activeHref: '/operation-bulletin' },
    '/costing': { phase: 'buyer', name: 'Costing', activeHref: '/costing' },
    '/static/costing.html': { phase: 'buyer', name: 'Costing', activeHref: '/costing' },
    '/ceo': { phase: 'reports', name: 'CEO Tower', activeHref: '/ceo' },
    '/ceo-dashboard': { phase: 'reports', name: 'CEO Tower', activeHref: '/ceo' },
    '/static/ceo_dashboard.html': { phase: 'reports', name: 'CEO Tower', activeHref: '/ceo' },
    '/rfid-tags': { phase: 'stores', name: 'RFID Pool', activeHref: '/rfid-tags' },
    '/static/rfid_lifecycle.html': { phase: 'stores', name: 'RFID Pool', activeHref: '/rfid-tags' },
    '/cutting/sop2': { phase: 'cutting', name: 'Cutting Control Tower', activeHref: '' },
    '/commissioning': { phase: 'factory', name: 'Station Commissioning', activeHref: '' },
    '/operator-station': { phase: 'sewing', name: 'Operator Station', activeHref: '' },
    '/intelligence/production': { phase: 'reports', name: 'Production Evidence', activeHref: '' }
  };
  const path = location.pathname.replace(/\/$/, '') || '/';
  const canonicalPath = aliases[path] || path;
  const currentChapterIndex = chapters.findIndex(chapter => chapter.href === canonicalPath);
  const opPage = currentChapterIndex < 0 ? (operationalPages[canonicalPath] || null) : null;
  if (currentChapterIndex < 0 && !opPage) return;

  const mount = () => {
    if (document.getElementById('agiparel-workspace-navigation')) return;
    const activePhase = currentChapterIndex >= 0 ? chapters[currentChapterIndex].phase : opPage.phase;
    if (currentChapterIndex >= 0 || !document.body.dataset.agPhase) {
      document.body.dataset.agPhase = activePhase;
    }
    const sheet = document.createElement('link');
    sheet.rel = 'stylesheet';
    sheet.href = '/static/workspace_nav.css';
    document.head.append(sheet);

    // Light DOM is intentional: Aggie's existing portal.js uses getElementById.
    const header = document.createElement('header');
    header.id = 'agiparel-workspace-navigation';
    header.className = 'ag-chapter-bar no-print';
    const inner = document.createElement('div');
    inner.className = 'ag-chapter-bar-inner';

    // Left zone: Brand + Chapter Jump Switcher
    const leftGroup = document.createElement('div');
    leftGroup.className = 'ag-chapter-left';
    const brand = document.createElement('a');
    brand.href = '/'; brand.className = 'ag-chapter-brand';
    brand.setAttribute('aria-label', 'Agiparel Home');
    const pipe = document.createElement('span'); pipe.className = 'ag-chapter-pipe';
    pipe.setAttribute('aria-hidden', 'true');
    brand.append(pipe, document.createTextNode('agiparel'));
    leftGroup.append(brand);

    const jumpSel = document.createElement('select');
    jumpSel.className = 'ag-chapter-jump';
    jumpSel.setAttribute('aria-label', 'Switch workflow chapter');
    if (currentChapterIndex < 0) {
      const placeholder = document.createElement('option');
      placeholder.value = '';
      placeholder.textContent = 'Chapters (01–10)…';
      placeholder.selected = true;
      jumpSel.append(placeholder);
    }
    chapters.forEach((ch, idx) => {
      const opt = document.createElement('option');
      opt.value = ch.href;
      opt.textContent = `${String(idx + 1).padStart(2, '0')} · ${ch.name}`;
      if (idx === currentChapterIndex) opt.selected = true;
      jumpSel.append(opt);
    });
    jumpSel.addEventListener('change', () => {
      if (jumpSel.value) location.assign(jumpSel.value);
    });
    leftGroup.append(jumpSel);

    const actions = document.createElement('div'); actions.className = 'ag-chapter-actions';
    // Real chapter links, not browser history: both arrows work on direct entry,
    // refresh, and cross-chapter navigation. Endpoints omit unavailable arrows.
    const historyGroup = document.createElement('nav');
    historyGroup.className = 'ag-chapter-history-group';
    historyGroup.setAttribute('aria-label', 'Chapter navigation');
    if (currentChapterIndex > 0) {
      const previousChapter = chapters[currentChapterIndex - 1];
      const back = document.createElement('a');
      back.className = 'ag-chapter-history';
      back.href = previousChapter.href;
      back.setAttribute('aria-label', 'Previous module: ' + previousChapter.name);
      back.title = 'Previous module: ' + previousChapter.name;
      back.textContent = '←';
      historyGroup.append(back);
    }
    const home = document.createElement('a'); home.href = '/'; home.className = 'ag-chapter-home';
    home.setAttribute('aria-label', 'Home'); home.title = 'Factory Home';
    // Outline house icon, identical across every page.
    home.innerHTML = '<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m3 10 9-7 9 7v10a1 1 0 0 1-1 1h-5v-7H9v7H4a1 1 0 0 1-1-1z"/></svg>';
    historyGroup.append(home);
    if (currentChapterIndex >= 0 && currentChapterIndex < chapters.length - 1) {
      const nextChapter = chapters[currentChapterIndex + 1];
      const forward = document.createElement('a');
      forward.className = 'ag-chapter-history';
      forward.href = nextChapter.href;
      forward.setAttribute('aria-label', 'Next module: ' + nextChapter.name);
      forward.title = 'Next module: ' + nextChapter.name;
      forward.textContent = '→';
      historyGroup.append(forward);
    }
    actions.append(historyGroup);

    const opsLinks = document.createElement('nav');
    opsLinks.className = 'ag-chapter-ops-links';
    opsLinks.setAttribute('aria-label', 'Operational workspaces');
    const activeOpHref = opPage ? opPage.activeHref : '';
    for (const [href, labelText] of [
      ['/operation-bulletin', 'OB Bulletin'],
      ['/costing', 'Costing'],
      ['/rfid-tags', 'RFID Pool'],
      ['/ceo', 'CEO Tower']
    ]) {
      const a = document.createElement('a');
      a.href = href;
      a.textContent = labelText;
      a.className = 'ag-chapter-ops-pill' + (activeOpHref === href ? ' is-active' : '');
      if (activeOpHref === href) a.setAttribute('aria-current', 'page');
      opsLinks.append(a);
    }
    actions.append(opsLinks);

    const rolePill = document.createElement('span');
    rolePill.id = 'ag-nav-user-pill';
    rolePill.className = 'ag-nav-user-pill';
    rolePill.hidden = true;
    actions.append(rolePill);

    let aggie = document.getElementById('aggie-open');
    const hasExistingAggie = Boolean(aggie && document.getElementById('aggie-chat'));
    if (!aggie) {
      aggie = document.createElement('button'); aggie.type = 'button';
      aggie.id = 'aggie-open'; aggie.className = 'aggie-invite';
      aggie.setAttribute('aria-controls', 'aggie-chat'); aggie.setAttribute('aria-expanded', 'false');
    }
    aggie.classList.add('aggie-invite');
    aggie.setAttribute('aria-controls', 'aggie-chat');
    const face = document.createElement('span'); face.className = 'aggie-face';
    face.setAttribute('aria-hidden', 'true'); face.textContent = '✦';
    const label = document.createElement('span'); label.textContent = 'Ask Aggie';
    aggie.replaceChildren(face, label);
    actions.append(aggie);
    inner.append(leftGroup, actions); header.append(inner);
    document.body.prepend(header);

    // The chapter footer is exactly the Home footer's three-part structure.
    // It is presentation only; it does not claim authorization or change records.
    const footer = document.createElement('footer');
    footer.id = 'agiparel-workspace-footer';
    footer.className = 'ag-chapter-footer no-print';
    const footerBrand = document.createElement('strong');
    footerBrand.textContent = 'agiparel';
    const powered = document.createElement('span');
    powered.textContent = 'Empowered by CyberinQ.';
    const planTag = document.createElement('span');
    planTag.id = 'ag-footer-plan-tag';
    planTag.className = 'ag-footer-plan';
    planTag.hidden = true;
    const privacy = document.createElement('span');
    privacy.textContent = 'Customer Records are Private, Secured and Encrypted.';
    footer.append(footerBrand, powered, planTag, privacy);
    document.body.append(footer);
    if (!hasExistingAggie) {
      const panel = document.createElement('section');
      panel.id = 'aggie-chat'; panel.className = 'aggie-chat ag-shared-chat no-print';
      panel.hidden = true; panel.setAttribute('role', 'dialog');
      panel.setAttribute('aria-label', 'Chat with Aggie'); panel.setAttribute('aria-modal', 'false');
      // Static, reviewed markup only; conversation responses always use textContent in portal.js.
      panel.innerHTML = '<div class="aggie-top"><div class="aggie-identity"><span class="aggie-chat-face" aria-hidden="true">✦</span><strong>Aggie</strong><span class="aggie-bot-note">Factory AI assistant</span></div><button type="button" id="aggie-close" class="aggie-close" aria-label="Close Aggie chat">×</button></div><div id="aggie-messages" class="aggie-messages" role="log" aria-live="polite"><p class="aggie-msg aggie-msg-bot">Hi! What would you like to know?</p></div><div class="aggie-compose"><label for="aggie-input">Ask Aggie</label><div class="aggie-compose-row"><textarea id="aggie-input" rows="2" maxlength="1000" placeholder="Type your question…"></textarea><button id="aggie-send" type="button">Send</button></div><p id="aggie-status" role="status">Operational decisions still require approval.</p></div>';
      document.body.append(panel);
      const script = document.createElement('script'); script.src = '/static/portal.js';
      document.head.append(script);
    }
    if (currentChapterIndex >= 0) {
      const draft = document.createElement('script'); draft.src = '/static/workspace_draft.js';
      document.head.append(draft);
    }
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', mount, {once: true});
  else mount();

  if (typeof document !== 'undefined' && document.head && typeof document.querySelector === 'function' && !document.querySelector('script[src="/static/entitlement_nav.js"]')) {
    const es = document.createElement('script');
    es.src = '/static/entitlement_nav.js';
    es.defer = true;
    document.head.appendChild(es);
  }
})();
