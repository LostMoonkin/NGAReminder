'use strict';

// 仅增强导航、外观、筛选、抽屉和表单交互；业务操作始终提交现有服务端表单。
document.documentElement.classList.add('js');
const one = (selector, root = document) => root.querySelector(selector);
let dirty = false;

document.addEventListener('input', event => {
  if (event.target.closest('form[method="post"]')) dirty = true;
});
document.addEventListener('change', event => {
  if (event.target.closest('form[method="post"]')) dirty = true;
});

/* ---------- 三态外观系统（跟随系统 / 浅色 / 深色） ---------- */
const THEME_KEY = 'nga-admin-color-scheme';
const getSystemScheme = () => (window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
const getStoredScheme = () => {
  try {
    const val = localStorage.getItem(THEME_KEY);
    return val === 'light' || val === 'dark' ? val : null;
  } catch {
    return null;
  }
};
const syncThemeRadios = override => {
  const stored = override !== undefined ? override : getStoredScheme();
  const sysLabel = getSystemScheme() === 'dark' ? '深色' : '浅色';
  document.querySelectorAll('[data-theme-radio]').forEach(radio => {
    radio.checked = (radio.value === 'system' && !stored) || radio.value === stored;
  });
  document.querySelectorAll('[data-system-scheme-label]').forEach(el => {
    el.textContent = '跟随系统（当前' + sysLabel + '）';
  });
};
const applyScheme = value => {
  const normalized = value === 'light' || value === 'dark' ? value : null;
  const meta = one('meta[name="color-scheme"]');
  if (meta) meta.content = normalized || 'light dark';
  try {
    if (normalized) localStorage.setItem(THEME_KEY, normalized);
    else localStorage.removeItem(THEME_KEY);
  } catch {
    // 禁用存储时保持当页生效
  }
  syncThemeRadios(normalized);
};
document.addEventListener('change', event => {
  const radio = event.target.closest('[data-theme-radio]');
  if (!radio || !radio.checked) return;
  applyScheme(radio.value === 'system' ? null : radio.value);
});
window.addEventListener('storage', event => {
  if (event.key !== THEME_KEY) return;
  const meta = one('meta[name="color-scheme"]');
  if (meta) meta.content = getStoredScheme() || 'light dark';
  syncThemeRadios();
});
window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => syncThemeRadios());
syncThemeRadios();

/* ---------- 原生 <dialog> 轻点关闭与退场动画回退 ---------- */
let supportsDisplayTransition;
const canTransitionDisplay = () => {
  if (supportsDisplayTransition !== undefined) return supportsDisplayTransition;
  if (!window.CSS?.supports?.('transition-behavior', 'allow-discrete') || !document.body) return false;
  const probe = document.createElement('div');
  probe.style.cssText = 'transition: display 1s allow-discrete !important; display: block;';
  document.body.appendChild(probe);
  getComputedStyle(probe).display;
  probe.style.display = 'none';
  supportsDisplayTransition = getComputedStyle(probe).display === 'block';
  probe.remove();
  return supportsDisplayTransition;
};
const supportsTopLayerExit = () => Boolean(window.CSS?.supports?.('overlay', 'auto') && canTransitionDisplay());
const closeDialog = async dialog => {
  if (!dialog?.open) return;
  if (!supportsTopLayerExit()) {
    dialog.setAttribute('data-closing', '');
    const animations = dialog.getAnimations({ subtree: true });
    if (animations.length > 0) {
      await Promise.race([
        Promise.allSettled(animations.map(a => a.finished)),
        new Promise(r => setTimeout(r, 400)),
      ]);
    }
    if (!dialog.hasAttribute('data-closing')) return;
    dialog.removeAttribute('data-closing');
  }
  dialog.close();
};
const enhanceDialog = dialog => {
  if (!dialog || dialog.dataset.enhanced === 'true') return;
  dialog.dataset.enhanced = 'true';
  if (dialog.getAttribute('closedby') === 'any' && !('closedBy' in HTMLDialogElement.prototype)) {
    dialog.addEventListener('click', event => {
      if (event.target !== dialog) return;
      const rect = dialog.getBoundingClientRect();
      const inside = rect.top <= event.clientY && event.clientY <= rect.top + rect.height &&
        rect.left <= event.clientX && event.clientX <= rect.left + rect.width;
      if (!inside) closeDialog(dialog);
    });
  }
  dialog.addEventListener('cancel', event => {
    if (!supportsTopLayerExit() && event.cancelable) {
      event.preventDefault();
      closeDialog(dialog);
    }
  });
};

