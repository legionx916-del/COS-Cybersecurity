'use client';

import { useMemo, useState } from 'react';
import Link from 'next/link';
import MapCanvasLoader from './MapCanvasLoader';
import { LEADS, SECTORS, formatCurrency, type Sector } from '@/lib/leads';

function band(score: number) {
  if (score >= 80) return 'score';
  if (score >= 65) return 'score mid';
  return 'score low';
}

export default function TerritoryMap() {
  const [sector, setSector] = useState<'all' | Sector>('all');
  const [minScore, setMinScore] = useState(55);
  const [selectedId, setSelectedId] = useState<string | null>(LEADS[0].id);

  const visible = useMemo(
    () =>
      LEADS.filter((lead) => (sector === 'all' || lead.sector === sector) && lead.score >= minScore).sort(
        (a, b) => b.score - a.score,
      ),
    [sector, minScore],
  );

  const selected = visible.find((lead) => lead.id === selectedId) ?? null;
  const commission = selected ? Math.round(selected.estimatedAcv * 0.15) : 0;

  return (
    <>
      <div className="map-top">
        <div className="map-toolbar">
          <div className="control">
            <label htmlFor="sector">sector</label>
            <select
              id="sector"
              value={sector}
              onChange={(e) => setSector(e.target.value as 'all' | Sector)}
            >
              <option value="all">All sectors</option>
              {SECTORS.map((s) => (
                <option key={s} value={s}>
                  {s}
                </option>
              ))}
            </select>
          </div>

          <div className="control">
            <label htmlFor="score">min score</label>
            <input
              id="score"
              type="range"
              min={50}
              max={95}
              step={5}
              value={minScore}
              onChange={(e) => setMinScore(Number(e.target.value))}
            />
            <span className="score-read">{minScore}</span>
          </div>

          <span className="tag">
            {visible.length} of {LEADS.length} accounts
          </span>
        </div>
      </div>

      <div className="map-grid">
        <div className="panel">
          <div className="panel-head">
            <h2 className="panel-title">target accounts</h2>
            <span className="tag">scored</span>
          </div>

          <div className="lead-list">
            {visible.length === 0 ? (
              <p className="empty">No accounts clear that filter. Pull the score back to 55.</p>
            ) : (
              visible.map((lead) => (
                <button
                  key={lead.id}
                  type="button"
                  className={lead.id === selectedId ? 'lead-card active' : 'lead-card'}
                  onClick={() => setSelectedId(lead.id)}
                >
                  <div className="lead-row">
                    <span className="lead-name">{lead.company}</span>
                    <span className={band(lead.score)}>{lead.score}</span>
                  </div>
                  <div className="lead-meta">
                    {lead.sector} · {lead.city}, {lead.state} · {lead.employees} staff
                  </div>
                  <div className="lead-acv">
                    {formatCurrency(lead.estimatedAcv)} y1 · <em>{formatCurrency(lead.estimatedAcv * 0.15)}</em>{' '}
                    commission
                  </div>
                </button>
              ))
            )}
          </div>
        </div>

        <div className="map-wrap">
          <div className="map-canvas">
            <MapCanvasLoader leads={visible} selectedId={selectedId} onSelect={setSelectedId} />
          </div>

          {selected ? (
            <div className="detail">
              <div className="detail-head">
                <div>
                  <h3 className="detail-title">{selected.company}</h3>
                  <p className="detail-sub">
                    {selected.city}, {selected.state} · {selected.sector} · {selected.employees} employees ·{' '}
                    {formatCurrency(selected.estimatedAcv)} y1
                  </p>
                </div>
                <span className="tag">{selected.recommendedTier}</span>
              </div>

              <div className="detail-grid">
                <div className="detail-block">
                  <h4>why they buy now</h4>
                  <p>{selected.signals[0]}</p>
                </div>
                <div className="detail-block">
                  <h4>the gap we close</h4>
                  <p>{selected.gap}</p>
                </div>
                <div className="detail-block">
                  <h4>opening angle</h4>
                  <p>{selected.angle}</p>
                </div>
                <div className="detail-block">
                  <h4>contact &amp; payout</h4>
                  <p>
                    {selected.contact.name}, {selected.contact.role}
                    <br />
                    {formatCurrency(commission)} at base 15% rate
                  </p>
                </div>
              </div>

              <div className="detail-actions">
                <Link className="btn primary" href={`/?lead=${selected.id}`}>
                  Open in ISI chat →
                </Link>
                <button type="button" className="btn" onClick={() => setSelectedId(null)}>
                  Clear selection
                </button>
              </div>
            </div>
          ) : (
            <div className="detail">
              <p className="empty" style={{ padding: 0 }}>
                Select a pin or an account to see the brief, the gap and the commission.
              </p>
            </div>
          )}
        </div>
      </div>
    </>
  );
}
