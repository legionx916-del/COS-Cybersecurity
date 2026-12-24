'use client';

import { useEffect } from 'react';
import L from 'leaflet';
import { MapContainer, Marker, TileLayer, useMap } from 'react-leaflet';
import 'leaflet/dist/leaflet.css';
import type { Lead } from '@/lib/leads';

interface Props {
  leads: Lead[];
  selectedId: string | null;
  onSelect: (id: string) => void;
}

function band(score: number) {
  if (score >= 80) return '';
  if (score >= 65) return 'mid';
  return 'low';
}

function pin(lead: Lead, active: boolean) {
  return L.divIcon({
    className: `lead-pin ${band(lead.score)}${active ? ' active' : ''}`,
    html: `<span>${lead.score}</span>`,
    iconSize: [30, 30],
    iconAnchor: [15, 15],
  });
}

function Recenter({ lead }: { lead?: Lead }) {
  const map = useMap();

  useEffect(() => {
    if (!lead) return;
    map.flyTo([lead.lat, lead.lng], 8, { duration: 0.9 });
  }, [lead, map]);

  return null;
}

export default function MapCanvas({ leads, selectedId, onSelect }: Props) {
  const selected = leads.find((l) => l.id === selectedId);

  return (
    <MapContainer
      center={[39.5, -98.35]}
      zoom={4}
      minZoom={3}
      scrollWheelZoom
      style={{ height: '100%', width: '100%' }}
    >
      <TileLayer
        url="https://{s}.basemaps.cartocdn.com/dark_all/{z}/{x}/{y}{r}.png"
        attribution='&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> &copy; <a href="https://carto.com/attributions">CARTO</a>'
      />
      {leads.map((lead) => (
        <Marker
          key={lead.id}
          position={[lead.lat, lead.lng]}
          icon={pin(lead, lead.id === selectedId)}
          eventHandlers={{ click: () => onSelect(lead.id) }}
        />
      ))}
      <Recenter lead={selected} />
    </MapContainer>
  );
}
