import { rp } from '@/utils/format'

// helper Chart.js bersama halaman laporan, supaya semua grafik bergaya sama
export const singkat = (n) => {
  const a = Math.abs(n)
  if (a >= 1e6) return (n / 1e6).toFixed(1).replace('.', ',') + 'jt'
  if (a >= 1e3) return Math.round(n / 1e3) + 'rb'
  return String(n)
}
export function warna() {
  const s = getComputedStyle(document.documentElement)
  const v = (n, d) => s.getPropertyValue(n).trim() || d
  return {
    primary: v('--p-primary-color', '#6366f1'),
    teks: v('--p-text-muted-color', '#888'),
    garis: v('--p-content-border-color', '#e5e7eb'),
    latar: v('--p-content-background', '#fff'), // celah antar potongan donat
  }
}
export const alpha = (c, a) => (/^#[0-9a-f]{6}$/i.test(c) ? c + Math.round(a * 255).toString(16).padStart(2, '0') : c)
export const PALET = ['#6366f1', '#22c55e', '#f59e0b', '#ef4444', '#06b6d4', '#a855f7', '#ec4899', '#84cc16', '#64748b']

export function opsiSumbu(w, extra = {}) {
  return {
    maintainAspectRatio: false,
    interaction: { mode: 'index', intersect: false },
    plugins: {
      legend: { labels: { color: w.teks, usePointStyle: true } },
      tooltip: { callbacks: { label: (c) => `${c.dataset.label}: ${rp(c.parsed.y ?? c.parsed.x)}` } },
    },
    scales: {
      x: { ticks: { color: w.teks }, grid: { display: false } },
      y: { ticks: { color: w.teks, callback: singkat }, grid: { color: w.garis } },
    },
    ...extra,
  }
}
