"use client"

import { Download, Info } from 'lucide-react'

export function formatKES(val) {
  const num = Number(val || 0)
  return `KES ${num.toLocaleString(undefined, { maximumFractionDigits: 0 })}`
}

export function deltaPct(current, previous) {
  const cur = Number(current || 0)
  const prev = Number(previous || 0)
  if (prev === 0) return cur > 0 ? '+100%' : '0%'
  const pct = ((cur - prev) / prev) * 100
  const sign = pct > 0 ? '+' : ''
  return `${sign}${pct.toFixed(1)}%`
}

export function MetricTooltip({ text }) {
  return (
    <span className="group relative inline-flex items-center ml-1 cursor-help align-middle" title={text}>
      <Info className="w-3.5 h-3.5 text-[#707582]" />
      <span className="pointer-events-none opacity-0 group-hover:opacity-100 transition absolute bottom-full left-1/2 -translate-x-1/2 mb-1.5 z-40 w-52 rounded-lg bg-[#171923] text-white text-[11px] font-normal px-2.5 py-1.5 shadow-lg">
        {text}
      </span>
    </span>
  )
}

export function SparklineSVG({ data = [], height = 36, color = '#304BFF' }) {
  if (!data || data.length === 0) {
    return <div className="text-[11px] text-[#707582] italic py-2">No series data yet</div>
  }
  const width = 180
  const values = data.map((d) => Number(d.value ?? d.bookings ?? 0))
  const max = Math.max(...values, 1)
  const min = Math.min(...values, 0)
  const span = Math.max(max - min, 1)
  const pts = values.map((v, i) => {
    const x = values.length === 1 ? width / 2 : (i / (values.length - 1)) * width
    const y = height - 4 - ((v - min) / span) * (height - 8)
    return `${x.toFixed(1)},${y.toFixed(1)}`
  })
  return (
    <svg viewBox={`0 0 ${width} ${height}`} className="w-full h-9 overflow-visible" role="img" aria-label="trend sparkline">
      <polyline fill="none" stroke={color} strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" points={pts.join(' ')} />
    </svg>
  )
}

export function BarChartSVG({ items = [], valueKey = 'value', labelKey = 'label', color = '#304BFF' }) {
  if (!items || items.length === 0) {
    return <div className="text-xs text-[#707582] py-4">No data in selected range.</div>
  }
  const max = Math.max(...items.map((i) => Number(i[valueKey] || 0)), 1)
  return (
    <div className="space-y-2">
      {items.map((it) => {
        const val = Number(it[valueKey] || 0)
        const pct = Math.max(2, (val / max) * 100)
        return (
          <div key={String(it[labelKey])} className="flex items-center gap-3 text-xs">
            <span className="w-28 truncate text-[#4F5565] font-medium">{String(it[labelKey])}</span>
            <div className="flex-1 bg-[#F5F5F0] rounded-full h-2.5 overflow-hidden">
              <div className="h-full rounded-full" style={{ width: `${pct}%`, backgroundColor: color }} />
            </div>
            <span className="w-16 text-right font-semibold text-[#171923]">{val.toLocaleString()}</span>
          </div>
        )
      })}
    </div>
  )
}

export function KPICard({ label, value, tooltip, sub, delta, highlight = 'default' }) {
  const borderClass =
    highlight === 'danger'
      ? 'border-rose-200 bg-rose-50/40'
      : highlight === 'warning'
        ? 'border-amber-200 bg-amber-50/40'
        : 'border-[#E6E7EB] bg-white'
  return (
    <div className={`rounded-2xl border p-4 shadow-sm ${borderClass}`}>
      <div className="text-xs font-medium text-[#707582] flex items-center">
        <span>{label}</span>
        {tooltip && <MetricTooltip text={tooltip} />}
      </div>
      <div className="mt-1.5 flex items-baseline justify-between gap-2">
        <div className="text-2xl font-bold text-[#171923] tracking-tight">{value}</div>
        {delta !== undefined && delta !== null && (
          <span className={`text-[11px] font-semibold px-2 py-0.5 rounded-full ${String(delta).startsWith('-') ? 'bg-rose-100 text-rose-700' : 'bg-emerald-100 text-emerald-700'}`}>
            {delta}
          </span>
        )}
      </div>
      {sub && <div className="mt-1 text-[11px] text-[#707582]">{sub}</div>}
    </div>
  )
}

export function DateRangeControls({ range, setRange, customFrom, setCustomFrom, customTo, setCustomTo, onExport }) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <div className="inline-flex rounded-xl border border-[#E6E7EB] bg-white p-0.5">
        {['7d', '30d', '90d', 'custom'].map((opt) => (
          <button
            key={opt}
            type="button"
            onClick={() => setRange(opt)}
            className={`px-3 py-1.5 text-xs font-semibold rounded-lg transition ${range === opt ? 'bg-[#304BFF] text-white' : 'text-[#4F5565] hover:bg-[#F5F5F0]'}`}
          >
            {opt === 'custom' ? 'Custom' : opt.toUpperCase()}
          </button>
        ))}
      </div>
      {range === 'custom' && (
        <div className="flex items-center gap-1.5">
          <input
            type="date"
            aria-label="From date"
            value={customFrom}
            onChange={(e) => setCustomFrom(e.target.value)}
            className="border border-[#E6E7EB] rounded-lg px-2 py-1 text-xs bg-white"
          />
          <span className="text-xs text-[#707582]">to</span>
          <input
            type="date"
            aria-label="To date"
            value={customTo}
            onChange={(e) => setCustomTo(e.target.value)}
            className="border border-[#E6E7EB] rounded-lg px-2 py-1 text-xs bg-white"
          />
        </div>
      )}
      {onExport && (
        <button
          type="button"
          onClick={onExport}
          className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border border-[#E6E7EB] bg-white hover:bg-[#F5F5F0] text-xs font-semibold text-[#171923]"
        >
          <Download className="w-3.5 h-3.5" />
          Export CSV
        </button>
      )}
    </div>
  )
}

export function HealthBadge({ health }) {
  if (!health || !health.label) {
    return <span className="text-[11px] text-[#707582]">N/A</span>
  }
  const map = {
    healthy: 'bg-emerald-50 text-emerald-700 border-emerald-200',
    watch: 'bg-amber-50 text-amber-800 border-amber-200',
    'at-risk': 'bg-rose-50 text-rose-700 border-rose-200',
  }
  const cls = map[health.label] || 'bg-slate-50 text-slate-700 border-slate-200'
  return (
    <span className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-semibold border ${cls}`}>
      <span>{health.label}</span>
      <span>{health.score}</span>
    </span>
  )
}
