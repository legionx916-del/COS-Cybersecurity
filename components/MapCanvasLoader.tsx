'use client';

import dynamic from 'next/dynamic';
import type { Lead } from '@/lib/leads';

const MapCanvas = dynamic(() => import('./MapCanvas'), {
  ssr: false,
  loading: () => <div className="map-canvas" style={{ display: 'grid', placeItems: 'center' }}>loading terrain…</div>,
});

interface Props {
  leads: Lead[];
  selectedId: string | null;
  onSelect: (id: string) => void;
}

export default function MapCanvasLoader({ leads, selectedId, onSelect }: Props) {
  return <MapCanvas leads={leads} selectedId={selectedId} onSelect={onSelect} />;
}