/* ---------- 看板与内容库筛选 ---------- */
document.querySelectorAll('[data-filter-group]').forEach(group => {
  let kind = 'all';
  const search = one('[data-search]', group);
  const apply = () => {
    const term = (search?.value || '').trim().toLocaleLowerCase();
    let count = 0;
    group.querySelectorAll('[data-filter-item]').forEach(item => {
      const matches = (kind === 'all' || item.dataset.kind === kind) &&
        (item.dataset.searchText || item.textContent).toLocaleLowerCase().includes(term);
      item.hidden = !matches;
      if (matches) count++;
    });
    group.querySelectorAll('.board-column').forEach(column => {
      const visible = column.querySelectorAll('[data-filter-item]:not([hidden])').length;
      one('[data-column-count]', column).textContent = visible;
      one('[data-column-empty]', column).hidden = visible > 0;
    });
    const result = one('[data-filter-result]', group);
    if (result) result.textContent = term || kind !== 'all' ? '找到 ' + count + ' 项' : '';
  };
  group.querySelectorAll('[data-filter]').forEach(button => {
    button.addEventListener('click', () => {
      kind = button.dataset.filter;
      group.querySelectorAll('[data-filter]').forEach(b => b.setAttribute('aria-pressed', String(b === button)));
      apply();
    });
  });
  search?.addEventListener('input', apply);
  apply();
});

/* ---------- 右侧监控快速检查抽屉 ---------- */
const inspector = one('#watch-inspector');
if (inspector) {
  enhanceDialog(inspector);
  document.addEventListener('click', event => {
    const trigger = event.target.closest('[data-open-inspector]');
    if (!trigger) return;
    const tile = trigger.closest('.watch-tile');
    if (!tile) return;
    const d = tile.dataset;
    one('[data-ins-target]', inspector).textContent = d.watchTarget + ' · 监控 #' + d.watchId;
    one('[data-ins-title]', inspector).textContent = d.watchTitle;
    const statusEl = one('[data-ins-status]', inspector);
    statusEl.textContent = d.watchStatus;
    statusEl.className = 'badge' + (d.watchTone === 'gray' ? ' gray' : d.watchTone === 'amber' ? ' amber' : '');
    const labelEl = one('[data-ins-label]', inspector);
    labelEl.textContent = d.watchLabel || '';
    labelEl.hidden = !d.watchLabel;
    one('[data-ins-watermark]', inspector).textContent = d.watchWatermark;
    one('[data-ins-interval]', inspector).textContent = d.watchInterval;
    one('[data-ins-next]', inspector).textContent = d.watchNext;
    one('[data-ins-last]', inspector).textContent = d.watchLast;
    one('[data-ins-posts]', inspector).setAttribute('href', d.watchPostsUrl);
    one('[data-ins-detail]', inspector).setAttribute('href', d.watchDetailUrl);
    one('[data-ins-run-form]', inspector).setAttribute('action', '/admin/watches/' + d.watchId + '/run');
    one('[data-ins-run-btn]', inspector).disabled = d.watchCanRun !== 'true';
    const paused = d.watchPaused === 'true';
    one('[data-ins-toggle-form]', inspector).setAttribute('action', '/admin/watches/' + d.watchId + (paused ? '/resume' : '/pause'));
    one('[data-ins-toggle-btn]', inspector).textContent = paused ? '恢复监控' : '暂停监控';
    one('[data-ins-delete-form]', inspector).setAttribute('action', '/admin/watches/' + d.watchId + '/delete');
    inspector.showModal();
  });
  inspector.querySelectorAll('[data-close-inspector]').forEach(btn => btn.addEventListener('click', () => closeDialog(inspector)));
}

