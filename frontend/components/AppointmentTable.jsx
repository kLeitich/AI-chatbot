"use client"
import AppointmentStatusBadge from './appointments/AppointmentStatusBadge'

export default function AppointmentTable({
  appointments,
  onEdit,
  onConfirm,
  onDecline,
  onCancel,
  onDelete,
  onInspect,
  selectedIds = [],
  onToggleSelect,
  canEdit = true,
  canConfirm = false,
  canCancel = false,
  canDelete = true,
}) {
  const hasActions = canEdit || canConfirm || canCancel || canDelete
  const showSelect = typeof onToggleSelect === 'function' && canConfirm

  return (
    <div className="overflow-x-auto rounded-2xl border border-[#E6E7EB] bg-white shadow-card">
      <table className="min-w-full text-sm">
        <thead className="bg-[#F5F5F0] border-b border-[#E6E7EB]">
          <tr>
            {showSelect && <Th>Select</Th>}
            <Th>ID</Th>
            <Th>Patient</Th>
            <Th>Doctor</Th>
            <Th>Date</Th>
            <Th>Time</Th>
            <Th>Reason</Th>
            <Th>Source</Th>
            <Th>Status</Th>
            {hasActions && <Th>Actions</Th>}
          </tr>
        </thead>
        <tbody className="divide-y divide-[#E6E7EB]">
          {appointments.length === 0 ? (
            <tr>
              <td colSpan={(hasActions ? 9 : 8) + (showSelect ? 1 : 0)} className="p-6 text-center text-[#707582]">
                No appointments found.
              </td>
            </tr>
          ) : (
            appointments.map((a) => (
              <tr
                key={a.id}
                onClick={() => onInspect?.(a)}
                className={onInspect ? 'cursor-pointer hover:bg-[#F5F5F0]/70 transition-colors' : 'hover:bg-[#F5F5F0]/40'}
              >
                {showSelect && (
                  <Td>
                    {a.status === 'pending' ? (
                      <input
                        type="checkbox"
                        aria-label={`Select appointment ${a.id}`}
                        checked={selectedIds.includes(a.id)}
                        onClick={(e) => e.stopPropagation()}
                        onChange={() => onToggleSelect(a.id)}
                      />
                    ) : null}
                  </Td>
                )}
                <Td><span className="font-mono text-xs text-[#707582]">#{a.id}</span></Td>
                <Td><span className="font-semibold text-[#171923]">{a.patient_name}</span></Td>
                <Td><span className="text-[#171923]">{a.doctor}</span></Td>
                <Td><span className="tabular-nums text-[#707582]">{a.date}</span></Td>
                <Td><span className="tabular-nums font-semibold text-[#304BFF]">{a.time}</span></Td>
                <Td><span className="text-[#707582]">{a.reason}</span></Td>
                <Td>
                  {a.source ? (
                    <span className="font-mono text-[11px] text-[#171923] bg-[#F5F5F0] border border-[#E6E7EB] px-2 py-0.5 rounded-md">
                      {a.source}
                    </span>
                  ) : (
                    <span className="text-[#707582]">-</span>
                  )}
                </Td>
                <Td>
                  <AppointmentStatusBadge status={a.status} size="xs" />
                </Td>
                {hasActions && (
                  <Td>
                    <div className="flex gap-1.5" onClick={(e) => e.stopPropagation()}>
                      {canConfirm && a.status === 'pending' && (
                        <>
                          <button
                            type="button"
                            className="px-2.5 py-1 rounded-lg bg-[#304BFF] hover:bg-[#243CE0] text-white text-xs font-semibold transition-colors"
                            onClick={() => onConfirm && onConfirm(a)}
                          >
                            Confirm
                          </button>
                          <button
                            type="button"
                            className="px-2.5 py-1 rounded-lg bg-rose-50 hover:bg-rose-100 text-rose-700 border border-rose-200 text-xs font-semibold transition-colors"
                            onClick={() => onDecline && onDecline(a)}
                          >
                            Decline
                          </button>
                        </>
                      )}
                      {canEdit && (
                        <button
                          type="button"
                          className="px-2.5 py-1 rounded-lg bg-[#EEF1FF] hover:bg-[#DCE3FF] text-[#304BFF] text-xs font-semibold transition-colors"
                          onClick={() => onEdit(a)}
                        >
                          Edit
                        </button>
                      )}
                      {canCancel && a.status !== 'cancelled' && (
                        <button
                          type="button"
                          className="px-2.5 py-1 rounded-lg bg-amber-50 hover:bg-amber-100 text-amber-800 border border-amber-200 text-xs font-semibold transition-colors"
                          onClick={() => onCancel && onCancel(a)}
                        >
                          Cancel
                        </button>
                      )}
                      {canDelete && (
                        <button
                          type="button"
                          className="px-2.5 py-1 rounded-lg bg-rose-50 hover:bg-rose-100 text-rose-700 border border-rose-200 text-xs font-semibold transition-colors"
                          onClick={() => onDelete(a)}
                        >
                          Delete
                        </button>
                      )}
                    </div>
                  </Td>
                )}
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  )
}

function Th({ children }) {
  return (
    <th className="text-left px-3.5 py-3 text-xs font-semibold uppercase tracking-wider text-[#707582] whitespace-nowrap">
      {children}
    </th>
  )
}
function Td({ children }) {
  return <td className="px-3.5 py-3 align-middle whitespace-nowrap">{children}</td>
}
