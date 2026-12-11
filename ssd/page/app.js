(() => {
  'use strict';

  let approverToken = '';
  let stateInfo = null;
  let pollTimer = null;
  let payloadReqSeq = 0;

  const $ = (id) => document.getElementById(id);

  async function apiJSON(path, opts = {}) {
    const headers = Object.assign({ 'Content-Type': 'application/json' }, opts.headers || {});
    if (opts.approver && approverToken) {
      headers['Authorization'] = 'Bearer ' + approverToken;
    }
    if (opts.appHeader) {
      headers['X-Ssd-App'] = '1';
    }
    const resp = await fetch(path, {
      method: opts.method || 'GET',
      headers,
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
      cache: 'no-store',
    });
    const text = await resp.text();
    let data = null;
    try { data = text ? JSON.parse(text) : null; } catch (_) {}
    if (!resp.ok) {
      const msg = (data && (data.detail || data.message)) || ('Erro HTTP ' + resp.status);
      const err = new Error(msg);
      err.status = resp.status;
      throw err;
    }
    return data;
  }

  function updateEnvUI(st) {
    stateInfo = st;
    const pill = $('env-pill');
    const prodBanner = $('prod-banner');
    pill.classList.remove('prod');
    prodBanner.classList.add('hidden');
    if (st.env === 'prod') {
      pill.textContent = 'Produção · Segurança Social Direta';
      pill.classList.add('prod');
      const targetName = st.customTarget ? st.target : 'app.seg-social.pt';
      $('prod-banner-title').textContent = 'Ambiente de Produção (' + targetName + '):';
      prodBanner.classList.remove('hidden');
    } else if (st.localTest) {
      pill.textContent = 'Simulador local';
    } else if (st.customTarget) {
      pill.textContent = 'Destino personalizado';
    } else {
      pill.textContent = 'Qualidade PSi (extwww)';
    }

    const heading = $('connect-heading');
    const note = $('connect-note');
    if (st.connected && !approverToken) {
      heading.textContent = 'Retomar aprovação na sessão ativa';
      note.textContent = st.env === 'prod'
        ? 'O ssd já está ligado em Produção. Reintroduza o NISS e a palavra-passe para desbloquear as aprovações neste separador.'
        : 'O ssd já tem uma sessão ativa. Reintroduza o NISS e a palavra-passe para desbloquear as aprovações neste separador.';
    } else {
      heading.textContent = st.env === 'prod'
        ? 'Ligar à Segurança Social Direta (Produção)'
        : 'Ligar à Segurança Social Direta';
      note.textContent = 'As credenciais ficam apenas na memória deste computador. Nenhuma submissão é enviada sem confirmação expressa nesta página.';
    }

    $('foot-info').textContent = 'ssd ' + (st.ssd || '') + ' · Só neste computador · OpenAPI em /openapi.json · MCP em /mcp';
  }

  function renderSubmissions(subs) {
    const pendingEl = $('pending-list');
    const historyEl = $('history-list');
    pendingEl.replaceChildren();
    historyEl.replaceChildren();

    const pending = (subs || []).filter((s) => s.status === 'pending' || s.status === 'sending');
    const done = (subs || []).filter((s) => s.status === 'sent' || s.status === 'failed' || s.status === 'unknown');

    if (pending.length === 0) {
      const p = document.createElement('p');
      p.className = 'muted';
      p.textContent = 'Sem submissões pendentes.';
      pendingEl.appendChild(p);
    } else {
      for (const s of pending) {
        pendingEl.appendChild(buildSubmissionRow(s, true));
      }
    }

    const clearBtn = $('clear-completed-btn');
    if (done.length === 0) {
      clearBtn.classList.add('hidden');
      const p = document.createElement('p');
      p.className = 'muted';
      p.textContent = 'Ainda não existem submissões concluídas nesta sessão.';
      historyEl.appendChild(p);
    } else {
      clearBtn.classList.remove('hidden');
      for (const s of done) {
        historyEl.appendChild(buildSubmissionRow(s, false));
      }
    }
  }

  function showSessionError(msg) {
    const el = $('session-error');
    if (!msg) {
      el.classList.add('hidden');
      el.textContent = '';
      return;
    }
    el.textContent = msg;
    el.classList.remove('hidden');
  }

  function buildSubmissionRow(s, isPending) {
    const box = document.createElement('div');
    box.className = 'item';

    const head = document.createElement('div');
    head.className = 'row-between';

    const title = document.createElement('strong');
    title.textContent = s.summary || s.operation;
    head.appendChild(title);

    const tag = document.createElement('span');
    tag.className = 'tag ' + s.status;
    tag.textContent = s.status;
    head.appendChild(tag);
    box.appendChild(head);

    const meta = document.createElement('div');
    meta.className = 'item-meta';
    meta.textContent = s.operation + ' · ambiente: ' + s.environment + ' · SHA-256: ' + s.sha256;
    box.appendChild(meta);

    if (s.error) {
      const errEl = document.createElement('p');
      errEl.className = 'error';
      errEl.textContent = s.error;
      box.appendChild(errEl);
    }
    if (s.result) {
      const resEl = document.createElement('pre');
      resEl.className = 'code';
      resEl.textContent = JSON.stringify(s.result, null, 2);
      box.appendChild(resEl);
    }

    if (isPending) {
      const acts = document.createElement('div');
      acts.className = 'actions';

      if (s.payloadUrl) {
        const viewBtn = document.createElement('button');
        viewBtn.type = 'button';
        viewBtn.className = 'btn small';
        viewBtn.textContent = 'Ver JSON';
        viewBtn.addEventListener('click', () => openPayload(s));
        acts.appendChild(viewBtn);
      }

      const okBtn = document.createElement('button');
      okBtn.type = 'button';
      okBtn.className = 'btn primary small';
      okBtn.disabled = s.status === 'sending';
      okBtn.textContent = s.environment === 'prod'
        ? 'Confirmar envio (Produção)'
        : 'Confirmar e enviar';
      okBtn.addEventListener('click', async () => {
        const shaShort = (s.sha256 || '').slice(0, 16);
        const promptText = s.environment === 'prod'
          ? 'ATENÇÃO — PRODUÇÃO (Segurança Social Direta):\n\n' + (s.summary || s.operation) + '\nOperação: ' + s.operation + '\nSHA-256: ' + shaShort + '…\n\nConfirmar envio real?'
          : 'Confirmar envio (' + s.environment + '):\n\n' + (s.summary || s.operation) + '\nOperação: ' + s.operation + '\nSHA-256: ' + shaShort + '…';
        if (!window.confirm(promptText)) {
          return;
        }
        okBtn.disabled = true;
        showSessionError('');
        try {
          await apiJSON(s.confirmUrl + '?sha256=' + encodeURIComponent(s.sha256), { method: 'POST', approver: true });
          await refreshSession();
        } catch (err) {
          showSessionError(err.message);
          await refreshSession();
        }
      });
      acts.appendChild(okBtn);

      const delBtn = document.createElement('button');
      delBtn.type = 'button';
      delBtn.className = 'btn ghost small';
      delBtn.disabled = s.status === 'sending';
      delBtn.textContent = 'Cancelar';
      delBtn.addEventListener('click', async () => {
        delBtn.disabled = true;
        showSessionError('');
        try {
          await apiJSON('/v1/submissions/' + encodeURIComponent(s.id), { method: 'DELETE', approver: true });
          await refreshSession();
        } catch (err) {
          showSessionError(err.message);
          await refreshSession();
        }
      });
      acts.appendChild(delBtn);
      box.appendChild(acts);
    }

    return box;
  }

  async function openPayload(s) {
    const reqSeq = ++payloadReqSeq;
    try {
      const resp = await fetch(s.payloadUrl, {
        headers: { 'Authorization': 'Bearer ' + approverToken },
        cache: 'no-store',
      });
      const text = await resp.text();
      if (reqSeq !== payloadReqSeq) {
        return;
      }
      if (!resp.ok) {
        showSessionError(text || ('Erro HTTP ' + resp.status));
        return;
      }
      $('payload-title').textContent = s.operation + ' · ' + s.id;
      $('payload-sha').textContent = 'SHA-256: ' + s.sha256;
      $('payload-body').textContent = text;
      $('payload-dialog').showModal();
    } catch (err) {
      if (reqSeq === payloadReqSeq) {
        showSessionError(err.message || 'Erro ao carregar o JSON');
      }
    }
  }

  async function refreshSession() {
    if (!approverToken) {
      const st = await apiJSON('/app/state');
      updateEnvUI(st);
      $('connect-card').classList.remove('hidden');
      $('session-card').classList.add('hidden');
      return;
    }
    try {
      const data = await apiJSON('/v1/app', { approver: true });
      $('connect-card').classList.add('hidden');
      $('session-card').classList.remove('hidden');
      $('session-user').textContent = 'Ligado como NISS ' + data.niss;
      $('session-meta').textContent = 'Ambiente: ' + data.env + ' · Destino: ' + data.target;
      renderSubmissions(data.submissions);
    } catch (err) {
      if (err.status === 401 || err.status === 409) {
        approverToken = '';
        const st = await apiJSON('/app/state');
        updateEnvUI(st);
        $('connect-card').classList.remove('hidden');
        $('session-card').classList.add('hidden');
      }
    }
  }

  $('connect-form').addEventListener('submit', async (ev) => {
    ev.preventDefault();
    const errEl = $('connect-error');
    errEl.classList.add('hidden');
    const btn = $('connect-btn');
    btn.disabled = true;
    try {
      const res = await apiJSON('/app/connect', {
        method: 'POST',
        appHeader: true,
        body: {
          niss: $('niss').value.trim(),
          password: $('password').value,
        },
      });
      approverToken = res.token || '';
      $('password').value = '';
      await refreshSession();
    } catch (err) {
      errEl.textContent = err.message;
      errEl.classList.remove('hidden');
    } finally {
      btn.disabled = false;
    }
  });

  $('disconnect-btn').addEventListener('click', async () => {
    showSessionError('');
    try {
      await apiJSON('/v1/app/disconnect', { method: 'POST', approver: true });
      approverToken = '';
      await refreshSession();
    } catch (err) {
      showSessionError(err.message);
    }
  });

  $('quit-btn').addEventListener('click', async () => {
    showSessionError('');
    try {
      await apiJSON('/v1/app/quit', { method: 'POST', approver: true });
      clearInterval(pollTimer);
      document.body.textContent = 'ssd terminado.';
    } catch (err) {
      showSessionError(err.message);
    }
  });

  $('quit-offline-btn').addEventListener('click', async () => {
    try {
      await apiJSON('/app/quit-offline', { method: 'POST', appHeader: true, body: {} });
      clearInterval(pollTimer);
      document.body.textContent = 'ssd terminado.';
    } catch (err) {
      const errEl = $('connect-error');
      errEl.textContent = err.message;
      errEl.classList.remove('hidden');
    }
  });

  $('clear-completed-btn').addEventListener('click', async () => {
    showSessionError('');
    try {
      await apiJSON('/v1/submissions?completed=true', { method: 'DELETE', approver: true });
      await refreshSession();
    } catch (err) {
      showSessionError(err.message);
    }
  });

  $('payload-close').addEventListener('click', () => $('payload-dialog').close());

  $('niss-check-form').addEventListener('submit', async (ev) => {
    ev.preventDefault();
    const resEl = $('niss-check-result');
    resEl.classList.remove('hidden', 'ok', 'error');
    try {
      const data = await apiJSON('/app/ss/check-niss', {
        method: 'POST',
        appHeader: true,
        body: { niss: $('niss-check-input').value.trim() },
      });
      if (data.valid) {
        resEl.classList.add('ok');
        resEl.textContent = 'NISS válido · ' + data.kind;
      } else {
        resEl.classList.add('error');
        resEl.textContent = 'NISS inválido: ' + (data.message || 'verifique os 11 dígitos');
      }
    } catch (err) {
      resEl.classList.add('error');
      resEl.textContent = err.message;
    }
  });

  async function init() {
    const st = await apiJSON('/app/state');
    updateEnvUI(st);
    pollTimer = setInterval(() => { refreshSession().catch(() => {}); }, 2500);
  }
  init().catch(() => {});
})();
