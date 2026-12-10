import React, { useEffect, useRef, useState } from 'react';
import { Activity, Wifi, Smartphone, AlertTriangle, CheckCircle2, Layers, Gauge } from 'lucide-react';

function TelemetryChart({ data, keys, colors, maxVal, unit, threshold }) {
  const width = 460;
  const height = 130;
  const padLeft = 40;
  const padRight = 10;
  const padTop = 12;
  const padBottom = 18;
  const plotW = width - padLeft - padRight;
  const plotH = height - padTop - padBottom;

  const getPoints = (key) => {
    if (data.length < 2) return '';
    return data
      .map((pt, i) => {
        const x = padLeft + (i / Math.max(1, data.length - 1)) * plotW;
        const val = Math.min(maxVal, Math.max(0, pt[key] || 0));
        const y = padTop + plotH - (val / maxVal) * plotH;
        return `${x.toFixed(1)},${y.toFixed(1)}`;
      })
      .join(' ');
  };

  const getArea = (key) => {
    const pts = getPoints(key);
    if (!pts) return '';
    const lastX = padLeft + plotW;
    const baseY = padTop + plotH;
    return `M ${padLeft},${baseY} L ${pts.replace(/ /g, ' L ')} L ${lastX},${baseY} Z`;
  };

  const threshY = threshold ? padTop + plotH - (Math.min(maxVal, threshold) / maxVal) * plotH : null;

  return (
    <svg viewBox={`0 0 ${width} ${height}`} style={{ width: '100%', height: '100%', display: 'block' }}>
      {[0, 0.5, 1].map((ratio, idx) => {
        const y = padTop + plotH * (1 - ratio);
        const label = Math.round(maxVal * ratio);
        return (
          <g key={idx}>
            <line x1={padLeft} y1={y} x2={width - padRight} y2={y} stroke="#1e293b" strokeWidth="1" />
            <text x={padLeft - 8} y={y + 4} fill="#94a3b8" fontSize="10.5" textAnchor="end" fontFamily="monospace">
              {label}
            </text>
          </g>
        );
      })}

      {threshY !== null && (
        <g>
          <line
            x1={padLeft}
            y1={threshY}
            x2={width - padRight}
            y2={threshY}
            stroke="#ef4444"
            strokeWidth="1.2"
            strokeDasharray="4 3"
          />
          <text x={width - padRight - 4} y={threshY - 4} fill="#f87171" fontSize="9.5" fontWeight="700" textAnchor="end" fontFamily="monospace">
            FAILOVER LIMIT ({threshold}
            {unit})
          </text>
        </g>
      )}

      {keys.map((k, idx) => (
        <g key={k}>
          <path d={getArea(k)} fill={colors[idx]} fillOpacity="0.16" />
          <polyline fill="none" stroke={colors[idx]} strokeWidth="2.4" strokeLinejoin="round" points={getPoints(k)} />
        </g>
      ))}
    </svg>
  );
}

