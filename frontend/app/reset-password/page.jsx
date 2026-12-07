import { Suspense } from 'react'
import ResetPassword from '../../components/ResetPassword'

export const metadata = {
  title: 'Reset Password - Booka',
}

export default function Page() {
  return (
    <Suspense fallback={
      <div className="min-h-screen grid place-items-center bg-[#F5F5F0] text-[#707582] text-sm">
        Loading password reset...
      </div>
    }>
      <ResetPassword />
    </Suspense>
  )
}
