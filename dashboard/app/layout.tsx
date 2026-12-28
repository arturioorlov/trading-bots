import type { ReactNode } from 'react';
import Link from 'next/link';
import './globals.css';

export default function Layout({ children }: { children: ReactNode }) {
  return (
    <html lang="en">
      <body className="bg-gray-950 text-gray-100 min-h-screen">
        <nav aria-label="Main" className="flex flex-wrap gap-5 border-b border-gray-800 p-5">
          <Link href="/">Dashboard</Link>
          <Link href="/trades">Trades</Link>
          <Link href="/analytics">Analytics</Link>
          <Link href="/logs">Logs</Link>
          <Link href="/settings">Settings</Link>
        </nav>
        <main className="p-5">{children}</main>
      </body>
    </html>
  );
}