/* ---------- 缺失资源全选 / 反选 ---------- */
document.querySelectorAll('[data-resource-selection]').forEach(group => {
  const boxes = [...group.querySelectorAll('input[name="urls"]')];
  const actions = [...group.querySelectorAll('[data-require-selection]')];
  const sync = () => {
    const selected = boxes.some(box => box.checked);
    actions.forEach(button => {
      button.disabled = button.dataset.unavailable === 'true' || !selected;
    });
  };
  one('[data-select-all]', group)?.addEventListener('click', () => {
    boxes.forEach(box => { box.checked = true; });
    dirty = true;
    sync();
  });
  one('[data-invert-selection]', group)?.addEventListener('click', () => {
    boxes.forEach(box => { box.checked = !box.checked; });
    dirty = true;
    sync();
  });
  boxes.forEach(box => box.addEventListener('change', sync));
  sync();
});

/* ---------- 监控详情标签页 ---------- */
document.querySelectorAll('[data-tabs]').forEach(container => {
  const nav = one('[data-tab-nav]', container);
  const links = [...nav.querySelectorAll('a')];
  const panels = [...container.querySelectorAll('[data-tab-panel]')];
  nav.setAttribute('role', 'tablist');
  const select = hash => {
    const active = links.find(link => link.hash === hash) || links[0];
    links.forEach(link => {
      link.setAttribute('role', 'tab');
      link.setAttribute('aria-selected', String(link === active));
      link.tabIndex = link === active ? 0 : -1;
    });
    panels.forEach(panel => {
      panel.setAttribute('role', 'tabpanel');
      panel.hidden = '#' + panel.id !== active.hash;
    });
  };
  links.forEach((link, i) => {
    link.addEventListener('click', event => {
      event.preventDefault();
      history.replaceState(null, '', link.hash);
      select(link.hash);
    });
    link.addEventListener('keydown', event => {
      if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
      event.preventDefault();
      const next = event.key === 'Home' ? 0 : event.key === 'End' ? links.length - 1 :
        (i + (event.key === 'ArrowRight' ? 1 : links.length - 1)) % links.length;
      links[next].click();
      links[next].focus();
    });
  });
  select(location.hash);
  window.addEventListener('hashchange', () => select(location.hash));
});

/* ---------- 危险操作二次确认弹窗 ---------- */
const confirmation = one('#confirmation');
enhanceDialog(confirmation);
let pendingForm, pendingSubmitter;
document.addEventListener('submit', event => {
  const form = event.target;
  if (!form.matches('form[method="post"]')) return;
  if (form.dataset.confirm && form.dataset.confirmed !== 'true') {
    event.preventDefault();
    pendingForm = form;
    pendingSubmitter = event.submitter;
    one('[data-confirm-message]', confirmation).textContent = form.dataset.confirm;
    confirmation.showModal();
    return;
  }
  delete form.dataset.confirmed;
  if (form.dataset.submitting === 'true') {
    event.preventDefault();
    return;
  }
  form.dataset.submitting = 'true';
  form.setAttribute('aria-busy', 'true');
  setTimeout(() => form.querySelectorAll('button[type="submit"], button:not([type])').forEach(b => { b.disabled = true; }), 0);
});
one('[data-confirm-submit]', confirmation)?.addEventListener('click', () => {
  const form = pendingForm, submitter = pendingSubmitter;
  closeDialog(confirmation);
  if (!form?.isConnected) return;
  form.dataset.confirmed = 'true';
  if (submitter) form.requestSubmit(submitter);
  else form.requestSubmit();
});
document.querySelectorAll('[data-close-confirm]').forEach(b => b.addEventListener('click', () => closeDialog(confirmation)));

