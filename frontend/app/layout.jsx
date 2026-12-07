import './globals.css'
import { Analytics } from '@vercel/analytics/react'
import { SpeedInsights } from '@vercel/speed-insights/next'

export const metadata = {
  title: 'Booka — Healthcare Scheduling & Clinic OS',
  description: 'Multi-clinic doctor appointment, patient records, and WhatsApp booking platform',
  icons: {
    icon: '/icon.svg',
    shortcut: '/icon.svg',
  },
}

export default function RootLayout({ children }) {
  return (
    <html lang="en">
      <body className="bg-[#F5F5F0] text-[#171923] antialiased selection:bg-[#D6FF3D] selection:text-[#171923]">
        {children}
        <Analytics />
        <SpeedInsights />
      </body>
    </html>
  )
}
