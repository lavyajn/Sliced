import React, { useEffect, useRef, useState } from 'react';
import { Activity, Wifi, Smartphone, AlertTriangle, CheckCircle2, Layers, Gauge } from 'lucide-react';

export default function App() {
  const [connected, setConnected] = useState(false);
  const [mpFrame, setMpFrame] = useState(null);
  const [spFrame, setSpFrame] = useState(null);
  const [spStalled, setSpStalled] = useState(false);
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
            ...prev.slice(-39),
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
      if (Date.now() - lastSpTimeRef.current > 500) {
        setSpStalled(true);
      }
    }, 300);

    return () => {
      clearInterval(stallCheck);
      wsRef.current?.close();
    };
  }, []);

  const isFailover = stats.mode === 'FAILOVER_4G';
  const maxKbps = Math.max(500, ...history.map((h) => Math.max(h.p0, h.p1)));
  const maxRtt = Math.max(100, ...history.map((h) => Math.max(h.rtt0, h.rtt1)));

  return (
    <div style={styles.page}>
      <header style={styles.header}>
        <div>
          <h1 style={styles.title}>Multi-Path WebRTC Data Slicing Engine</h1>
          <p style={styles.subtitle}>Real-Time Sub-Frame Parallel Transport, QoS Telemetry &amp; Dynamic Failover</p>
        </div>
        <div style={styles.badges}>
          <span style={{ ...styles.badge, background: connected ? '#064e3b' : '#7f1d1d', color: '#fff' }}>
            {connected ? '● ENGINE CONNECTED' : '○ WAITING FOR RECEIVER (:8081)'}
          </span>
          <span
            style={{
              ...styles.badge,
              background: isFailover ? '#b45309' : '#1d4ed8',
              color: '#fff',
              fontWeight: 700,
            }}
          >
            {isFailover
              ? '⚡ FAILOVER ACTIVE: 100% CELLULAR (4G)'
              : `⇄ DUAL-PATH WRR (${stats.primary_weight}% WI-FI / ${stats.secondary_weight}% 4G)`}
          </span>
        </div>
      </header>

      {/* Side-by-Side Video Comparison */}
      <section style={styles.videoGrid}>
        <div style={styles.card}>
          <div style={styles.cardHeader}>
            <span style={{ display: 'flex', alignItems: 'center', gap: 8, fontWeight: 700, color: '#34d399' }}>
              <CheckCircle2 size={18} /> MULTI-PATH SLICING ENGINE (OUR SOLUTION)
            </span>
            <span style={styles.metricPill}>
              Recovered: {stats.mp_frames_recovered} | Dropped: {stats.mp_frames_dropped}
            </span>
          </div>
          <div style={styles.videoBox}>
            {mpFrame ? (
              <img src={mpFrame} alt="Multi-Path Stream" style={styles.videoImg} />
            ) : (
              <span style={styles.placeholder}>Waiting for Multi-Path stream...</span>
            )}
          </div>
        </div>

        <div style={styles.card}>
          <div style={styles.cardHeader}>
            <span
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 8,
                fontWeight: 700,
                color: spStalled ? '#f87171' : '#34d399',
              }}
            >
              {spStalled ? <AlertTriangle size={18} /> : <CheckCircle2 size={18} />}
              {spStalled ? 'STANDARD SINGLE-PATH WEBRTC (FROZEN)' : 'STANDARD SINGLE-PATH WEBRTC (BASELINE)'}
            </span>
            <span style={styles.metricPill}>
              Received: {stats.sp_frames_received} | Dropped: {stats.sp_frames_dropped}
            </span>
          </div>
          <div style={styles.videoBox}>
            {spFrame ? (
              <img src={spFrame} alt="Single-Path Stream" style={styles.videoImg} />
            ) : (
              <span style={styles.placeholder}>Waiting for Baseline stream...</span>
            )}
          </div>
        </div>
      </section>

      {/* Path Allocation & QoS Metrics */}
      <section style={styles.statsGrid}>
        <div style={styles.card}>
          <div style={styles.cardHeader}>
            <span style={{ display: 'flex', alignItems: 'center', gap: 8, fontWeight: 600 }}>
              <Layers size={18} /> Dynamic Scheduler &amp; Path Health
            </span>
            <span style={{ fontSize: 13, color: '#94a3b8' }}>
              Wi-Fi {stats.primary_weight}% / Cellular {stats.secondary_weight}%
            </span>
          </div>

          <div style={styles.splitBar}>
            <div style={{ width: `${stats.primary_weight}%`, background: '#3b82f6', transition: 'width 0.25s' }} />
            <div style={{ width: `${stats.secondary_weight}%`, background: '#f59e0b', transition: 'width 0.25s' }} />
          </div>

          <div style={styles.pathRow}>
            <div style={styles.pathBox}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 6, color: '#60a5fa', fontWeight: 700 }}>
                <Wifi size={16} /> Path 0: Primary (Wi-Fi)
              </div>
              <div style={styles.bigNum}>{stats.primary_kbps.toFixed(1)} Kbps</div>
              <div style={styles.subMetric}>
                RTT: <strong>{stats.primary_rtt_ms.toFixed(1)} ms</strong> &nbsp;|&nbsp; Loss:{' '}
                <strong style={{ color: stats.primary_loss_pct > 15 ? '#f87171' : '#34d399' }}>
                  {stats.primary_loss_pct.toFixed(1)}%
                </strong>
              </div>
            </div>

            <div style={styles.pathBox}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 6, color: '#fbbf24', fontWeight: 700 }}>
                <Smartphone size={16} /> Path 1: Secondary (4G USB)
              </div>
              <div style={styles.bigNum}>{stats.secondary_kbps.toFixed(1)} Kbps</div>
              <div style={styles.subMetric}>
                RTT: <strong>{stats.secondary_rtt_ms.toFixed(1)} ms</strong> &nbsp;|&nbsp; Loss:{' '}
                <strong style={{ color: stats.secondary_loss_pct > 15 ? '#f87171' : '#34d399' }}>
                  {stats.secondary_loss_pct.toFixed(1)}%
                </strong>
              </div>
            </div>
          </div>
        </div>

        {/* Live Throughput & RTT Charts */}
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 16 }}>
          <div style={styles.card}>
            <div style={styles.cardHeader}>
              <span style={{ display: 'flex', alignItems: 'center', gap: 6, fontWeight: 600, fontSize: 13 }}>
                <Activity size={16} /> Throughput (Kbps)
              </span>
              <span style={{ fontSize: 11, color: '#94a3b8' }}>Blue: Wi-Fi | Amber: 4G</span>
            </div>
            <div style={styles.chartBox}>
              {history.map((pt, idx) => (
                <div key={idx} style={styles.barGroup}>
                  <div
                    style={{
                      height: `${Math.min(100, (pt.p0 / maxKbps) * 100)}%`,
                      background: '#3b82f6',
                      width: '45%',
                      borderRadius: '2px 2px 0 0',
                    }}
                  />
                  <div
                    style={{
                      height: `${Math.min(100, (pt.p1 / maxKbps) * 100)}%`,
                      background: '#f59e0b',
                      width: '45%',
                      borderRadius: '2px 2px 0 0',
                    }}
                  />
                </div>
              ))}
            </div>
          </div>

          <div style={styles.card}>
            <div style={styles.cardHeader}>
              <span style={{ display: 'flex', alignItems: 'center', gap: 6, fontWeight: 600, fontSize: 13 }}>
                <Gauge size={16} /> Probe RTT Latency (ms)
              </span>
              <span style={{ fontSize: 11, color: '#94a3b8' }}>Max: {maxRtt} ms</span>
            </div>
            <div style={styles.chartBox}>
              {history.map((pt, idx) => (
                <div key={idx} style={styles.barGroup}>
                  <div
                    style={{
                      height: `${Math.min(100, (pt.rtt0 / maxRtt) * 100)}%`,
                      background: '#38bdf8',
                      width: '45%',
                      borderRadius: '2px 2px 0 0',
                    }}
                  />
                  <div
                    style={{
                      height: `${Math.min(100, (pt.rtt1 / maxRtt) * 100)}%`,
                      background: '#fb923c',
                      width: '45%',
                      borderRadius: '2px 2px 0 0',
                    }}
                  />
                </div>
              ))}
            </div>
          </div>
        </div>
      </section>
    </div>
  );
}