export default function App() {
  const [connected, setConnected] = useState(false);
  const [mpFrame, setMpFrame] = useState(null);
  const [spFrame, setSpFrame] = useState(null);
  const [spStalled, setSpStalled] = useState(false);
  const [netProfile, setNetProfile] = useState('restore');
  const [history, setHistory] = useState([]);
  const [stats, setStats] = useState({
    mode: 'NORMAL_WRR',
    primary_weight: 80,
    secondary_weight: 20,
    primary_kbps: 0,
    secondary_kbps: 0,
    primary_rtt_ms: 0,
    secondary_rtt_ms: 0,
    primary_loss_pct: 0,
    secondary_loss_pct: 0,
    mp_frames_recovered: 0,
    mp_frames_dropped: 0,
    sp_frames_received: 0,
    sp_frames_dropped: 0,
  });

const wsRef = useRef(null);
  const lastSpTimeRef = useRef(Date.now());
  const baselineRef = useRef({ mpRec: 0, mpDrop: 0, spRec: 0, spDrop: 0 });

  const applyNetProfile = async (mode) => {
    try {
      const res = await fetch(`http://localhost:8081/netem?mode=${mode}`, { method: 'POST' });
      if (res.ok) {
        setNetProfile(mode);
        baselineRef.current = {
          mpRec: stats.mp_frames_recovered,
          mpDrop: stats.mp_frames_dropped,
          spRec: stats.sp_frames_received,
          spDrop: stats.sp_frames_dropped,
        };
      }
    } catch (err) {
      console.error('Failed to apply netem profile:', err);
    }
  };

  useEffect(() => {
    const connect = () => {
      const ws = new WebSocket('ws://localhost:8081/ws');
      wsRef.current = ws;

      ws.onopen = () => setConnected(true);
      ws.onclose = () => {
        setConnected(false);
        setTimeout(connect, 1500);
      };

      ws.onmessage = (event) => {
        const msg = JSON.parse(event.data);
        if (msg.type === 'frame') {
          if (msg.stream === 'multipath') {
            setMpFrame(`data:image/jpeg;base64,${msg.image}`);
          } else if (msg.stream === 'single') {
            setSpFrame(`data:image/jpeg;base64,${msg.image}`);
            lastSpTimeRef.current = Date.now();
            setSpStalled(false);
          }
        } else if (msg.type === 'stats' && msg.stats) {
          setStats(msg.stats);
          setHistory((prev) => [
            ...prev.slice(-49),
            {
              p0: Math.round(msg.stats.primary_kbps),
              p1: Math.round(msg.stats.secondary_kbps),
              rtt0: Math.round(msg.stats.primary_rtt_ms),
              rtt1: Math.round(msg.stats.secondary_rtt_ms),
            },
          ]);
        }
      };
    };

    connect();
    const stallCheck = setInterval(() => {
      if (Date.now() - lastSpTimeRef.current > 500) setSpStalled(true);
    }, 300);

    return () => {
      clearInterval(stallCheck);
      wsRef.current?.close();
    };
  }, []);

  const isFailover = stats.mode === 'FAILOVER_4G';
  const totalKbps = stats.primary_kbps + stats.secondary_kbps;

  const dMpRec = Math.max(0, stats.mp_frames_recovered - baselineRef.current.mpRec);
  const dMpDrop = Math.max(0, stats.mp_frames_dropped - baselineRef.current.mpDrop);
  const dSpRec = Math.max(0, stats.sp_frames_received - baselineRef.current.spRec);
  const dTotal = Math.max(1, dMpRec + dMpDrop);

  const mpContinuity = ((dMpRec / dTotal) * 100).toFixed(1);
  const spContinuity = Math.min(100, (dSpRec / dTotal) * 100).toFixed(1);

  const maxKbps = Math.max(1000, Math.ceil(Math.max(...history.map((h) => Math.max(h.p0, h.p1)), 500) / 500) * 500);
  const maxRtt = Math.max(200, Math.ceil(Math.max(...history.map((h) => Math.max(h.rtt0, h.rtt1)), 150) / 50) * 50);

  return (
    <div style={styles.page}>
      {/* TOP COMMAND BAR */}
      <header style={styles.topBar}>
        <div style={styles.brandGroup}>
          <div style={styles.logoMark}>MP</div>
          <div>
            <div style={styles.title}>MULTIPATH WEBRTC SLICING ENGINE</div>
            <div style={styles.subtitle}>CONTROL ROOM TELEMETRY &amp; SUB-FRAME FAILOVER MONITOR</div>
          </div>
          <span
            style={{
              ...styles.statusPill,
              background: connected ? 'rgba(16, 185, 129, 0.16)' : 'rgba(239, 68, 68, 0.16)',
              color: connected ? '#34d399' : '#f87171',
              borderColor: connected ? '#059669' : '#dc2626',
            }}
          >
            {connected ? '● ENGINE ONLINE' : '○ RECEIVER OFFLINE'}
          </span>
          <span
            style={{
              ...styles.statusPill,
              background: isFailover ? 'rgba(245, 158, 11, 0.18)' : 'rgba(59, 130, 246, 0.18)',
              color: isFailover ? '#fbbf24' : '#60a5fa',
              borderColor: isFailover ? '#d97706' : '#2563eb',
            }}
          >
            {isFailover
              ? '⚡ FAILOVER: 100% 4G'
              : `⇄ WRR SPLIT: ${stats.primary_weight}% / ${stats.secondary_weight}%`}
          </span>
        </div>

        <div style={styles.chaosBar}>
          <span style={styles.chaosLabel}>FAULT INJECTION:</span>
          <button
            onClick={() => applyNetProfile('restore')}
            style={{
              ...styles.chaosBtn,
              background: netProfile === 'restore' ? '#059669' : 'transparent',
              color: netProfile === 'restore' ? '#fff' : '#cbd5e1',
            }}
          >
            HEALTHY
          </button>
          <button
            onClick={() => applyNetProfile('degrade')}
            style={{
              ...styles.chaosBtn,
              background: netProfile === 'degrade' ? '#d97706' : 'transparent',
              color: netProfile === 'degrade' ? '#fff' : '#cbd5e1',
            }}
          >
            DEGRADE (30%)
          </button>
          <button
            onClick={() => applyNetProfile('blackout')}
            style={{
              ...styles.chaosBtn,
              background: netProfile === 'blackout' ? '#dc2626' : 'transparent',
              color: netProfile === 'blackout' ? '#fff' : '#cbd5e1',
            }}
          >
            BLACKOUT
          </button>
        </div>
      </header>

      {/* 4-COLUMN KPI STRIP */}
      <section style={styles.kpiRow}>
        <div style={styles.kpiCard}>
          <div style={styles.kpiLabel}>FRAME CONTINUITY (MULTIPATH vs SINGLE)</div>
          <div style={styles.kpiValueRow}>
            <span style={{ ...styles.kpiBig, color: '#34d399' }}>{mpContinuity}%</span>
            <span style={styles.kpiDivider}>vs</span>
            <span style={{ ...styles.kpiSecondary, color: spStalled ? '#f87171' : '#cbd5e1' }}>{spContinuity}%</span>
          </div>
          <div style={styles.kpiFoot}>
            MP Dropped: <strong>{stats.mp_frames_dropped}</strong> &nbsp;•&nbsp; SP Dropped: <strong>{stats.sp_frames_dropped}</strong>
          </div>
        </div>

        <div style={styles.kpiCard}>
          <div style={styles.kpiLabel}>AGGREGATE STREAM THROUGHPUT</div>
          <div style={styles.kpiValueRow}>
            <span style={styles.kpiBig}>{(totalKbps / 1000).toFixed(2)}</span>
            <span style={styles.kpiUnit}>Mbps</span>
          </div>
          <div style={styles.kpiFoot}>
            Active Load: <strong>{stats.primary_weight}% Wi-Fi</strong> / <strong>{stats.secondary_weight}% 4G</strong>
          </div>
        </div>

        <div style={{ ...styles.kpiCard, borderLeft: '4px solid #3b82f6' }}>
          <div style={styles.kpiLabel}>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, color: '#60a5fa' }}>
              <Wifi size={15} /> PATH 0 • PRIMARY (WI-FI)
            </span>
          </div>
          <div style={styles.kpiValueRow}>
            <span style={styles.kpiBig}>{Math.round(stats.primary_kbps)}</span>
            <span style={styles.kpiUnit}>Kbps</span>
          </div>
          <div style={styles.kpiFoot}>
            RTT: <strong>{stats.primary_rtt_ms.toFixed(1)} ms</strong> &nbsp;•&nbsp; Loss:{' '}
            <strong style={{ color: stats.primary_loss_pct > 15 ? '#f87171' : '#34d399' }}>
              {stats.primary_loss_pct.toFixed(1)}%
            </strong>
          </div>
        </div>

        <div style={{ ...styles.kpiCard, borderLeft: '4px solid #f59e0b' }}>
          <div style={styles.kpiLabel}>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, color: '#fbbf24' }}>
              <Smartphone size={15} /> PATH 1 • SECONDARY (4G USB)
            </span>
          </div>
          <div style={styles.kpiValueRow}>
            <span style={styles.kpiBig}>{Math.round(stats.secondary_kbps)}</span>
            <span style={styles.kpiUnit}>Kbps</span>
          </div>
          <div style={styles.kpiFoot}>
            RTT: <strong>{stats.secondary_rtt_ms.toFixed(1)} ms</strong> &nbsp;•&nbsp; Loss:{' '}
            <strong style={{ color: stats.secondary_loss_pct > 15 ? '#f87171' : '#34d399' }}>
              {stats.secondary_loss_pct.toFixed(1)}%
            </strong>
          </div>
        </div>
      </section>

      {/* MAIN WORKSPACE */}
      <main style={styles.workspace}>
        <section style={styles.videoPane}>
          <div style={{ ...styles.streamCard, borderColor: '#065f46' }}>
            <div style={styles.streamHeader}>
              <span style={{ display: 'flex', alignItems: 'center', gap: 8, color: '#34d399', fontWeight: 800 }}>
                <CheckCircle2 size={17} /> MULTI-PATH SLICING ENGINE
              </span>
              <span style={styles.hudCounter}>FRAMES: {stats.mp_frames_recovered}</span>
            </div>
            <div style={styles.videoViewport}>
              {mpFrame ? (
                <img src={mpFrame} alt="Multi-Path Stream" style={styles.videoImg} />
              ) : (
                <span style={styles.placeholder}>AWAITING MULTIPATH STREAM...</span>
              )}
            </div>
          </div>

          <div style={{ ...styles.streamCard, borderColor: spStalled ? '#991b1b' : '#1e293b' }}>
            <div style={styles.streamHeader}>
              <span
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  gap: 8,
                  color: spStalled ? '#f87171' : '#34d399',
                  fontWeight: 800,
                }}
              >
                {spStalled ? <AlertTriangle size={17} /> : <CheckCircle2 size={17} />}
                {spStalled ? 'SINGLE-PATH BASELINE (STALLED)' : 'SINGLE-PATH BASELINE'}
              </span>
              <span style={styles.hudCounter}>FRAMES: {stats.sp_frames_received}</span>
            </div>
            <div style={styles.videoViewport}>
              {spFrame ? (
                <img src={spFrame} alt="Single-Path Baseline" style={styles.videoImg} />
              ) : (
                <span style={styles.placeholder}>AWAITING BASELINE STREAM...</span>
              )}
              {spStalled && spFrame && <div style={styles.freezeOverlay}>LINK LOST — STREAM FROZEN</div>}
            </div>
          </div>
        </section>

        <aside style={styles.telemetryPane}>
          <div style={styles.panelCard}>
            <div style={styles.panelHeader}>
              <span style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <Layers size={16} color="#60a5fa" /> DYNAMIC SCHEDULER WEIGHTS
              </span>
              <span style={styles.monoSmall}>
                {stats.primary_weight}% / {stats.secondary_weight}%
              </span>
            </div>
            <div style={styles.splitTrack}>
              <div style={{ width: `${stats.primary_weight}%`, background: '#3b82f6', transition: 'width 0.25s' }} />
              <div style={{ width: `${stats.secondary_weight}%`, background: '#f59e0b', transition: 'width 0.25s' }} />
            </div>
          </div>

          <div style={{ ...styles.panelCard, flex: 1, display: 'flex', flexDirection: 'column' }}>
            <div style={styles.panelHeader}>
              <span style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <Activity size={16} color="#34d399" /> PER-PATH THROUGHPUT (Kbps)
              </span>
              <span style={styles.legendRow}>
                <span style={{ color: '#60a5fa' }}>■ Wi-Fi</span>
                <span style={{ color: '#fbbf24' }}>■ 4G</span>
              </span>
            </div>
            <div style={{ flex: 1, minHeight: 0 }}>
              <TelemetryChart data={history} keys={['p0', 'p1']} colors={['#3b82f6', '#f59e0b']} maxVal={maxKbps} unit="Kbps" />
            </div>
          </div>

          <div style={{ ...styles.panelCard, flex: 1, display: 'flex', flexDirection: 'column' }}>
            <div style={styles.panelHeader}>
              <span style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <Gauge size={16} color="#fbbf24" /> PROBE RTT LATENCY (ms)
              </span>
              <span style={styles.legendRow}>
                <span style={{ color: '#38bdf8' }}>■ Wi-Fi</span>
                <span style={{ color: '#fb923c' }}>■ 4G</span>
              </span>
            </div>
            <div style={{ flex: 1, minHeight: 0 }}>
              <TelemetryChart
                data={history}
                keys={['rtt0', 'rtt1']}
                colors={['#38bdf8', '#fb923c']}
                maxVal={maxRtt}
                unit="ms"
                threshold={150}
              />
            </div>
          </div>
        </aside>
      </main>
    </div>
  );
}

