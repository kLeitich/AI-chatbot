"use client"

import { useEffect, useState } from 'react'
import Link from 'next/link'
import { useParams } from 'next/navigation'
import api from '../../../lib/api'
import Chatbot from '../../../components/Chatbot'
import ClinicLogo from '../../../components/common/ClinicLogo'

export default function Page({ params }) {
  const routeParams = useParams()
  const tenant = params?.tenant || routeParams?.tenant || 'default'
  const [publicConfig, setPublicConfig] = useState(null)

  useEffect(() => {
    if (!tenant) return
    let active = true
    api
      .get(`/t/${tenant}/public-config`)
      .then((res) => {
        if (active && res?.data) setPublicConfig(res.data)
      })
      .catch(() => {
        // Fallback to default clinic desk labels when config endpoint is unavailable
      })
    return () => {
      active = false
    }
  }, [tenant])

  return (
    <div className="min-h-screen bg-[#F5F5F0] text-[#171923] flex flex-col">
      <header className="border-b border-[#E6E7EB] bg-white/95 backdrop-blur">
        <div className="max-w-3xl mx-auto px-4 h-14 flex items-center justify-between">
          <Link href="/" className="flex items-center gap-2.5">
            <ClinicLogo
              logoUrl={publicConfig?.logo_url || ''}
              clinicName={publicConfig?.name || 'Booka'}
              className="h-8 w-8 rounded-xl"
              iconClassName="h-4 w-4"
            />
            <span className="text-base font-bold tracking-tight text-[#171923]">
              {publicConfig?.name || 'Booka'}
            </span>
          </Link>

          <Link
            href="/login"
            className="text-xs font-semibold text-[#707582] hover:text-[#304BFF] transition"
          >
            Clinic Staff Login
          </Link>
        </div>
      </header>

      <main className="flex-1 py-2 sm:py-4">
        <Chatbot tenant={tenant} publicConfig={publicConfig} />
      </main>
    </div>
  )
}
