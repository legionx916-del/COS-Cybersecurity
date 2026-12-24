import TerritoryMap from '@/components/TerritoryMap';

export const metadata = {
  title: 'Territory Map · ISI COS-Cybersecurity',
  description: 'Scored business accounts to target for custom cybersecurity engagements.',
};

export default function MapPage() {
  return (
    <main className="shell">
      <p className="eyebrow">ISI · territory intelligence · page 02</p>
      <h1 className="hero-title">
        Find the businesses <em>already in pain.</em>
      </h1>
      <p className="lede">
        Every pin is a mid-market account with a buying score, the signal that makes it warm, the gap we
        would close, and the commission on the table. Click a pin, read the brief, then send it to ISI for
        outreach.
      </p>

      <div style={{ height: 22 }} />
      <TerritoryMap />
    </main>
  );
}