/* ---------- 导出内容悬浮窗 ---------- */
const exportDialog = one('[data-export-dialog]');
if (exportDialog) {
  enhanceDialog(exportDialog);
  const form = one('[data-export-form]', exportDialog);
  const period = one('[data-export-period]', form);
  const times = [...period.querySelectorAll('input')];
  const syncExportRange = () => {
    const ranged = one('[data-export-range]:checked', form)?.value === 'period';
    period.disabled = !ranged;
    times.forEach(input => {
      input.disabled = !ranged;
      input.required = ranged;
      input.setCustomValidity('');
    });
    if (ranged && exportDialog.open) times[0].focus();
  };
  document.querySelectorAll('[data-open-export]').forEach(button => button.addEventListener('click', () => {
    exportDialog.showModal();
    syncExportRange();
  }));
  form.querySelectorAll('[data-export-range]').forEach(input => input.addEventListener('change', syncExportRange));
  form.addEventListener('submit', event => {
    if (!period.disabled && times[0].value > times[1].value) {
      event.preventDefault();
      times[1].setCustomValidity('结束时间不能早于开始时间');
      times[1].reportValidity();
      return;
    }
    setTimeout(() => closeDialog(exportDialog), 0);
  });
  times.forEach(input => input.addEventListener('input', () => times.forEach(item => item.setCustomValidity(''))));
  exportDialog.querySelectorAll('[data-close-export]').forEach(button => button.addEventListener('click', () => closeDialog(exportDialog)));
  syncExportRange();
}

window.addEventListener('pageshow', event => {
  if (event.persisted) location.reload();
});

document.addEventListener('click', event => {
  const edit = event.target.closest('[data-feishu-edit], [data-feishu-cancel]');
  if (edit) {
    const form = edit.closest('[data-feishu-app]');
    const editing = edit.hasAttribute('data-feishu-edit');
    if (!editing) form.reset();
    one('fieldset', form).disabled = !editing;
    one('[data-feishu-edit]', form).hidden = editing;
    one('[data-feishu-save]', form).hidden = !editing;
    one('[data-feishu-save]', form).disabled = !editing;
    one('[data-feishu-cancel]', form).hidden = !editing;
    one('[data-feishu-hint]', form).textContent = editing ? '正在修改应用配置，保存后生效。' : '应用已保存，点击“修改”后才能编辑。';
    (editing ? form.elements.app_id : one('[data-feishu-edit]', form)).focus();
    return;
  }
  const add = event.target.closest('[data-add-rule]');
  if (add) {
    const group = add.closest('[data-rule-group]');
    const row = one('template', group).content.cloneNode(true);
    one('[data-rule-list]', group).append(row);
    dirty = true;
    return;
  }
  const remove = event.target.closest('[data-remove-rule]');
  if (remove) {
    remove.closest('[data-rule-row]').remove();
    dirty = true;
    return;
  }
  const quickUid = event.target.closest('[data-quick-uid]');
  if (quickUid) {
    const searchForm = one('[data-post-search]');
    if (!searchForm) return;
    const by = one('[data-post-search-by]', searchForm);
    const input = one('[data-post-search-input]', searchForm);
    if (by) by.value = 'uid';
    if (input) input.value = quickUid.dataset.quickUid || '';
    searchForm.requestSubmit();
  }
});

/* ---------- 运行中自动刷新（含编辑与弹窗保护） ---------- */
if (one('[data-auto-refresh]')) {
  setInterval(() => {
    const editing = document.activeElement?.matches('input,textarea,select,[contenteditable]') ||
      location.hash === '#configuration';
    const themeOpen = Boolean(one('#theme-popover')?.matches?.(':popover-open'));
    const overlayOpen = Boolean(confirmation?.open || inspector?.open || exportDialog?.open || themeOpen);
    if (!dirty && !editing && !document.hidden && !overlayOpen) location.reload();
  }, 5000);
}

document.querySelectorAll('[data-post-search]').forEach(form => {
  const select = one('[data-post-search-by]', form);
  const input = one('[data-post-search-input]', form);
  if (!select || !input) return;
  const sync = () => {
    input.placeholder = select.value === 'author' ? '输入精确作者昵称' : '输入作者 UID';
  };
  select.addEventListener('change', sync);
  sync();
});

if (location.pathname === '/admin') {
  if (location.hash === '#account') location.replace('/admin/settings');
  if (location.hash === '#saved-threads') location.replace('/admin/library');
}
