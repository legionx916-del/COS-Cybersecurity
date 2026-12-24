'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';

export default function SiteNav() {
  const pathname = usePathname();

  return (
    <header className="nav">
      <div className="nav-inner">
        <Link href="/" className="brand">
          <span className="brand-mark">ISI</span>
          <span className="brand-text">
            COS-Cybersecurity
            <small>partner desk</small>
          </span>
        </Link>

        <nav className="navlinks">
          <Link href="/" className={pathname === '/' ? 'navlink active' : 'navlink'}>
            01 · ISI Trinity
          </Link>
          <Link href="/map" className={pathname === '/map' ? 'navlink active' : 'navlink'}>
            02 · Territory Map
          </Link>
          <Link href="/cos" className={pathname === '/cos' ? 'navlink active' : 'navlink'}>
            03 · COS Platform
          </Link>
          <Link href="/launcher" className={pathname === '/launcher' ? 'navlink active' : 'navlink'}>
            04 · AI Launcher
          </Link>
          <Link href="/tesseract" className={pathname === '/tesseract' ? 'navlink active' : 'navlink'}>
            05 · Legion Tesseract
          </Link>
          <Link href="/cos/control" className={pathname === '/cos/control' ? 'navlink active' : 'navlink'}>
            06 · Control Plane
          </Link>
        </nav>

        <div className="status">
          <span className="live-dot" />
          Willow governance online
        </div>
      </div>
    </header>
  );
}