const styles = {
  page: {
    width: '100vw',
    height: '100vh',
    overflow: 'hidden',
    background: '#060b14',
    color: '#f1f5f9',
    fontFamily: "'Inter', system-ui, -apple-system, sans-serif",
    display: 'flex',
    flexDirection: 'column',
    padding: '14px 20px',
    gap: 14,
  },
  topBar: {
    display: 'flex',
    justifyContent: 'space-between',
    alignItems: 'center',
    background: '#0d1526',
    border: '1px solid #1e293b',
    borderRadius: 10,
    padding: '10px 18px',
    flexShrink: 0,
    gap: 16,
  },
  brandGroup: { display: 'flex', alignItems: 'center', gap: 14, flexShrink: 0 },
  logoMark: {
    width: 36,
    height: 36,
    borderRadius: 8,
    background: 'linear-gradient(135deg, #2563eb, #059669)',
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'center',
    fontWeight: 800,
    fontSize: 15,
    flexShrink: 0,
  },
  title: { fontSize: 16, fontWeight: 800, letterSpacing: 0.5, color: '#f8fafc', whiteSpace: 'nowrap' },
  subtitle: { fontSize: 11, color: '#94a3b8', letterSpacing: 0.7, fontWeight: 600, whiteSpace: 'nowrap' },
  statusPill: {
    padding: '6px 12px',
    borderRadius: 6,
    border: '1px solid',
    fontSize: 12,
    fontWeight: 700,
    letterSpacing: 0.4,
    fontFamily: 'monospace',
    whiteSpace: 'nowrap',
  },
  chaosBar: {
    display: 'flex',
    alignItems: 'center',
    gap: 6,
    background: '#060b14',
    padding: '5px 8px',
    borderRadius: 8,
    border: '1px solid #1e293b',
    flexShrink: 0,
  },
  chaosLabel: { fontSize: 11, color: '#94a3b8', fontWeight: 700, padding: '0 6px', letterSpacing: 0.6, whiteSpace: 'nowrap' },
  chaosBtn: {
    border: 'none',
    padding: '7px 12px',
    borderRadius: 5,
    fontSize: 12,
    fontWeight: 700,
    cursor: 'pointer',
    letterSpacing: 0.4,
    whiteSpace: 'nowrap',
    transition: 'all 0.15s',
  },
  kpiRow: {
    display: 'grid',
    gridTemplateColumns: 'repeat(4, 1fr)',
    gap: 14,
    flexShrink: 0,
  },
  kpiCard: {
    background: '#0d1526',
    border: '1px solid #1e293b',
    borderRadius: 10,
    padding: '12px 18px',
  },
  kpiLabel: { fontSize: 12, fontWeight: 700, color: '#94a3b8', letterSpacing: 0.5, marginBottom: 6, whiteSpace: 'nowrap' },
  kpiValueRow: { display: 'flex', alignItems: 'baseline', gap: 8, fontVariantNumeric: 'tabular-nums' },
  kpiBig: { fontSize: 32, fontWeight: 800, lineHeight: 1.05, color: '#f8fafc' },
  kpiSecondary: { fontSize: 24, fontWeight: 700 },
  kpiDivider: { fontSize: 13, color: '#64748b', fontWeight: 600 },
  kpiUnit: { fontSize: 14, color: '#94a3b8', fontWeight: 700 },
  kpiFoot: { fontSize: 12.5, color: '#94a3b8', marginTop: 6, fontVariantNumeric: 'tabular-nums' },
  workspace: {
    flex: 1,
    minHeight: 0,
    display: 'grid',
    gridTemplateColumns: '1.65fr 1fr',
    gap: 14,
  },
  videoPane: {
    display: 'grid',
    gridTemplateColumns: '1fr 1fr',
    gap: 14,
    minHeight: 0,
  },
  streamCard: {
    background: '#0d1526',
    border: '1px solid #1e293b',
    borderRadius: 10,
    display: 'flex',
    flexDirection: 'column',
    overflow: 'hidden',
    minHeight: 0,
  },
  streamHeader: {
    display: 'flex',
    justifyContent: 'space-between',
    alignItems: 'center',
    padding: '10px 14px',
    background: '#09101d',
    borderBottom: '1px solid #1e293b',
    fontSize: 13,
    letterSpacing: 0.4,
    flexShrink: 0,
  },
  hudCounter: { fontFamily: 'monospace', fontSize: 12.5, color: '#cbd5e1', fontWeight: 700 },
  videoViewport: {
    flex: 1,
    position: 'relative',
    background: '#02040a',
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'center',
    minHeight: 0,
  },
  videoImg: { width: '100%', height: '100%', objectFit: 'contain' },
  placeholder: { color: '#64748b', fontSize: 13, fontFamily: 'monospace', letterSpacing: 0.8 },
  freezeOverlay: {
    position: 'absolute',
    bottom: 14,
    left: '50%',
    transform: 'translateX(-50%)',
    background: 'rgba(220, 38, 38, 0.94)',
    color: '#fff',
    padding: '6px 14px',
    borderRadius: 5,
    fontSize: 12,
    fontWeight: 800,
    letterSpacing: 0.8,
    fontFamily: 'monospace',
    whiteSpace: 'nowrap',
  },
  telemetryPane: {
    display: 'flex',
    flexDirection: 'column',
    gap: 14,
    minHeight: 0,
  },
  panelCard: {
    background: '#0d1526',
    border: '1px solid #1e293b',
    borderRadius: 10,
    padding: '12px 16px',
  },
  panelHeader: {
    display: 'flex',
    justifyContent: 'space-between',
    alignItems: 'center',
    fontSize: 12.5,
    fontWeight: 700,
    color: '#e2e8f0',
    letterSpacing: 0.5,
    marginBottom: 8,
  },
  monoSmall: { fontFamily: 'monospace', fontSize: 12.5, color: '#cbd5e1', fontWeight: 700 },
  legendRow: { display: 'flex', gap: 12, fontSize: 12, fontWeight: 700 },
  splitTrack: {
    height: 12,
    borderRadius: 6,
    background: '#02040a',
    overflow: 'hidden',
    display: 'flex',
  },
};