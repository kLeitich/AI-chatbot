"use client"

import { getStatusMeta } from '../../mock-data/clinicalData'

export default function AppointmentStatusBadge({ status, size = 'sm' }) {
  const meta = getStatusMeta(status)
  const sizeClass =
    size === 'xs'
      ? 'px-2 py-0.5 text-[10px]'
      : 'px-2.5 py-1 text-xs'

  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full border font-semibold whitespace-nowrap ${sizeClass} ${meta.badgeClass}`}
    >
      <span className={`h-1.5 w-1.5 rounded-full ${meta.dotClass}`} />
      {meta.label}
    </span>
  )
}
