"use client"

import { useEffect, useState } from 'react'
import { Activity } from 'lucide-react'
import { isSafeLogoUrl } from '../../lib/useClinicFavicon'

export default function ClinicLogo({
  logoUrl = '',
  clinicName = 'Clinic',
  className = 'h-10 w-10 rounded-xl',
  iconClassName = 'h-5 w-5',
  bgClassName = 'bg-[#304BFF] text-white',
}) {
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    setFailed(false)
  }, [logoUrl])

  const valid = !failed && isSafeLogoUrl(logoUrl)

  if (valid) {
    return (
      <div
        className={`shrink-0 overflow-hidden border border-[#E6E7EB] bg-white flex items-center justify-center ${className}`}
      >
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img
          src={logoUrl.trim()}
          alt={`${clinicName || 'Clinic'} logo`}
          className="h-full w-full object-contain p-0.5"
          onError={() => setFailed(true)}
        />
      </div>
    )
  }

  return (
    <div
      className={`shrink-0 flex items-center justify-center shadow-xs ${bgClassName} ${className}`}
    >
      <Activity className={iconClassName} />
    </div>
  )
}
