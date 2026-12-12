import React, { useEffect, useState, useCallback } from 'react';
import { apiRequest, formatIDR, getToken, setToken, getApiBase } from './api';

export default function App() {
  const [user, setUser] = useState(null);
  const [health, setHealth] = useState(null);
  const [loadingSession, setLoadingSession] = useState(true);
  const [tab, setTab] = useState('containers');
  const [banner, setBanner] = useState(null);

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
  const [containerName, setContainerName] = useState('demo-app');
  const [selectedImage, setSelectedImage] = useState('traefik/whoami');
  const [containerBusy, setContainerBusy] = useState(false);

  // AI state
  const [aiMeta, setAiMeta] = useState({ default_model: 'gemini-3.5-flash-lite', cost_per_request_idr: 50, rate_limit_per_min: 10, ai_configured: false });
  const [aiLogs, setAiLogs] = useState([]);
  const [chatMessages, setChatMessages] = useState([]);
  const [prompt, setPrompt] = useState('');
  const [aiBusy, setAiBusy] = useState(false);
  const [rateRemaining, setRateRemaining] = useState(null);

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
      notify('ok', authMode === 'register' ? 'Account created! Top up balance to deploy containers or call AI.' : 'Signed in.');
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
      notify('info', `Order ${data.order_id} created (${data.mode}). Complete payment to credit your balance.`);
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
      notify('ok', `Order ${orderId} credited! New balance: ${formatIDR(res.balance_idr)}`);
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
      notify('ok', `Deployed ${res.container.name} on port ${res.container.host_port}!`);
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
        notify('ok', 'Container deleted.');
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
    if (!prompt.trim()) return;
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
          role: 'ai',
          text: res.reply,
          meta: `${res.model} · -${formatIDR(res.cost_idr)} · tokens: ${res.usage?.total_tokens ?? 0}`,
        },
      ]);
      await refreshAll();
    } catch (err) {
      setChatMessages((prev) => [...prev, { role: 'ai', text: `Error: ${err.message}` }]);
      notify('err', err.message);
    } finally {
      setAiBusy(false);
    }
  }

  if (loadingSession) {
    return <div className="auth-wrap"><div className="muted">Loading Mini-Sumopod...</div></div>;
  }

  if (!user) {
    return (
      <div className="auth-wrap">
        <div className="card auth-card">
          <div className="brand" style={{ marginBottom: 8 }}>
            <span>Mini-Sumopod</span>
            <span className="brand-badge">PoC</span>
          </div>
          <p className="muted" style={{ marginTop: 0, marginBottom: 18 }}>
            Cloud Containers + Managed Payment Sandbox + Metered AI Gateway
          </p>

          {banner && <div className={`alert alert-${banner.type}`}>{banner.text}</div>}

          <div className="tabs" style={{ marginBottom: 14 }}>
            <button type="button" className={`tab-btn ${authMode === 'login' ? 'active' : ''}`} onClick={() => setAuthMode('login')}>
              Login
            </button>
            <button type="button" className={`tab-btn ${authMode === 'register' ? 'active' : ''}`} onClick={() => setAuthMode('register')}>
              Register
            </button>
          </div>

          <form onSubmit={handleAuth}>
            <div className="field">
              <label className="label">Email</label>
              <input className="input" type="email" required value={email} onChange={(e) => setEmail(e.target.value)} placeholder="you@example.com" />
            </div>
            <div className="field">
              <label className="label">Password</label>
              <input className="input" type="password" required minLength={6} value={password} onChange={(e) => setPassword(e.target.value)} placeholder="Min 6 characters" />
            </div>
            <button className="btn" style={{ width: '100%' }} disabled={authBusy}>
              {authBusy ? 'Please wait...' : authMode === 'register' ? 'Create Account' : 'Sign In'}
            </button>
          </form>
        </div>
      </div>
    );
  }

  return (
    <div>
      <header className="topbar">
        <div className="brand">
          <span>Mini-Sumopod</span>
          <span className="brand-badge">Go + Docker + Redis + AI</span>
        </div>
        <div className="header-right">
          <span className="balance-pill">{formatIDR(user.balance_idr)}</span>
          <span className="muted">{user.email}</span>
          <button className="btn btn-secondary btn-sm" onClick={refreshAll}>Refresh</button>
          <button className="btn btn-secondary btn-sm" onClick={handleLogout}>Logout</button>
        </div>
      </header>

      <main className="container">
        {health && (
          <div className="health-bar">
            <span className="health-pill"><span className={`dot ${health.postgres ? 'ok' : 'err'}`} />Postgres</span>
            <span className="health-pill"><span className={`dot ${health.redis ? 'ok' : 'err'}`} />Redis</span>
            <span className="health-pill"><span className={`dot ${health.docker ? 'ok' : 'err'}`} />Docker Engine</span>
            <span className="health-pill"><span className={`dot ${health.payment_mode === 'sumopod_sandbox' ? 'ok' : 'warn'}`} />Pay: {health.payment_mode}</span>
            <span className="health-pill"><span className={`dot ${health.ai_configured ? 'ok' : 'warn'}`} />AI: {health.ai_model}</span>
          </div>
        )}

        {banner && <div className={`alert alert-${banner.type}`}>{banner.text}</div>}

        <div className="tabs">
          <button className={`tab-btn ${tab === 'containers' ? 'active' : ''}`} onClick={() => setTab('containers')}>
            Containers ({containers.length})
          </button>
          <button className={`tab-btn ${tab === 'wallet' ? 'active' : ''}`} onClick={() => setTab('wallet')}>
            Wallet & Top-Up
          </button>
          <button className={`tab-btn ${tab === 'ai' ? 'active' : ''}`} onClick={() => setTab('ai')}>
            AI Gateway
          </button>
        </div>

        {tab === 'containers' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            <div className="card">
              <h3>Deploy Container</h3>
              <p className="muted" style={{ marginTop: -6 }}>
                Fee: <strong>{formatIDR(presetsInfo.deploy_fee_idr)}</strong> per deploy · Hard limits: 128MB RAM, 0.5 CPU, 64 PIDs, dropped Linux capabilities · Max {presetsInfo.max_per_user} active containers.
              </p>

              <div className="grid-3" style={{ marginBottom: 14 }}>
                {(presetsInfo.presets || []).map((p) => (
                  <div
                    key={p.image}
                    className={`preset-card ${selectedImage === p.image ? 'selected' : ''}`}
                    onClick={() => setSelectedImage(p.image)}
                  >
                    <div style={{ fontWeight: 600 }}>{p.label}</div>
                    <div className="mono muted" style={{ margin: '4px 0' }}>{p.image}</div>
                    <div className="muted" style={{ fontSize: '0.8rem' }}>{p.description}</div>
                  </div>
                ))}
              </div>

              <form onSubmit={handleDeploy} className="row">
                <input
                  className="input"
                  style={{ maxWidth: 280 }}
                  value={containerName}
                  onChange={(e) => setContainerName(e.target.value)}
                  placeholder="app-name (lowercase)"
                  required
                />
                <button className="btn" disabled={containerBusy}>
                  {containerBusy ? 'Deploying...' : `Deploy (${formatIDR(presetsInfo.deploy_fee_idr)})`}
                </button>
              </form>
            </div>

            <div className="card">
              <h3>Your Containers</h3>
              {containers.length === 0 ? (
                <p className="muted">No containers deployed yet.</p>
              ) : (
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>Name</th>
                        <th>Image</th>
                        <th>Status</th>
                        <th>Port / Live URL</th>
                        <th>Actions</th>
                      </tr>
                    </thead>
                    <tbody>
                      {containers.map((ct) => {
                        const previewHref = getApiBase() ? `${getApiBase()}/c/${ct.id}/` : `/c/${ct.id}/`;
                        return (
                          <tr key={ct.id}>
                            <td>
                              <strong>{ct.name}</strong>
                              <div className="mono muted">{ct.docker_id.slice(0, 12)}</div>
                            </td>
                            <td className="mono">{ct.image}</td>
                            <td>
                              <span className={`badge ${ct.status === 'RUNNING' ? 'badge-green' : 'badge-amber'}`}>
                                {ct.status}
                              </span>
                            </td>
                            <td>
                              <div className="mono">127.0.0.1:{ct.host_port}</div>
                              {ct.status === 'RUNNING' && (
                                <a href={previewHref} target="_blank" rel="noreferrer">Open Live App ↗</a>
                              )}
                            </td>
                            <td>
                              <div className="row">
                                {ct.status === 'RUNNING' ? (
                                  <button className="btn btn-secondary btn-sm" disabled={containerBusy} onClick={() => handleContainerAction(ct.id, 'stop')}>
                                    Stop
                                  </button>
                                ) : (
                                  <button className="btn btn-secondary btn-sm" disabled={containerBusy} onClick={() => handleContainerAction(ct.id, 'start')}>
                                    Start
                                  </button>
                                )}
                                <button className="btn btn-danger btn-sm" disabled={containerBusy} onClick={() => handleContainerAction(ct.id, 'delete')}>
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
            </div>
          </div>
        )}

        {tab === 'wallet' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            <div className="card">
              <h3>Top-Up Balance (Sumopod Managed Payment Sandbox)</h3>
              <p className="muted" style={{ marginTop: -6 }}>
                Current balance: <strong>{formatIDR(user.balance_idr)}</strong> · Mode: <span className="mono">{sandboxMock ? 'local_mock (set SUMOPOD_API_KEY for live sandbox)' : 'sumopod_sandbox'}</span>
              </p>

              <div className="row" style={{ marginBottom: 12 }}>
                {[10000, 25000, 50000, 100000].map((amt) => (
                  <button key={amt} type="button" className="btn btn-secondary btn-sm" onClick={() => setTopupAmount(amt)}>
                    {formatIDR(amt)}
                  </button>
                ))}
              </div>

              <form onSubmit={handleTopup} className="row">
                <input
                  className="input"
                  type="number"
                  min={1000}
                  max={10000000}
                  step={1000}
                  style={{ maxWidth: 220 }}
                  value={topupAmount}
                  onChange={(e) => setTopupAmount(e.target.value)}
                />
                <button className="btn" disabled={walletBusy}>
                  {walletBusy ? 'Creating...' : 'Create QRIS Top-Up'}
                </button>
              </form>

              {pendingTopup && (
                <div className="alert alert-info" style={{ marginTop: 14, marginBottom: 0 }}>
                  <div><strong>Pending Order:</strong> <span className="mono">{pendingTopup.order_id}</span> ({formatIDR(pendingTopup.amount_idr)})</div>
                  <div className="row" style={{ marginTop: 10 }}>
                    {pendingTopup.mode === 'sumopod_sandbox' ? (
                      <a className="btn btn-sm" href={pendingTopup.payment_link_url} target="_blank" rel="noreferrer">
                        Open Sumopod Sandbox Checkout ↗
                      </a>
                    ) : (
                      <button className="btn btn-sm" disabled={walletBusy} onClick={() => handleSimulatePay(pendingTopup.order_id)}>
                        Simulate Paid Webhook (Local Mock)
                      </button>
                    )}
                    <button className="btn btn-secondary btn-sm" onClick={refreshAll}>
                      Check Status
                    </button>
                  </div>
                </div>
              )}
            </div>

            <div className="card">
              <h3>Transaction History</h3>
              {transactions.length === 0 ? (
                <p className="muted">No transactions yet.</p>
              ) : (
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>Order ID</th>
                        <th>Type</th>
                        <th>Amount</th>
                        <th>Status</th>
                        <th>Action</th>
                      </tr>
                    </thead>
                    <tbody>
                      {transactions.map((tx) => (
                        <tr key={tx.id}>
                          <td className="mono">{tx.order_id}</td>
                          <td><span className="badge badge-blue">{tx.type}</span></td>
                          <td>{formatIDR(tx.amount_idr)}</td>
                          <td>
                            <span className={`badge ${tx.status === 'PAID' ? 'badge-green' : tx.status === 'PENDING' ? 'badge-amber' : 'badge-red'}`}>
                              {tx.status}
                            </span>
                          </td>
                          <td>
                            {tx.type === 'TOPUP' && tx.status === 'PENDING' && (
                              sandboxMock ? (
                                <button className="btn btn-secondary btn-sm" disabled={walletBusy} onClick={() => handleSimulatePay(tx.order_id)}>
                                  Simulate Paid
                                </button>
                              ) : tx.payment_url ? (
                                <a href={tx.payment_url} target="_blank" rel="noreferrer">Pay ↗</a>
                              ) : null
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </div>
        )}

        {tab === 'ai' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            <div className="card">
              <h3>AI Gateway Playground ("Jualan AI")</h3>
              <p className="muted" style={{ marginTop: -6 }}>
                Model: <span className="mono">{aiMeta.default_model}</span> · Price: <strong>{formatIDR(aiMeta.cost_per_request_idr)}/req</strong> · Redis rate limit: <strong>{aiMeta.rate_limit_per_min} req/min</strong>
                {rateRemaining !== null ? ` (remaining this min: ${rateRemaining})` : ''}
              </p>

              <div className="chat-box">
                {chatMessages.length === 0 && (
                  <div className="muted">Send a prompt to test the metered AI proxy (backed by Gemini / Groq / OpenAI-compatible upstream).</div>
                )}
                {chatMessages.map((m, idx) => (
                  <div key={idx} className={`msg ${m.role === 'user' ? 'msg-user' : 'msg-ai'}`}>
                    <div>{m.text}</div>
                    {m.meta && <div className="msg-meta">{m.meta}</div>}
                  </div>
                ))}
              </div>

              <form onSubmit={handleSendAI} className="row">
                <input
                  className="input"
                  style={{ flex: 1 }}
                  value={prompt}
                  onChange={(e) => setPrompt(e.target.value)}
                  placeholder="Ask anything..."
                  disabled={aiBusy}
                />
                <button className="btn" disabled={aiBusy || !prompt.trim()}>
                  {aiBusy ? 'Thinking...' : `Send (${formatIDR(aiMeta.cost_per_request_idr)})`}
                </button>
              </form>
            </div>

            <div className="card">
              <h3>Recent AI Usage Logs</h3>
              {aiLogs.length === 0 ? (
                <p className="muted">No AI requests logged yet.</p>
              ) : (
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>Model</th>
                        <th>Prompt</th>
                        <th>Tokens</th>
                        <th>Cost</th>
                      </tr>
                    </thead>
                    <tbody>
                      {aiLogs.map((log) => (
                        <tr key={log.id}>
                          <td className="mono">{log.model}</td>
                          <td>{log.prompt.length > 70 ? `${log.prompt.slice(0, 70)}…` : log.prompt}</td>
                          <td className="mono">{log.prompt_tokens + log.completion_tokens}</td>
                          <td>{formatIDR(log.cost_idr)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </div>
        )}
      </main>
    </div>
  );
}