const styles = {
  page: {
    minHeight: '100vh',
    background: '#0f172a',
    color: '#f8fafc',
    fontFamily: 'system-ui, -apple-system, sans-serif',
    padding: '20px 28px',
    boxSizing: 'border-box',
  },
  header: {
    display: 'flex',
    justifyContent: 'space-between',
    alignItems: 'center',
    flexWrap: 'wrap',
    gap: 12,
    borderBottom: '1px solid #1e293b',
    paddingBottom: 16,
    marginBottom: 20,
  },
  title: { margin: 0, fontSize: 22, fontWeight: 700 },
  subtitle: { margin: '4px 0 0', fontSize: 13, color: '#94a3b8' },
  badges: { display: 'flex', gap: 10, flexWrap: 'wrap' },
  badge: { padding: '6px 12px', borderRadius: 6, fontSize: 12, letterSpacing: 0.4 },
  videoGrid: { display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(420px, 1fr))', gap: 20, marginBottom: 20 },
  statsGrid: { display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(420px, 1fr))', gap: 20 },
  card: { background: '#1e293b', borderRadius: 10, padding: 16, border: '1px solid #334155' },
  cardHeader: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12, fontSize: 14 },
  metricPill: { background: '#0f172a', padding: '4px 10px', borderRadius: 6, fontSize: 12, color: '#cbd5e1' },
  videoBox: {
    background: '#020617',
    height: 270,
    borderRadius: 8,
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'center',
    overflow: 'hidden',
  },
  videoImg: { width: '100%', height: '100%', objectFit: 'contain' },
  placeholder: { color: '#64748b', fontSize: 14 },
  splitBar: {
    height: 14,
    borderRadius: 7,
    overflow: 'hidden',
    display: 'flex',
    background: '#0f172a',
    marginBottom: 14,
  },
  pathRow: { display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12 },
  pathBox: { background: '#0f172a', padding: 12, borderRadius: 8 },
  bigNum: { fontSize: 21, fontWeight: 700, marginTop: 4 },
  subMetric: { fontSize: 12, color: '#94a3b8', marginTop: 6 },
  chartBox: {
    height: 125,
    background: '#0f172a',
    borderRadius: 8,
    padding: '10px 6px 0',
    display: 'flex',
    alignItems: 'flex-end',
    gap: 2,
  },
  barGroup: { flex: 1, height: '100%', display: 'flex', alignItems: 'flex-end', justifyContent: 'center', gap: 1 },
};