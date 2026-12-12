import React, { useEffect, useState, useCallback, useRef } from 'react';
import { apiRequest, formatIDR, getToken, setToken, getApiBase } from './api';

function BrandMark() {
  return (
    <svg width="18" height="18" viewBox="0 0 18 18" fill="none" aria-hidden="true">
      <rect x="1.5" y="1.5" width="15" height="15" rx="3" stroke="currentColor" strokeWidth="1.6" />
      <rect x="5" y="5" width="8" height="8" rx="1.2" fill="currentColor" />
    </svg>
  );
}

function IconBox() {
  return (
    <svg width="15" height="15" viewBox="0 0 16 16" fill="none" aria-hidden="true">
      <path d="M2.5 4.75L8 1.75L13.5 4.75V11.25L8 14.25L2.5 11.25V4.75Z" stroke="currentColor" strokeWidth="1.35" strokeLinejoin="round" />
      <path d="M2.5 4.75L8 7.75L13.5 4.75M8 7.75V14.25" stroke="currentColor" strokeWidth="1.35" strokeLinejoin="round" />
    </svg>
  );
}

function IconTerminal() {
  return (
    <svg width="15" height="15" viewBox="0 0 16 16" fill="none" aria-hidden="true">
      <rect x="1.75" y="2.75" width="12.5" height="10.5" rx="1.75" stroke="currentColor" strokeWidth="1.35" />
      <path d="M4.75 6.25L6.75 8L4.75 9.75M8.25 9.75H11" stroke="currentColor" strokeWidth="1.35" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

function IconWallet() {
  return (
    <svg width="15" height="15" viewBox="0 0 16 16" fill="none" aria-hidden="true">
      <rect x="1.75" y="3.25" width="12.5" height="9.5" rx="1.75" stroke="currentColor" strokeWidth="1.35" />
      <path d="M1.75 6.5H14.25" stroke="currentColor" strokeWidth="1.35" />
      <circle cx="11.25" cy="9.75" r="0.85" fill="currentColor" />
    </svg>
  );
}

function formatTime(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  return d.toLocaleString('id-ID', {
    month: 'short',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  });
}

const SECTION_LABELS = {
  containers: 'Containers',
  ai: 'AI Gateway',
  wallet: 'Billing',
};

export default function App() {
  const [user, setUser] = useState(null);
  const [health, setHealth] = useState(null);
  const [loadingSession, setLoadingSession] = useState(true);
  const [tab, setTab] = useState('containers');
  const [banner, setBanner] = useState(null);
  const [refreshing, setRefreshing] = useState(false);

  // Auth form
  const [authMode, setAuthMode] = useState('login');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [authBusy, setAuthBusy] = useState(false);

  // Wallet state
  const [transactions, setTransactions] = useState([]);
  const [sandboxMock, setSandboxMock] = useState(false);
  const [topupAmount, setTopupAmount] = useState(25000);
  const [pendingTopup, setPendingTopup] = useState(null);
  const [walletBusy, setWalletBusy] = useState(false);

  // Containers state
  const [presetsInfo, setPresetsInfo] = useState({ deploy_fee_idr: 5000, max_per_user: 3, presets: [] });
  const [containers, setContainers] = useState([]);
  const [containerName, setContainerName] = useState('web-01');
  const [selectedImage, setSelectedImage] = useState('traefik/whoami');
  const [containerBusy, setContainerBusy] = useState(false);

  // AI state
  const [aiMeta, setAiMeta] = useState({
    default_model: 'gemini-3.5-flash-lite',
    cost_per_request_idr: 50,
    rate_limit_per_min: 10,
    ai_configured: false,
  });
  const [aiLogs, setAiLogs] = useState([]);
  const [chatMessages, setChatMessages] = useState([]);
  const [prompt, setPrompt] = useState('');
  const [aiBusy, setAiBusy] = useState(false);
  const [rateRemaining, setRateRemaining] = useState(null);
  const transcriptRef = useRef(null);

  const notify = (type, text) => setBanner({ type, text });

  const loadHealth = useCallback(async () => {
    try {
      const h = await apiRequest('/api/health', { auth: false });
      setHealth(h);
    } catch {
      setHealth(null);
    }
  }, []);

  const refreshAll = useCallback(async () => {
    setRefreshing(true);
    try {
      const [meRes, walletRes, presetRes, contRes, aiRes] = await Promise.all([
        apiRequest('/api/me'),
        apiRequest('/api/wallet/transactions'),
        apiRequest('/api/containers/presets', { auth: false }),
        apiRequest('/api/containers'),
        apiRequest('/api/ai/logs'),
      ]);
      setUser(meRes.user);
      setTransactions(walletRes.transactions || []);
      setSandboxMock(Boolean(walletRes.sandbox_mock_enabled));
      setPresetsInfo(presetRes);
      setContainers(contRes.containers || []);
      setAiMeta(aiRes);
      setAiLogs(aiRes.logs || []);
    } catch (err) {
      if (err.status === 401) {
        setToken('');
        setUser(null);
      }
    } finally {
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    (async () => {
      await loadHealth();
      if (getToken()) {
        await refreshAll();
      }
      setLoadingSession(false);
    })();
  }, [loadHealth, refreshAll]);

  useEffect(() => {
    if (transcriptRef.current) {
      transcriptRef.current.scrollTop = transcriptRef.current.scrollHeight;
    }
  }, [chatMessages, aiBusy]);

  async function handleAuth(e) {
    e.preventDefault();
    setBanner(null);
    setAuthBusy(true);
    try {
      const endpoint = authMode === 'register' ? '/api/auth/register' : '/api/auth/login';
      const data = await apiRequest(endpoint, {
        method: 'POST',
        body: { email, password },
        auth: false,
      });
      setToken(data.token);
      setUser(data.user);
      setEmail('');
      setPassword('');
      await refreshAll();
      notify('ok', authMode === 'register' ? 'Account created. Add balance in Billing to deploy containers or query AI.' : 'Signed in.');
    } catch (err) {
      notify('err', err.message);
    } finally {
      setAuthBusy(false);
    }
  }

  function handleLogout() {
    setToken('');
    setUser(null);
    setChatMessages([]);
    setPendingTopup(null);
    setBanner(null);
  }

  async function handleTopup(e) {
    e.preventDefault();
    setBanner(null);
    setWalletBusy(true);
    try {
      const data = await apiRequest('/api/wallet/topup', {
        method: 'POST',
        body: { amount_idr: Number(topupAmount), payment_method: 'QRIS' },
      });
      setPendingTopup(data);
      await refreshAll();
      notify('info', `Order ${data.order_id} created. Complete payment to credit your balance.`);
    } catch (err) {
      notify('err', err.message);
    } finally {
      setWalletBusy(false);
    }
  }

  async function handleSimulatePay(orderId) {
    setBanner(null);
    setWalletBusy(true);
    try {
      const res = await apiRequest(`/api/wallet/simulate/${orderId}`, { method: 'POST' });
      setPendingTopup(null);
      await refreshAll();
      notify('ok', `Order ${orderId} settled. Balance is now ${formatIDR(res.balance_idr)}.`);
    } catch (err) {
      notify('err', err.message);
    } finally {
      setWalletBusy(false);
    }
  }

  async function handleDeploy(e) {
    e.preventDefault();
    setBanner(null);
    setContainerBusy(true);
    try {
      const res = await apiRequest('/api/containers', {
        method: 'POST',
        body: { name: containerName, image: selectedImage },
      });
      await refreshAll();
      notify('ok', `Container "${res.container.name}" deployed on port ${res.container.host_port}.`);
    } catch (err) {
      notify('err', err.message);
    } finally {
      setContainerBusy(false);
    }
  }

  async function handleContainerAction(id, action) {
    setBanner(null);
    setContainerBusy(true);
    try {
      if (action === 'delete') {
        await apiRequest(`/api/containers/${id}`, { method: 'DELETE' });
        notify('ok', 'Container removed.');
      } else {
        await apiRequest(`/api/containers/${id}/${action}`, { method: 'POST' });
        notify('ok', `Container ${action === 'start' ? 'started' : 'stopped'}.`);
      }
      await refreshAll();
    } catch (err) {
      notify('err', err.message);
    } finally {
      setContainerBusy(false);
    }
  }

  async function handleSendAI(e) {
    e.preventDefault();
    if (!prompt.trim() || aiBusy) return;
    setBanner(null);
    const userText = prompt.trim();
    setPrompt('');
    setChatMessages((prev) => [...prev, { role: 'user', text: userText }]);
    setAiBusy(true);
    try {
      const res = await apiRequest('/api/ai/chat', {
        method: 'POST',
        body: { prompt: userText },
      });
      setRateRemaining(res.rate_limit_remaining);
      setChatMessages((prev) => [
        ...prev,
        {
          role: 'assistant',
          text: res.reply,
          meta: `${res.model} · ${res.usage?.total_tokens ?? 0} tok · ${formatIDR(res.cost_idr)}`,
        },
      ]);
      await refreshAll();
    } catch (err) {
      setChatMessages((prev) => [
        ...prev,
        { role: 'assistant', text: `Request failed: ${err.message}`, error: true },
      ]);
      notify('err', err.message);
    } finally {
      setAiBusy(false);
    }
  }

  function handlePromptKeyDown(e) {
    if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
      handleSendAI(e);
    }
  }

  if (loadingSession) {
    return (
      <div className="auth-page">
        <div className="muted mono">Loading console...</div>
      </div>
    );
  }

  if (!user) {
    return (
      <div className="auth-page">
        <div className="auth-box">
          <div className="auth-brand">
            <BrandMark />
            <span>sumopod</span>
            <span className="brand-env">poc</span>
          </div>

          <h1 className="auth-title">
            {authMode === 'register' ? 'Create an account' : 'Sign in to console'}
          </h1>
          <p className="auth-sub">
            {authMode === 'register'
              ? 'Deploy containers and meter AI usage from a single balance.'
              : 'Enter your workspace credentials to continue.'}
          </p>

          {banner && (
            <div className={`notice notice-${banner.type}`} style={{ marginBottom: 16 }}>
              <span>{banner.text}</span>
              <button type="button" className="notice-close" onClick={() => setBanner(null)} aria-label="Dismiss">
                ×
              </button>
            </div>
          )}

          <div className="segmented">
            <button type="button" className={authMode === 'login' ? 'active' : ''} onClick={() => setAuthMode('login')}>
              Sign in
            </button>
            <button type="button" className={authMode === 'register' ? 'active' : ''} onClick={() => setAuthMode('register')}>
              Register
            </button>
          </div>

          <form onSubmit={handleAuth}>
            <div className="field">
              <label className="label" htmlFor="auth-email">Email</label>
              <input
                id="auth-email"
                className="input"
                type="email"
                required
                autoFocus
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="name@company.com"
              />
            </div>
            <div className="field">
              <label className="label" htmlFor="auth-password">Password</label>
              <input
                id="auth-password"
                className="input"
                type="password"
                required
                minLength={6}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="Minimum 6 characters"
              />
            </div>
            <button className="btn" style={{ width: '100%', marginTop: 4 }} disabled={authBusy}>
              {authBusy ? 'Working...' : authMode === 'register' ? 'Create account' : 'Continue'}
            </button>
          </form>
        </div>

        {health && (
          <div className="auth-footer mono">
            API online · Postgres {health.postgres ? 'up' : 'down'} · Redis {health.redis ? 'up' : 'down'} · Docker {health.docker ? 'up' : 'down'}
          </div>
        )}
      </div>
    );
  }

  const runningCount = containers.filter((c) => c.status === 'RUNNING').length;

  return (
    <div className="shell">
      <aside className="sidebar">
        <div className="sidebar-brand">
          <div className="brand-left">
            <BrandMark />
            <span>sumopod</span>
          </div>
          <span className="brand-env">poc</span>
        </div>

        <nav className="nav" aria-label="Primary">
          <button
            type="button"
            className={`nav-item ${tab === 'containers' ? 'active' : ''}`}
            onClick={() => setTab('containers')}
          >
            <span className="nav-item-label">
              <IconBox />
              <span>Containers</span>
            </span>
            <span className="nav-count">{containers.length}</span>
          </button>

          <button
            type="button"
            className={`nav-item ${tab === 'ai' ? 'active' : ''}`}
            onClick={() => setTab('ai')}
          >
            <span className="nav-item-label">
              <IconTerminal />
              <span>AI Gateway</span>
            </span>
          </button>

          <button
            type="button"
            className={`nav-item ${tab === 'wallet' ? 'active' : ''}`}
            onClick={() => setTab('wallet')}
          >
            <span className="nav-item-label">
              <IconWallet />
              <span>Billing</span>
            </span>
          </button>
        </nav>

        <div className="sidebar-spacer" />

        {health && (
          <div className="sys-panel">
            <div className="sys-heading">Runtime</div>
            <div className="sys-row">
              <span>Postgres</span>
              <span className="sys-val">
                <span className={`dot ${health.postgres ? 'dot-ok' : 'dot-err'}`} />
                {health.postgres ? 'connected' : 'offline'}
              </span>
            </div>
            <div className="sys-row">
              <span>Redis</span>
              <span className="sys-val">
                <span className={`dot ${health.redis ? 'dot-ok' : 'dot-err'}`} />
                {health.redis ? 'connected' : 'offline'}
              </span>
            </div>
            <div className="sys-row">
              <span>Docker</span>
              <span className="sys-val">
                <span className={`dot ${health.docker ? 'dot-ok' : 'dot-err'}`} />
                {health.docker ? 'ready' : 'offline'}
              </span>
            </div>
            <div className="sys-row">
              <span>Payments</span>
              <span className="sys-val" title={health.payment_mode}>
                <span className={`dot ${health.payment_mode === 'sumopod_sandbox' ? 'dot-ok' : 'dot-warn'}`} />
                {health.payment_mode === 'sumopod_sandbox' ? 'sandbox' : 'mock'}
              </span>
            </div>
          </div>
        )}

        <div className="sidebar-user">
          <div className="user-email" title={user.email}>{user.email}</div>
          <button type="button" className="btn btn-outline btn-sm" onClick={handleLogout} style={{ width: '100%' }}>
            Sign out
          </button>
        </div>
      </aside>

      <div className="main-col">
        <header className="topbar">
          <div className="crumb">
            <span className="muted">Workspace</span>
            <span className="crumb-sep">/</span>
            <span className="crumb-current">{SECTION_LABELS[tab]}</span>
          </div>

          <div className="topbar-right">
            <button type="button" className="balance-chip" onClick={() => setTab('wallet')} title="Manage balance">
              <span className="balance-chip-label">Balance</span>
              <span className="balance-chip-val">{formatIDR(user.balance_idr)}</span>
            </button>
            <button type="button" className="btn btn-outline btn-sm" onClick={refreshAll} disabled={refreshing}>
              {refreshing ? 'Syncing...' : 'Refresh'}
            </button>
          </div>
        </header>

        <div className="mobile-bar">
          <div className="mobile-tabs">
            <button type="button" className={tab === 'containers' ? 'active' : ''} onClick={() => setTab('containers')}>
              Containers ({containers.length})
            </button>
            <button type="button" className={tab === 'ai' ? 'active' : ''} onClick={() => setTab('ai')}>
              AI Gateway
            </button>
            <button type="button" className={tab === 'wallet' ? 'active' : ''} onClick={() => setTab('wallet')}>
              Billing
            </button>
          </div>
          <button type="button" className="btn btn-outline btn-sm" onClick={handleLogout}>
            Sign out
          </button>
        </div>

        <main className="content">
          {banner && (
            <div className={`notice notice-${banner.type}`}>
              <span>{banner.text}</span>
              <button type="button" className="notice-close" onClick={() => setBanner(null)} aria-label="Dismiss">
                ×
              </button>
            </div>
          )}

          {tab === 'containers' && (
            <>
              <div className="stat-strip">
                <div className="stat-cell">
                  <div className="stat-label">Running instances</div>
                  <div className="stat-value">
                    {runningCount} <span className="subtle" style={{ fontWeight: 400, fontSize: 14 }}>/ {presetsInfo.max_per_user}</span>
                  </div>
                  <div className="stat-meta">{containers.length} total allocated</div>
                </div>
                <div className="stat-cell">
                  <div className="stat-label">Container quota</div>
                  <div className="stat-value">128 MB · 0.5 vCPU</div>
                  <div className="stat-meta">64 PIDs · CapDrop ALL</div>
                </div>
                <div className="stat-cell">
                  <div className="stat-label">Deploy fee</div>
                  <div className="stat-value">{formatIDR(presetsInfo.deploy_fee_idr)}</div>
                  <div className="stat-meta">Auto-refunded on failure</div>
                </div>
              </div>

              <section className="panel">
                <div className="panel-head">
                  <div>
                    <h2 className="panel-title">New container</h2>
                    <p className="panel-desc">Choose an allowlisted image and assign an instance slug.</p>
                  </div>
                </div>
                <div className="panel-body">
                  <div className="preset-grid">
                    {(presetsInfo.presets || []).map((p) => (
                      <button
                        type="button"
                        key={p.image}
                        className={`preset-option ${selectedImage === p.image ? 'selected' : ''}`}
                        onClick={() => setSelectedImage(p.image)}
                      >
                        <div className="preset-top">
                          <span className="preset-name">{p.label}</span>
                          <span className="radio-dot" />
                        </div>
                        <span className="mono muted">{p.image}</span>
                        <span className="preset-desc">{p.description}</span>
                      </button>
                    ))}
                  </div>

                  <form onSubmit={handleDeploy} className="row">
                    <input
                      className="input mono"
                      style={{ maxWidth: 260 }}
                      value={containerName}
                      onChange={(e) => setContainerName(e.target.value)}
                      placeholder="service-name"
                      pattern="[a-z0-9][a-z0-9-]{1,30}"
                      title="2–31 lowercase letters, digits, or hyphens"
                      required
                    />
                    <button className="btn" disabled={containerBusy}>
                      {containerBusy ? 'Deploying...' : `Deploy container · ${formatIDR(presetsInfo.deploy_fee_idr)}`}
                    </button>
                  </form>
                </div>
              </section>

              <section className="panel">
                <div className="panel-head">
                  <div>
                    <h2 className="panel-title">Instances</h2>
                    <p className="panel-desc">Direct host binding plus reverse-proxied preview URL.</p>
                  </div>
                </div>
                {containers.length === 0 ? (
                  <div className="empty-state">
                    No containers deployed yet. Pick an image above to launch one.
                  </div>
                ) : (
                  <div className="table-wrap">
                    <table>
                      <thead>
                        <tr>
                          <th>Instance</th>
                          <th>Image</th>
                          <th>State</th>
                          <th>Endpoint</th>
                          <th style={{ textAlign: 'right' }}>Actions</th>
                        </tr>
                      </thead>
                      <tbody>
                        {containers.map((ct) => {
                          const previewHref = getApiBase() ? `${getApiBase()}/c/${ct.id}/` : `/c/${ct.id}/`;
                          const isRunning = ct.status === 'RUNNING';
                          return (
                            <tr key={ct.id}>
                              <td>
                                <div style={{ fontWeight: 500 }}>{ct.name}</div>
                                <div className="mono subtle">{ct.docker_id.slice(0, 12)}</div>
                              </td>
                              <td className="mono muted">{ct.image}</td>
                              <td>
                                <span className="status-inline">
                                  <span className={`dot ${isRunning ? 'dot-ok' : 'dot-warn'}`} />
                                  {isRunning ? 'Running' : 'Stopped'}
                                </span>
                              </td>
                              <td>
                                <div className="mono num muted">127.0.0.1:{ct.host_port}</div>
                                {isRunning && (
                                  <a href={previewHref} target="_blank" rel="noreferrer" className="mono">
                                    /c/{ct.id.slice(0, 8)}/ ↗
                                  </a>
                                )}
                              </td>
                              <td>
                                <div className="row" style={{ justifyContent: 'flex-end' }}>
                                  {isRunning ? (
                                    <button
                                      type="button"
                                      className="btn btn-outline btn-sm"
                                      disabled={containerBusy}
                                      onClick={() => handleContainerAction(ct.id, 'stop')}
                                    >
                                      Stop
                                    </button>
                                  ) : (
                                    <button
                                      type="button"
                                      className="btn btn-outline btn-sm"
                                      disabled={containerBusy}
                                      onClick={() => handleContainerAction(ct.id, 'start')}
                                    >
                                      Start
                                    </button>
                                  )}
                                  <button
                                    type="button"
                                    className="btn btn-ghost-danger btn-sm"
                                    disabled={containerBusy}
                                    onClick={() => handleContainerAction(ct.id, 'delete')}
                                  >
                                    Delete
                                  </button>
                                </div>
                              </td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                  </div>
                )}
              </section>
            </>
          )}

          {tab === 'ai' && (
            <>
              <div className="stat-strip">
                <div className="stat-cell">
                  <div className="stat-label">Active model</div>
                  <div className="stat-value mono" style={{ fontSize: 15, paddingTop: 2 }}>
                    {aiMeta.default_model}
                  </div>
                  <div className="stat-meta">{aiMeta.ai_configured ? 'Upstream connected' : 'Key missing'}</div>
                </div>
                <div className="stat-cell">
                  <div className="stat-label">Metering</div>
                  <div className="stat-value">{formatIDR(aiMeta.cost_per_request_idr)}</div>
                  <div className="stat-meta">Per request · atomic deduction</div>
                </div>
                <div className="stat-cell">
                  <div className="stat-label">Rate limit (Redis)</div>
                  <div className="stat-value">
                    {rateRemaining !== null ? `${rateRemaining} / ${aiMeta.rate_limit_per_min}` : `${aiMeta.rate_limit_per_min} / min`}
                  </div>
                  <div className="stat-meta">
                    {rateRemaining !== null ? 'Remaining in current window' : 'Fixed 60s sliding bucket'}
                  </div>
                </div>
              </div>

              <section className="panel">
                <div className="panel-head">
                  <div>
                    <h2 className="panel-title">Inference workbench</h2>
                    <p className="panel-desc">Proxies prompts through the Go gateway with balance checks and usage logging.</p>
                  </div>
                  {chatMessages.length > 0 && (
                    <button type="button" className="btn btn-outline btn-sm" onClick={() => setChatMessages([])}>
                      Clear
                    </button>
                  )}
                </div>
                <div className="panel-body">
                  <div className="transcript" ref={transcriptRef}>
                    {chatMessages.length === 0 ? (
                      <div className="empty-state">
                        No requests in this session. Enter a prompt below to call <span className="mono">/api/ai/chat</span>.
                      </div>
                    ) : (
                      chatMessages.map((m, idx) => (
                        <div key={idx} className={`turn ${m.role === 'assistant' ? 'turn-assistant' : ''}`}>
                          <div className="turn-head">
                            <span className="turn-role">{m.role === 'user' ? 'User' : 'Assistant'}</span>
                            {m.meta && <span className="turn-meta">{m.meta}</span>}
                          </div>
                          <div className="turn-body" style={m.error ? { color: 'var(--err)' } : undefined}>
                            {m.text}
                          </div>
                        </div>
                      ))
                    )}
                    {aiBusy && (
                      <div className="turn turn-assistant">
                        <div className="turn-head">
                          <span className="turn-role">Assistant</span>
                        </div>
                        <div className="turn-body subtle mono">Generating response...</div>
                      </div>
                    )}
                  </div>

                  <form onSubmit={handleSendAI}>
                    <div className="composer">
                      <textarea
                        className="textarea"
                        rows={2}
                        value={prompt}
                        onChange={(e) => setPrompt(e.target.value)}
                        onKeyDown={handlePromptKeyDown}
                        placeholder="Write a prompt..."
                        disabled={aiBusy}
                      />
                      <button className="btn" disabled={aiBusy || !prompt.trim()}>
                        {aiBusy ? 'Sending...' : `Run · ${formatIDR(aiMeta.cost_per_request_idr)}`}
                      </button>
                    </div>
                    <div className="composer-hint">
                      <span>Press Ctrl+Enter (or Cmd+Enter) to run</span>
                      <span className="mono">POST /api/ai/chat</span>
                    </div>
                  </form>
                </div>
              </section>

              <section className="panel">
                <div className="panel-head">
                  <div>
                    <h2 className="panel-title">Usage log</h2>
                    <p className="panel-desc">Last 30 metered requests stored in Postgres.</p>
                  </div>
                </div>
                {aiLogs.length === 0 ? (
                  <div className="empty-state">No AI requests recorded yet.</div>
                ) : (
                  <div className="table-wrap">
                    <table>
                      <thead>
                        <tr>
                          <th>Time</th>
                          <th>Model</th>
                          <th>Prompt</th>
                          <th>Tokens</th>
                          <th style={{ textAlign: 'right' }}>Cost</th>
                        </tr>
                      </thead>
                      <tbody>
                        {aiLogs.map((log) => (
                          <tr key={log.id}>
                            <td className="muted num" style={{ whiteSpace: 'nowrap' }}>{formatTime(log.created_at)}</td>
                            <td className="mono">{log.model}</td>
                            <td>{log.prompt.length > 64 ? `${log.prompt.slice(0, 64)}…` : log.prompt}</td>
                            <td className="mono num muted" title={`Prompt: ${log.prompt_tokens}, Completion: ${log.completion_tokens}`}>
                              {log.prompt_tokens + log.completion_tokens}
                            </td>
                            <td className="num" style={{ textAlign: 'right' }}>{formatIDR(log.cost_idr)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </section>
            </>
          )}

          {tab === 'wallet' && (
            <>
              <div className="stat-strip">
                <div className="stat-cell">
                  <div className="stat-label">Available balance</div>
                  <div className="stat-value">{formatIDR(user.balance_idr)}</div>
                  <div className="stat-meta">Enforced non-negative in Postgres</div>
                </div>
                <div className="stat-cell">
                  <div className="stat-label">Payment gateway</div>
                  <div className="stat-value" style={{ fontSize: 15, paddingTop: 2 }}>
                    {sandboxMock ? 'Local mock sandbox' : 'Sumopod Sandbox'}
                  </div>
                  <div className="stat-meta">Atomic SELECT ... FOR UPDATE webhook</div>
                </div>
                <div className="stat-cell">
                  <div className="stat-label">Ledger entries</div>
                  <div className="stat-value">{transactions.length}</div>
                  <div className="stat-meta">Top-ups, deploys, AI usage, refunds</div>
                </div>
              </div>

              <section className="panel">
                <div className="panel-head">
                  <div>
                    <h2 className="panel-title">Add funds</h2>
                    <p className="panel-desc">
                      {sandboxMock
                        ? 'Create a QRIS top-up order and settle it via the local mock webhook.'
                        : 'Create a QRIS top-up order via Sumopod Managed Payment Sandbox.'}
                    </p>
                  </div>
                </div>
                <div className="panel-body">
                  <div className="amount-chips">
                    {[10000, 25000, 50000, 100000].map((amt) => (
                      <button
                        key={amt}
                        type="button"
                        className={`chip ${Number(topupAmount) === amt ? 'active' : ''}`}
                        onClick={() => setTopupAmount(amt)}
                      >
                        {formatIDR(amt)}
                      </button>
                    ))}
                  </div>

                  <form onSubmit={handleTopup} className="row">
                    <input
                      className="input num"
                      type="number"
                      min={1000}
                      max={10000000}
                      step={1000}
                      style={{ maxWidth: 200 }}
                      value={topupAmount}
                      onChange={(e) => setTopupAmount(e.target.value)}
                    />
                    <button className="btn" disabled={walletBusy}>
                      {walletBusy ? 'Creating order...' : 'Create QRIS order'}
                    </button>
                  </form>

                  {pendingTopup && (
                    <div className="pending-order">
                      <div>
                        <div style={{ fontWeight: 500 }}>
                          Pending order <span className="mono">{pendingTopup.order_id}</span>
                        </div>
                        <div className="muted num" style={{ fontSize: 12.5 }}>
                          Amount: {formatIDR(pendingTopup.amount_idr)} · Method: QRIS
                        </div>
                      </div>
                      <div className="row">
                        {pendingTopup.mode === 'sumopod_sandbox' ? (
                          <a className="btn btn-sm" href={pendingTopup.payment_link_url} target="_blank" rel="noreferrer">
                            Open checkout ↗
                          </a>
                        ) : (
                          <button
                            type="button"
                            className="btn btn-sm"
                            disabled={walletBusy}
                            onClick={() => handleSimulatePay(pendingTopup.order_id)}
                          >
                            Simulate paid webhook
                          </button>
                        )}
                        <button type="button" className="btn btn-outline btn-sm" onClick={refreshAll}>
                          Check status
                        </button>
                      </div>
                    </div>
                  )}
                </div>
              </section>

              <section className="panel">
                <div className="panel-head">
                  <div>
                    <h2 className="panel-title">Transaction ledger</h2>
                    <p className="panel-desc">Immutable balance movements for this workspace.</p>
                  </div>
                </div>
                {transactions.length === 0 ? (
                  <div className="empty-state">No transactions recorded yet.</div>
                ) : (
                  <div className="table-wrap">
                    <table>
                      <thead>
                        <tr>
                          <th>Time</th>
                          <th>Order ID</th>
                          <th>Type</th>
                          <th>Status</th>
                          <th style={{ textAlign: 'right' }}>Amount</th>
                          <th style={{ textAlign: 'right' }}>Action</th>
                        </tr>
                      </thead>
                      <tbody>
                        {transactions.map((tx) => {
                          const isCredit = tx.type === 'TOPUP' || tx.type === 'REFUND';
                          const statusDot =
                            tx.status === 'PAID' ? 'dot-ok' : tx.status === 'PENDING' ? 'dot-warn' : 'dot-err';
                          return (
                            <tr key={tx.id}>
                              <td className="muted num" style={{ whiteSpace: 'nowrap' }}>{formatTime(tx.created_at)}</td>
                              <td className="mono">{tx.order_id}</td>
                              <td><span className="tag">{tx.type}</span></td>
                              <td>
                                <span className="status-inline">
                                  <span className={`dot ${statusDot}`} />
                                  {tx.status.charAt(0) + tx.status.slice(1).toLowerCase()}
                                </span>
                              </td>
                              <td className={`num ${isCredit ? 'amount-pos' : 'amount-neg'}`} style={{ textAlign: 'right' }}>
                                {isCredit ? '+' : '−'}{formatIDR(tx.amount_idr)}
                              </td>
                              <td style={{ textAlign: 'right' }}>
                                {tx.type === 'TOPUP' && tx.status === 'PENDING' ? (
                                  sandboxMock ? (
                                    <button
                                      type="button"
                                      className="btn btn-outline btn-sm"
                                      disabled={walletBusy}
                                      onClick={() => handleSimulatePay(tx.order_id)}
                                    >
                                      Settle
                                    </button>
                                  ) : tx.payment_url ? (
                                    <a href={tx.payment_url} target="_blank" rel="noreferrer">Pay ↗</a>
                                  ) : (
                                    <span className="subtle">—</span>
                                  )
                                ) : (
                                  <span className="subtle">—</span>
                                )}
                              </td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                  </div>
                )}
              </section>
            </>
          )}
        </main>
      </div>
    </div>
  );
}
