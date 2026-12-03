import './globals.css'
import { Analytics } from '@vercel/analytics/react'
import { SpeedInsights } from '@vercel/speed-insights/next'

export const metadata = {
  title: 'Booka — AI Healthcare & Clinic Platform',
  description: 'Multi-clinic AI doctor appointment, patient records, and WhatsApp receptionist platform',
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
